package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"quakeops/internal/model"
	"quakeops/internal/seed"
	"quakeops/internal/tally"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	r, err := seed.Load()
	if err != nil {
		t.Fatalf("seed.Load 失败: %v", err)
	}
	tl := tally.New(seed.EventID)
	tl.AddAll(seed.DamageReports())
	srv := New(Options{
		Roster:   r,
		Stations: seed.Stations(),
		Events:   seed.Events(),
		Tallies:  map[string]*tally.Tally{seed.EventID: tl},
	})
	return srv.Handler()
}

func doJSON(t *testing.T, h http.Handler, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var payload map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s %s 响应不是合法 JSON: %v\n%s", method, path, err, rec.Body.String())
		}
	}
	return rec, payload
}

func errorCode(t *testing.T, payload map[string]any) string {
	t.Helper()
	raw, ok := payload["error"]
	if !ok {
		t.Fatalf("响应缺少 error 字段: %+v", payload)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("error 字段格式异常: %+v", raw)
	}
	code, _ := obj["code"].(string)
	return code
}

func TestHealth(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if payload["status"] != "ok" {
		t.Fatalf("响应 = %+v", payload)
	}
}

func TestEventNotFound(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/api/events/NOPE", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 404", rec.Code)
	}
	if got := errorCode(t, payload); got != string(CodeEventUnknown) {
		t.Fatalf("错误码 = %q", got)
	}
}

// TestSituationTotals 断言态势接口的死亡合计与内置灾情一致。
func TestSituationTotals(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/api/events/"+seed.EventID+"/situation", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	got, _ := payload["total_casualties"].(float64)
	if int(got) != seed.TotalCasualties() {
		t.Fatalf("total_casualties = %v, 期望 %d", payload["total_casualties"], seed.TotalCasualties())
	}
}

// TestStationsHypocentralNotBelowDepth 断言台站接口返回的震源距不小于震源深度。
func TestStationsHypocentralNotBelowDepth(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/api/events/"+seed.EventID+"/stations", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	rows, ok := payload["stations"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("stations = %+v", payload["stations"])
	}
	depth := seed.MainEvent().DepthKM
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		hypo, _ := row["hypocentral_distance_km"].(float64)
		if hypo < depth-1e-9 {
			t.Fatalf("台站 %v 震源距 %.3f 小于震源深度 %.1f", row["code"], hypo, depth)
		}
	}
}

// TestSubmitReportsRejectsInvalidBatchWithoutArchiving 断言含非法记录的上报被拒绝且归档不增长。
func TestSubmitReportsRejectsInvalidBatchWithoutArchiving(t *testing.T) {
	h := newTestServer(t)
	_, before := doJSON(t, h, http.MethodGet, "/api/events/"+seed.EventID+"/archive", "")
	beforeCount, _ := before["records"].(float64)

	body := fmt.Sprintf(`{"batch_size":2,"records":[
      {"region_code":"id-banda","event_id":%q,"casualties":3,"injured":4,"displaced":5,"collapsed":1,"reported_at":"2026-08-15T15:00:00Z","source":"t"},
      {"region_code":"id-kei","event_id":%q,"casualties":-9,"injured":1,"displaced":1,"collapsed":1,"reported_at":"2026-08-15T15:10:00Z","source":"t"}
    ]}`, seed.EventID, seed.EventID)
	rec, payload := doJSON(t, h, http.MethodPost, "/api/events/"+seed.EventID+"/reports", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("含非法记录的上报状态码 = %d, 期望 400, 响应 %+v", rec.Code, payload)
	}

	_, after := doJSON(t, h, http.MethodGet, "/api/events/"+seed.EventID+"/archive", "")
	afterCount, _ := after["records"].(float64)
	if afterCount != beforeCount {
		t.Fatalf("失败上报改变了归档条数: %v -> %v", beforeCount, afterCount)
	}
}

// TestSubmitReportsAcceptsValidBatch 断言合法上报被归档且分批守恒。
func TestSubmitReportsAcceptsValidBatch(t *testing.T) {
	h := newTestServer(t)
	body := fmt.Sprintf(`{"batch_size":2,"records":[
      {"region_code":"id-banda","event_id":%q,"casualties":3,"injured":4,"displaced":5,"collapsed":1,"reported_at":"2026-08-15T15:00:00Z","source":"t"},
      {"region_code":"id-kei","event_id":%q,"casualties":7,"injured":1,"displaced":1,"collapsed":1,"reported_at":"2026-08-15T15:10:00Z","source":"t"},
      {"region_code":"id-seram","event_id":%q,"casualties":5,"injured":2,"displaced":2,"collapsed":2,"reported_at":"2026-08-15T15:20:00Z","source":"t"}
    ]}`, seed.EventID, seed.EventID, seed.EventID)
	rec, payload := doJSON(t, h, http.MethodPost, "/api/events/"+seed.EventID+"/reports", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("状态码 = %d, 期望 202, 响应 %+v", rec.Code, payload)
	}
	if got, _ := payload["envelopes"].(float64); got != 2 {
		t.Fatalf("envelopes = %v, 期望 2", payload["envelopes"])
	}
	// 分批后各报文内容不得相互覆盖，死亡合计应守恒为 15。
	if got, _ := payload["casualties"].(float64); got != 15 {
		t.Fatalf("casualties = %v, 期望 15", payload["casualties"])
	}
	if got, _ := payload["archived_total"].(float64); got != 3 {
		t.Fatalf("archived_total = %v, 期望 3", payload["archived_total"])
	}
}

// TestCertifyTeamWithoutPresetSkills 断言为未预置能力的队伍补录能力标记可以成功。
func TestCertifyTeamWithoutPresetSkills(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodPost, "/api/teams/CN-USAR-03/skills", `{"code":"shoring","level":4}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200, 响应 %+v", rec.Code, payload)
	}
	skills, ok := payload["skills"].(map[string]any)
	if !ok {
		t.Fatalf("skills = %+v", payload["skills"])
	}
	if got, _ := skills["shoring"].(float64); got != 4 {
		t.Fatalf("能力等级 = %v, 期望 4", skills["shoring"])
	}
}

func TestCertifyUnknownTeam(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodPost, "/api/teams/NOPE/skills", `{"code":"x","level":2}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 404", rec.Code)
	}
	if got := errorCode(t, payload); got != string(CodeTeamUnknown) {
		t.Fatalf("错误码 = %q", got)
	}
}

func TestTeamsFilterByKind(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/api/teams?kind=medical", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if teams, _ := payload["teams"].([]any); len(teams) != 2 {
		t.Fatalf("医疗队数 = %d, 期望 2", len(teams))
	}
	rec, payload = doJSON(t, h, http.MethodGet, "/api/teams?kind=ufo", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法类型状态码 = %d, 期望 400", rec.Code)
	}
	if got := errorCode(t, payload); got != string(CodeBadRequest) {
		t.Fatalf("错误码 = %q", got)
	}
}

func TestBriefEndpoint(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/api/events/"+seed.EventID+"/brief?depart_at=2026-08-15T16:00:00Z", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if payload["severity"] != "level-1" {
		t.Fatalf("severity = %v", payload["severity"])
	}
	if assignments, _ := payload["assignments"].([]any); len(assignments) == 0 {
		t.Fatalf("assignments 为空")
	}
}

func TestZonesEndpointBadParam(t *testing.T) {
	h := newTestServer(t)
	rec, _ := doJSON(t, h, http.MethodGet, "/api/events/"+seed.EventID+"/zones?from=abc", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 400", rec.Code)
	}
}

func TestRegionsEndpoint(t *testing.T) {
	h := newTestServer(t)
	rec, payload := doJSON(t, h, http.MethodGet, "/api/regions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if regions, _ := payload["regions"].([]any); len(regions) != len(seed.Regions()) {
		t.Fatalf("分区数 = %d, 期望 %d", len(regions), len(seed.Regions()))
	}
}

func TestClassifyMapsSentinels(t *testing.T) {
	cases := []struct {
		err        error
		wantStatus int
		wantCode   ErrorCode
	}{
		{fmt.Errorf("上层: %w", model.ErrEventUnknown), http.StatusNotFound, CodeEventUnknown},
		{fmt.Errorf("上层: %w", model.ErrTeamUnknown), http.StatusNotFound, CodeTeamUnknown},
		{fmt.Errorf("上层: %w", model.ErrTeamUnavailable), http.StatusConflict, CodeTeamUnavailable},
		{fmt.Errorf("上层: %w", model.ErrNoCandidate), http.StatusConflict, CodeNoCandidate},
		{fmt.Errorf("上层: %w", model.ErrInvalidReport), http.StatusBadRequest, CodeBadRequest},
		{fmt.Errorf("上层: %w", context.DeadlineExceeded), http.StatusServiceUnavailable, CodeUnavailable},
		{errors.New("未归类"), http.StatusInternalServerError, CodeInternal},
	}
	for _, tc := range cases {
		status, code := Classify(tc.err)
		if status != tc.wantStatus || code != tc.wantCode {
			t.Errorf("Classify(%v) = %d/%s, 期望 %d/%s", tc.err, status, code, tc.wantStatus, tc.wantCode)
		}
	}
}
