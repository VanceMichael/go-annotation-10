package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"quakeops/internal/seed"
)

func run(t *testing.T, args ...string) (int, map[string]any, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	var payload map[string]any
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
			payload = nil
		}
	}
	return code, payload, stderr.String()
}

func TestHelpAndVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(nil, &stdout, &stderr); code != ExitOK {
		t.Fatalf("无参数退出码 = %d", code)
	}
	if stdout.Len() == 0 {
		t.Fatalf("应输出用法说明")
	}
	stdout.Reset()
	if code := Run([]string{"version"}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("version 退出码 = %d", code)
	}
	if !bytes.Contains(stdout.Bytes(), []byte(Version)) {
		t.Fatalf("version 输出 = %q", stdout.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, _ := run(t, "teleport"); code != ExitUsage {
		t.Fatalf("退出码 = %d, 期望 %d", code, ExitUsage)
	}
}

func TestEventShowUnknown(t *testing.T) {
	if code, _, _ := run(t, "event", "show", "--id", "NOPE"); code != ExitNotFound {
		t.Fatalf("退出码 = %d, 期望 %d", code, ExitNotFound)
	}
}

func TestEventShow(t *testing.T) {
	code, payload, stderr := run(t, "event", "show", "--id", seed.EventID)
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	if payload["severity"] != "level-1" {
		t.Fatalf("severity = %v, 期望 level-1", payload["severity"])
	}
	if tw, _ := payload["tsunami_watch"].(bool); !tw {
		t.Fatalf("近海浅中源 7.7 级应发布海啸关注")
	}
}

// TestIntensityAtEpicenterRespectsDepth 断言震中处的震源距等于震源深度，且烈度不被高估。
func TestIntensityAtEpicenterRespectsDepth(t *testing.T) {
	code, payload, stderr := run(t, "intensity", "at", "--distance", "0")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	depth, _ := payload["depth_km"].(float64)
	hypo, _ := payload["hypocentral_distance_km"].(float64)
	if hypo < depth-1e-9 {
		t.Fatalf("震中处震源距 = %.3f, 不应小于震源深度 %.3f", hypo, depth)
	}
	intensity, _ := payload["intensity"].(float64)
	if intensity >= 11 {
		t.Fatalf("震中烈度 = %.3f, 深 %.0fkm 的事件不应达到 11 度", intensity, depth)
	}
}

// TestStationListHypocentralNotBelowDepth 断言台站报表中震源距不小于震源深度。
func TestStationListHypocentralNotBelowDepth(t *testing.T) {
	code, payload, stderr := run(t, "station", "list")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	depth, _ := payload["depth_km"].(float64)
	rows, ok := payload["stations"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("stations = %+v", payload["stations"])
	}
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		hypo, _ := row["hypocentral_distance_km"].(float64)
		if hypo < depth-1e-9 {
			t.Fatalf("台站 %v 震源距 %.3f 小于震源深度 %.3f", row["code"], hypo, depth)
		}
	}
}

// TestTeamCertifyOnTeamWithoutPresetSkills 断言为未预置能力的队伍补录能力标记可以成功。
func TestTeamCertifyOnTeamWithoutPresetSkills(t *testing.T) {
	code, payload, stderr := run(t, "team", "certify", "--id", "CN-USAR-03", "--code", "shoring", "--level", "4")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, 期望 0; stdout=%+v stderr=%s", code, payload, stderr)
	}
	skills, ok := payload["skills"].(map[string]any)
	if !ok {
		t.Fatalf("skills = %+v", payload["skills"])
	}
	if got, _ := skills["shoring"].(float64); got != 4 {
		t.Fatalf("能力等级 = %v, 期望 4", skills["shoring"])
	}
}

func TestTeamCertifyUnknownTeam(t *testing.T) {
	if code, _, _ := run(t, "team", "certify", "--id", "NOPE", "--code", "x", "--level", "3"); code != ExitNotFound {
		t.Fatalf("退出码 = %d, 期望 %d", code, ExitNotFound)
	}
}

func TestTeamListFilter(t *testing.T) {
	code, payload, stderr := run(t, "team", "list", "--kind", "medical")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	if teams, _ := payload["teams"].([]any); len(teams) != 2 {
		t.Fatalf("医疗队数 = %d, 期望 2", len(teams))
	}
	if code, _, _ := run(t, "team", "list", "--kind", "ufo"); code != ExitBadRequest {
		t.Fatalf("非法类型退出码 = %d, 期望 %d", code, ExitBadRequest)
	}
}

// TestSituationReportTotals 断言态势报表死亡合计与内置灾情一致。
func TestSituationReportTotals(t *testing.T) {
	code, payload, stderr := run(t, "situation", "report")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	got, _ := payload["total_casualties"].(float64)
	if int(got) != seed.TotalCasualties() {
		t.Fatalf("total_casualties = %v, 期望 %d", payload["total_casualties"], seed.TotalCasualties())
	}
}

// TestTallyIngestConsistentUnderConcurrency 断言多通道并发上报后汇总条数与预期一致。
func TestTallyIngestConsistentUnderConcurrency(t *testing.T) {
	code, payload, stderr := run(t, "tally", "ingest", "--channels", "16", "--per-channel", "40")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, 期望 0; stdout=%+v stderr=%s", code, payload, stderr)
	}
	if consistent, _ := payload["consistent"].(bool); !consistent {
		t.Fatalf("consistent = %v, 期望 true; 输出 %+v", payload["consistent"], payload)
	}
	expected, _ := payload["expected_reports"].(float64)
	reports, _ := payload["reports"].(float64)
	regions, _ := payload["regions"].(float64)
	if expected != 640 {
		t.Fatalf("expected_reports = %v, 期望 640", payload["expected_reports"])
	}
	if reports != expected {
		t.Fatalf("汇总条数 = %v, 期望 %v", reports, expected)
	}
	if regions != expected {
		t.Fatalf("汇总分区数 = %v, 期望 %v", regions, expected)
	}
}

func TestTallyIngestRejectsBadArgs(t *testing.T) {
	if code, _, _ := run(t, "tally", "ingest", "--channels", "0"); code != ExitBadRequest {
		t.Fatalf("退出码 = %d, 期望 %d", code, ExitBadRequest)
	}
	if code, _, _ := run(t, "tally", "nope"); code != ExitUsage {
		t.Fatalf("退出码 = %d, 期望 %d", code, ExitUsage)
	}
}

func TestDispatchBrief(t *testing.T) {
	code, payload, stderr := run(t, "dispatch", "brief")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	if assignments, _ := payload["assignments"].([]any); len(assignments) == 0 {
		t.Fatalf("assignments 为空")
	}
}

// TestReportSubmitConservesCasualties 断言分批上报后死亡合计守恒、归档全部落库。
func TestReportSubmitConservesCasualties(t *testing.T) {
	code, payload, stderr := run(t, "report", "submit", "--batch-size", "2")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stdout=%+v stderr=%s", code, payload, stderr)
	}
	submitted, _ := payload["submitted"].(float64)
	casualties, _ := payload["casualties"].(float64)
	if submitted != 5 {
		t.Fatalf("submitted = %v, 期望 5", payload["submitted"])
	}
	// 5 条记录死亡合计 2+6+1+3+1 = 13，分批不得改变总量。
	if casualties != 13 {
		t.Fatalf("分批后死亡合计 = %v, 期望 13", payload["casualties"])
	}
	before, _ := payload["archived_before"].(float64)
	after, _ := payload["archived_after"].(float64)
	if after-before != 5 {
		t.Fatalf("归档增量 = %v, 期望 5", after-before)
	}
}

// TestReportSubmitRollsBackInvalidBatch 断言混入非法记录时整批回滚，归档条数不变。
func TestReportSubmitRollsBackInvalidBatch(t *testing.T) {
	code, payload, stderr := run(t, "report", "submit", "--batch-size", "2", "--inject-invalid")
	if code == ExitOK {
		t.Fatalf("含非法记录的上报不应成功; stdout=%+v stderr=%s", payload, stderr)
	}
	if ok, _ := payload["ok"].(bool); ok {
		t.Fatalf("ok 应为 false: %+v", payload)
	}
	before, _ := payload["archived_before"].(float64)
	after, _ := payload["archived_after"].(float64)
	if after != before {
		t.Fatalf("失败批次改变了归档条数: %v -> %v", before, after)
	}
	if rb, _ := payload["rollbacks"].(float64); rb < 1 {
		t.Fatalf("回滚次数 = %v, 期望至少 1", payload["rollbacks"])
	}
}

// TestSelfcheckPasses 断言内置自检全部通过。
func TestSelfcheckPasses(t *testing.T) {
	code, payload, stderr := run(t, "selfcheck")
	if code != ExitOK {
		t.Fatalf("自检退出码 = %d, 期望 0; stdout=%+v stderr=%s", code, payload, stderr)
	}
	if failed, _ := payload["failed"].(float64); failed != 0 {
		t.Fatalf("自检失败项 = %v, 期望 0; 输出 %+v", payload["failed"], payload)
	}
}

func TestRegionAndEventList(t *testing.T) {
	code, payload, stderr := run(t, "region", "list")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	if regions, _ := payload["regions"].([]any); len(regions) != len(seed.Regions()) {
		t.Fatalf("分区数 = %d", len(regions))
	}

	code, payload, stderr = run(t, "event", "list")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	if events, _ := payload["events"].([]any); len(events) != 2 {
		t.Fatalf("事件数 = %d, 期望 2", len(events))
	}
}

func TestIntensityZones(t *testing.T) {
	code, payload, stderr := run(t, "intensity", "zones", "--from", "8", "--to", "5")
	if code != ExitOK {
		t.Fatalf("退出码 = %d, stderr=%s", code, stderr)
	}
	if zones, _ := payload["zones"].([]any); len(zones) == 0 {
		t.Fatalf("zones 为空")
	}
}

func TestIntensityNegativeDistance(t *testing.T) {
	if code, _, _ := run(t, "intensity", "at", "--distance", "-5"); code != ExitBadRequest {
		t.Fatalf("退出码 = %d, 期望 %d", code, ExitBadRequest)
	}
}
