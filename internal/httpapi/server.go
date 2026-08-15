// Package httpapi 提供地震应急响应平台的查询与灾情上报接口。
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"quakeops/internal/archive"
	"quakeops/internal/batch"
	"quakeops/internal/dispatch"
	"quakeops/internal/model"
	"quakeops/internal/report"
	"quakeops/internal/roster"
	"quakeops/internal/seismic"
	"quakeops/internal/tally"
)

// ErrorCode 是对外暴露的机器可读错误码。
type ErrorCode string

const (
	// CodeEventUnknown 地震事件不存在。
	CodeEventUnknown ErrorCode = "event_unknown"
	// CodeRegionUnknown 统计分区不存在。
	CodeRegionUnknown ErrorCode = "region_unknown"
	// CodeTeamUnknown 救援队伍不存在。
	CodeTeamUnknown ErrorCode = "team_unknown"
	// CodeStationUnknown 观测台站不存在。
	CodeStationUnknown ErrorCode = "station_unknown"
	// CodeTeamUnavailable 队伍不可用。
	CodeTeamUnavailable ErrorCode = "team_unavailable"
	// CodeDuplicateTeam 队伍重复登记。
	CodeDuplicateTeam ErrorCode = "duplicate_team"
	// CodeNoCandidate 无候选队伍。
	CodeNoCandidate ErrorCode = "no_candidate"
	// CodeBadRequest 请求参数非法。
	CodeBadRequest ErrorCode = "bad_request"
	// CodeUnavailable 请求被取消或超时。
	CodeUnavailable ErrorCode = "unavailable"
	// CodeInternal 未归类的内部错误。
	CodeInternal ErrorCode = "internal"
)

var errorMapping = []struct {
	sentinel error
	status   int
	code     ErrorCode
}{
	{model.ErrEventUnknown, http.StatusNotFound, CodeEventUnknown},
	{model.ErrRegionUnknown, http.StatusNotFound, CodeRegionUnknown},
	{model.ErrTeamUnknown, http.StatusNotFound, CodeTeamUnknown},
	{model.ErrStationUnknown, http.StatusNotFound, CodeStationUnknown},
	{model.ErrTeamUnavailable, http.StatusConflict, CodeTeamUnavailable},
	{model.ErrDuplicateTeam, http.StatusConflict, CodeDuplicateTeam},
	{model.ErrCapacityExceeded, http.StatusConflict, CodeNoCandidate},
	{model.ErrNoCandidate, http.StatusConflict, CodeNoCandidate},
	{model.ErrInvalidEvent, http.StatusBadRequest, CodeBadRequest},
	{model.ErrInvalidReport, http.StatusBadRequest, CodeBadRequest},
	{model.ErrUnknownSetting, http.StatusBadRequest, CodeBadRequest},
	{model.ErrUnknownTeamKind, http.StatusBadRequest, CodeBadRequest},
	{context.Canceled, http.StatusServiceUnavailable, CodeUnavailable},
	{context.DeadlineExceeded, http.StatusServiceUnavailable, CodeUnavailable},
}

// Classify 依据错误链把领域错误映射为 HTTP 状态码与错误码。
func Classify(err error) (int, ErrorCode) {
	if err == nil {
		return http.StatusOK, ""
	}
	for _, m := range errorMapping {
		if errors.Is(err, m.sentinel) {
			return m.status, m.code
		}
	}
	return http.StatusInternalServerError, CodeInternal
}

// Server 是平台 HTTP 服务。
type Server struct {
	roster   *roster.Roster
	stations []model.Station
	events   map[string]model.Event
	tallies  map[string]*tally.Tally
	archives map[string]*archive.Archiver
	reports  *report.Builder
	planner  *dispatch.Planner
}

// Options 是构造 Server 所需的依赖。
type Options struct {
	Roster   *roster.Roster
	Stations []model.Station
	Events   []model.Event
	Tallies  map[string]*tally.Tally
	Archives map[string]*archive.Archiver
}

// New 构造 HTTP 服务。
func New(opts Options) *Server {
	events := make(map[string]model.Event, len(opts.Events))
	for _, e := range opts.Events {
		events[e.ID] = e
	}
	tallies := opts.Tallies
	if tallies == nil {
		tallies = make(map[string]*tally.Tally)
	}
	archives := opts.Archives
	if archives == nil {
		archives = make(map[string]*archive.Archiver)
	}
	return &Server{
		roster:   opts.Roster,
		stations: opts.Stations,
		events:   events,
		tallies:  tallies,
		archives: archives,
		reports:  report.NewBuilder(opts.Roster, opts.Stations),
		planner:  dispatch.NewPlanner(opts.Roster),
	}
}

// Handler 返回注册好全部路由的处理器。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/events/{id}", s.handleEvent)
	mux.HandleFunc("GET /api/events/{id}/situation", s.handleSituation)
	mux.HandleFunc("GET /api/events/{id}/stations", s.handleStations)
	mux.HandleFunc("GET /api/events/{id}/zones", s.handleZones)
	mux.HandleFunc("GET /api/events/{id}/brief", s.handleBrief)
	mux.HandleFunc("GET /api/events/{id}/archive", s.handleArchive)
	mux.HandleFunc("POST /api/events/{id}/reports", s.handleSubmitReports)
	mux.HandleFunc("GET /api/regions", s.handleRegions)
	mux.HandleFunc("GET /api/teams", s.handleTeams)
	mux.HandleFunc("GET /api/teams/{id}", s.handleTeam)
	mux.HandleFunc("POST /api/teams/{id}/skills", s.handleCertify)
	return mux
}

type errorBody struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	status, code := Classify(err)
	s.writeJSON(w, status, errorEnvelope{Error: errorBody{Code: code, Message: err.Error()}})
}

func (s *Server) badRequest(w http.ResponseWriter, msg string) {
	s.writeJSON(w, http.StatusBadRequest, errorEnvelope{Error: errorBody{Code: CodeBadRequest, Message: msg}})
}

func (s *Server) event(id string) (model.Event, error) {
	e, ok := s.events[id]
	if !ok {
		return model.Event{}, errEventUnknown(id)
	}
	return e, nil
}

func errEventUnknown(id string) error {
	return &wrapped{msg: "httpapi: 地震事件 " + id + " 不存在", err: model.ErrEventUnknown}
}

type wrapped struct {
	msg string
	err error
}

func (w *wrapped) Error() string { return w.msg }
func (w *wrapped) Unwrap() error { return w.err }

func (s *Server) tallyFor(id string) *tally.Tally {
	t, ok := s.tallies[id]
	if !ok {
		t = tally.New(id)
		s.tallies[id] = t
	}
	return t
}

func (s *Server) archiveFor(id string) *archive.Archiver {
	a, ok := s.archives[id]
	if !ok {
		a = archive.New(id)
		s.archives[id] = a
	}
	return a
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	c := s.roster.Counts()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"service":  "quakeops",
		"events":   len(s.events),
		"teams":    c.Teams,
		"regions":  c.Regions,
		"stations": len(s.stations),
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	out := make([]model.Event, 0, len(s.events))
	for _, e := range s.events {
		out = append(out, e)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleSituation(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	rep, err := s.reports.Situation(e, s.tallyFor(e.ID))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleStations(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	lines, err := s.reports.Stations(e)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"stations": lines})
}

func (s *Server) handleZones(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	from, to := 9.0, 5.0
	if raw := strings.TrimSpace(r.URL.Query().Get("from")); raw != "" {
		v, perr := strconv.ParseFloat(raw, 64)
		if perr != nil {
			s.badRequest(w, "httpapi: from 需为数字")
			return
		}
		from = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("to")); raw != "" {
		v, perr := strconv.ParseFloat(raw, 64)
		if perr != nil {
			s.badRequest(w, "httpapi: to 需为数字")
			return
		}
		to = v
	}
	zones, err := seismic.Zones(e, from, to)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"zones": zones})
}

func (s *Server) handleBrief(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	departAt := time.Now()
	if raw := strings.TrimSpace(r.URL.Query().Get("depart_at")); raw != "" {
		parsed, perr := time.Parse(time.RFC3339, raw)
		if perr != nil {
			s.badRequest(w, "httpapi: depart_at 需为 RFC3339 时间")
			return
		}
		departAt = parsed
	}
	brief, err := s.planner.Compose(e, s.tallyFor(e.ID), departAt)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, brief)
}

func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, s.archiveFor(e.ID).Stats())
}

type submitRequest struct {
	BatchSize int                  `json:"batch_size"`
	Records   []model.DamageReport `json:"records"`
}

func (s *Server) handleSubmitReports(w http.ResponseWriter, r *http.Request) {
	e, err := s.event(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	var body submitRequest
	if derr := json.NewDecoder(r.Body).Decode(&body); derr != nil {
		s.badRequest(w, "httpapi: 请求体不是合法 JSON")
		return
	}
	if len(body.Records) == 0 {
		s.badRequest(w, "httpapi: records 不得为空")
		return
	}
	size := body.BatchSize
	if size <= 0 {
		size = 3
	}

	envelopes, err := batch.Envelopes(e.ID, body.Records, size)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if verr := batch.Validate(envelopes, size); verr != nil {
		s.writeError(w, verr)
		return
	}

	a := s.archiveFor(e.ID)
	before := a.Count()
	if cerr := a.Commit(body.Records); cerr != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":            errorBody{Code: CodeBadRequest, Message: cerr.Error()},
			"archived_before":  before,
			"archived_after":   a.Count(),
			"archive_rollback": a.Rollbacks(),
		})
		return
	}
	s.tallyFor(e.ID).AddAll(body.Records)

	s.writeJSON(w, http.StatusAccepted, map[string]any{
		"event_id":       e.ID,
		"envelopes":      len(envelopes),
		"records":        len(body.Records),
		"casualties":     batch.TotalCasualties(envelopes),
		"archived_total": a.Count(),
		"tally_total":    s.tallyFor(e.ID).Total(),
	})
}

func (s *Server) handleRegions(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"regions": s.roster.Regions()})
}

func (s *Server) handleTeams(w http.ResponseWriter, r *http.Request) {
	if raw := strings.TrimSpace(r.URL.Query().Get("kind")); raw != "" {
		kind, err := model.ParseTeamKind(raw)
		if err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"teams": s.roster.TeamsByKind(kind)})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"teams": s.roster.Teams()})
}

func (s *Server) handleTeam(w http.ResponseWriter, r *http.Request) {
	t, err := s.roster.Team(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, t)
}

type certifyRequest struct {
	Code  string `json:"code"`
	Level int    `json:"level"`
}

func (s *Server) handleCertify(w http.ResponseWriter, r *http.Request) {
	var body certifyRequest
	if derr := json.NewDecoder(r.Body).Decode(&body); derr != nil {
		s.badRequest(w, "httpapi: 请求体不是合法 JSON")
		return
	}
	id := r.PathValue("id")
	if err := s.roster.Certify(id, body.Code, body.Level); err != nil {
		s.writeError(w, err)
		return
	}
	t, err := s.roster.Team(id)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"team_id": id, "skills": t.Skills})
}
