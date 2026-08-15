// Package cli 实现 quakectl 命令行界面。
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"quakeops/internal/archive"
	"quakeops/internal/batch"
	"quakeops/internal/dispatch"
	"quakeops/internal/httpapi"
	"quakeops/internal/model"
	"quakeops/internal/report"
	"quakeops/internal/roster"
	"quakeops/internal/seed"
	"quakeops/internal/seismic"
	"quakeops/internal/tally"
)

// 退出码约定。上层脚本依赖这些取值区分失败类别。
const (
	// ExitOK 正常结束。
	ExitOK = 0
	// ExitUsage 命令行用法错误或未归类的内部错误。
	ExitUsage = 1
	// ExitBadRequest 参数非法。
	ExitBadRequest = 2
	// ExitConflict 业务冲突：队伍不可用、无候选力量等。
	ExitConflict = 3
	// ExitNotFound 资源不存在。
	ExitNotFound = 5
)

// Version 是当前构建版本。
const Version = "0.3.0"

const usage = `quakectl —— 地震应急响应与救援力量调度平台命令行

用法:
  quakectl <命令> [子命令] [参数]

命令:
  event list         列出地震事件
  event show         查看单个事件详情与响应级别
  intensity at       估算指定震中距处的烈度
  intensity zones    输出烈度圈半径
  station list       输出台站烈度与震源距报表
  region list        列出统计分区
  team list          列出救援队伍
  team certify       为队伍补录专业能力标记
  tally ingest       演练多通道并发灾情汇总
  situation report   生成灾情态势报表
  dispatch brief     生成派遣简报
  report submit      分批上报灾情并事务化归档
  serve              启动 HTTP 服务
  selfcheck          运行内置自检
  version            输出版本信息

退出码:
  0 成功  1 用法或内部错误  2 参数非法  3 业务冲突  5 资源不存在
`

type app struct {
	roster   *roster.Roster
	stations []model.Station
	events   map[string]model.Event
	tally    *tally.Tally
	archive  *archive.Archiver
	reports  *report.Builder
	planner  *dispatch.Planner
	stdout   io.Writer
	stderr   io.Writer
}

func newApp(stdout, stderr io.Writer) (*app, error) {
	r, err := seed.Load()
	if err != nil {
		return nil, err
	}
	events := make(map[string]model.Event)
	for _, e := range seed.Events() {
		events[e.ID] = e
	}
	tl := tally.New(seed.EventID)
	tl.AddAll(seed.DamageReports())
	arc := archive.New(seed.EventID)
	if cerr := arc.Commit(seed.DamageReports()); cerr != nil {
		return nil, fmt.Errorf("cli: 初始化归档失败: %w", cerr)
	}
	return &app{
		roster:   r,
		stations: seed.Stations(),
		events:   events,
		tally:    tl,
		archive:  arc,
		reports:  report.NewBuilder(r, seed.Stations()),
		planner:  dispatch.NewPlanner(r),
		stdout:   stdout,
		stderr:   stderr,
	}, nil
}

// Run 执行一次命令行调用并返回退出码。
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stdout, usage)
		return ExitOK
	}
	a, err := newApp(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "初始化失败: %v\n", err)
		return ExitUsage
	}
	code, err := a.route(args)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
	}
	return code
}

func (a *app) route(args []string) (int, error) {
	switch args[0] {
	case "version":
		fmt.Fprintf(a.stdout, "quakectl %s\n", Version)
		return ExitOK, nil
	case "event":
		return a.runEvent(args[1:])
	case "intensity":
		return a.runIntensity(args[1:])
	case "station":
		return a.runStation(args[1:])
	case "region":
		return a.runRegion(args[1:])
	case "team":
		return a.runTeam(args[1:])
	case "tally":
		return a.runTally(args[1:])
	case "situation":
		return a.runSituation(args[1:])
	case "dispatch":
		return a.runDispatch(args[1:])
	case "report":
		return a.runReport(args[1:])
	case "serve":
		return a.runServe(args[1:])
	case "selfcheck":
		return a.runSelfcheck(args[1:])
	default:
		fmt.Fprint(a.stderr, usage)
		return ExitUsage, fmt.Errorf("未知命令 %q", args[0])
	}
}

func (a *app) emit(payload any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

// classify 把领域错误映射为退出码，映射依据是错误链中的哨兵错误。
func classify(err error) int {
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, model.ErrTeamUnavailable),
		errors.Is(err, model.ErrDuplicateTeam),
		errors.Is(err, model.ErrNoCandidate),
		errors.Is(err, model.ErrCapacityExceeded):
		return ExitConflict
	case errors.Is(err, model.ErrEventUnknown),
		errors.Is(err, model.ErrRegionUnknown),
		errors.Is(err, model.ErrTeamUnknown),
		errors.Is(err, model.ErrStationUnknown):
		return ExitNotFound
	case errors.Is(err, model.ErrInvalidEvent),
		errors.Is(err, model.ErrInvalidReport),
		errors.Is(err, model.ErrUnknownSetting),
		errors.Is(err, model.ErrUnknownTeamKind):
		return ExitBadRequest
	default:
		return ExitUsage
	}
}

func (a *app) event(id string) (model.Event, error) {
	if id == "" {
		id = seed.EventID
	}
	e, ok := a.events[id]
	if !ok {
		return model.Event{}, fmt.Errorf("%w: %s", model.ErrEventUnknown, id)
	}
	return e, nil
}

func (a *app) runEvent(args []string) (int, error) {
	if len(args) == 0 {
		return ExitUsage, errors.New("event 需要子命令: list 或 show")
	}
	fs := flag.NewFlagSet("event "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	idFlag := fs.String("id", "", "事件编号")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	switch args[0] {
	case "list":
		out := make([]model.Event, 0, len(a.events))
		for _, e := range a.events {
			out = append(out, e)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return ExitOK, a.emit(map[string]any{"events": out})
	case "show":
		e, err := a.event(*idFlag)
		if err != nil {
			return classify(err), err
		}
		return ExitOK, a.emit(map[string]any{
			"event":         e,
			"severity":      string(e.Severity()),
			"severity_name": e.Severity().DisplayName(),
			"shallow":       e.Shallow(),
			"tsunami_watch": seismic.TsunamiWatch(e),
			"setting_name":  e.Setting.DisplayName(),
		})
	default:
		return ExitUsage, fmt.Errorf("未知子命令 event %q", args[0])
	}
}

func (a *app) runIntensity(args []string) (int, error) {
	if len(args) == 0 {
		return ExitUsage, errors.New("intensity 需要子命令: at 或 zones")
	}
	fs := flag.NewFlagSet("intensity "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	idFlag := fs.String("event", "", "事件编号")
	distFlag := fs.Float64("distance", 0, "震中距，单位公里")
	fromFlag := fs.Float64("from", 9, "烈度圈起始烈度")
	toFlag := fs.Float64("to", 5, "烈度圈结束烈度")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	e, err := a.event(*idFlag)
	if err != nil {
		return classify(err), err
	}
	switch args[0] {
	case "at":
		if *distFlag < 0 {
			return ExitBadRequest, errors.New("--distance 不得为负")
		}
		i, err := seismic.EstimateIntensity(e, *distFlag)
		if err != nil {
			return classify(err), err
		}
		return ExitOK, a.emit(map[string]any{
			"event_id":                e.ID,
			"magnitude":               e.Magnitude,
			"depth_km":                e.DepthKM,
			"epicentral_distance_km":  *distFlag,
			"hypocentral_distance_km": seismic.HypocentralDistanceKM(*distFlag, e.DepthKM),
			"intensity":               i,
		})
	case "zones":
		zones, err := seismic.Zones(e, *fromFlag, *toFlag)
		if err != nil {
			return classify(err), err
		}
		return ExitOK, a.emit(map[string]any{"event_id": e.ID, "zones": zones})
	default:
		return ExitUsage, fmt.Errorf("未知子命令 intensity %q", args[0])
	}
}

func (a *app) runStation(args []string) (int, error) {
	if len(args) == 0 || args[0] != "list" {
		return ExitUsage, errors.New("station 需要子命令: list")
	}
	fs := flag.NewFlagSet("station list", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	idFlag := fs.String("event", "", "事件编号")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	e, err := a.event(*idFlag)
	if err != nil {
		return classify(err), err
	}
	lines, err := a.reports.Stations(e)
	if err != nil {
		return classify(err), err
	}
	return ExitOK, a.emit(map[string]any{"event_id": e.ID, "depth_km": e.DepthKM, "stations": lines})
}

func (a *app) runRegion(args []string) (int, error) {
	if len(args) == 0 || args[0] != "list" {
		return ExitUsage, errors.New("region 需要子命令: list")
	}
	return ExitOK, a.emit(map[string]any{"regions": a.roster.Regions()})
}

func (a *app) runTeam(args []string) (int, error) {
	if len(args) == 0 {
		return ExitUsage, errors.New("team 需要子命令: list 或 certify")
	}
	fs := flag.NewFlagSet("team "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	kindFlag := fs.String("kind", "", "按队伍类型筛选")
	idFlag := fs.String("id", "", "队伍编号")
	codeFlag := fs.String("code", "", "能力代码")
	levelFlag := fs.Int("level", 0, "能力等级 1-5")
	eventFlag := fs.String("event", "", "事件编号")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	switch args[0] {
	case "list":
		e, err := a.event(*eventFlag)
		if err != nil {
			return classify(err), err
		}
		lines := a.reports.Teams(e)
		if *kindFlag != "" {
			kind, kerr := model.ParseTeamKind(*kindFlag)
			if kerr != nil {
				return classify(kerr), kerr
			}
			filtered := make([]report.TeamLine, 0, len(lines))
			for _, l := range lines {
				if l.Kind == string(kind) {
					filtered = append(filtered, l)
				}
			}
			lines = filtered
		}
		return ExitOK, a.emit(map[string]any{"teams": lines})
	case "certify":
		if *idFlag == "" || *codeFlag == "" {
			return ExitBadRequest, errors.New("team certify 需要 --id 和 --code")
		}
		if err := a.roster.Certify(*idFlag, *codeFlag, *levelFlag); err != nil {
			return classify(err), err
		}
		t, err := a.roster.Team(*idFlag)
		if err != nil {
			return classify(err), err
		}
		return ExitOK, a.emit(map[string]any{
			"team_id": t.ID,
			"skills":  t.Skills,
			"codes":   t.SkillCodes(),
		})
	default:
		return ExitUsage, fmt.Errorf("未知子命令 team %q", args[0])
	}
}

// runTally 演练灾情汇总高峰：多个上报通道并发写入同一张汇总表。
func (a *app) runTally(args []string) (int, error) {
	if len(args) == 0 || args[0] != "ingest" {
		return ExitUsage, errors.New("tally 需要子命令: ingest")
	}
	fs := flag.NewFlagSet("tally ingest", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	workersFlag := fs.Int("channels", 24, "并发上报通道数")
	perFlag := fs.Int("per-channel", 60, "每个通道上报条数")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	if *workersFlag <= 0 || *perFlag <= 0 {
		return ExitBadRequest, errors.New("--channels 与 --per-channel 必须为正")
	}

	tl := tally.New(seed.EventID)
	reportedAt := seed.MainEvent().OriginAt.Add(time.Hour)

	var wg sync.WaitGroup
	wg.Add(*workersFlag)
	start := make(chan struct{})
	for w := 0; w < *workersFlag; w++ {
		go func(channel int) {
			defer wg.Done()
			<-start
			for i := 0; i < *perFlag; i++ {
				tl.Add(model.DamageReport{
					RegionCode: fmt.Sprintf("ch-%03d-%02d", i, channel),
					EventID:    seed.EventID,
					Casualties: 1,
					Injured:    2,
					Displaced:  3,
					Collapsed:  4,
					ReportedAt: reportedAt,
					Source:     fmt.Sprintf("通道-%02d", channel),
				})
			}
		}(w)
	}
	close(start)
	wg.Wait()

	expected := *workersFlag * *perFlag
	total := tl.Total()
	consistent := total.Reports == expected && total.Casualties == expected && len(tl.Regions()) == expected

	payload := map[string]any{
		"channels":         *workersFlag,
		"per_channel":      *perFlag,
		"expected_reports": expected,
		"reports":          total.Reports,
		"casualties":       total.Casualties,
		"regions":          len(tl.Regions()),
		"consistent":       consistent,
	}
	if err := a.emit(payload); err != nil {
		return ExitUsage, err
	}
	if !consistent {
		return ExitUsage, fmt.Errorf("灾情汇总不一致: 期望 %d 条, 实际 %d 条", expected, total.Reports)
	}
	return ExitOK, nil
}

func (a *app) runSituation(args []string) (int, error) {
	if len(args) == 0 || args[0] != "report" {
		return ExitUsage, errors.New("situation 需要子命令: report")
	}
	fs := flag.NewFlagSet("situation report", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	idFlag := fs.String("event", "", "事件编号")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	e, err := a.event(*idFlag)
	if err != nil {
		return classify(err), err
	}
	rep, err := a.reports.Situation(e, a.tally)
	if err != nil {
		return classify(err), err
	}
	return ExitOK, a.emit(rep)
}

func (a *app) runDispatch(args []string) (int, error) {
	if len(args) == 0 || args[0] != "brief" {
		return ExitUsage, errors.New("dispatch 需要子命令: brief")
	}
	fs := flag.NewFlagSet("dispatch brief", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	idFlag := fs.String("event", "", "事件编号")
	departFlag := fs.String("depart", "2026-08-15T16:00:00Z", "出动时刻, RFC3339")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}
	e, err := a.event(*idFlag)
	if err != nil {
		return classify(err), err
	}
	departAt, perr := time.Parse(time.RFC3339, *departFlag)
	if perr != nil {
		return ExitBadRequest, fmt.Errorf("--depart 需为 RFC3339 时间, 收到 %q", *departFlag)
	}
	brief, err := a.planner.Compose(e, a.tally, departAt)
	if err != nil {
		return classify(err), err
	}
	return ExitOK, a.emit(brief)
}

func (a *app) runReport(args []string) (int, error) {
	if len(args) == 0 || args[0] != "submit" {
		return ExitUsage, errors.New("report 需要子命令: submit")
	}
	fs := flag.NewFlagSet("report submit", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	sizeFlag := fs.Int("batch-size", 3, "单个报文最大记录条数")
	injectFlag := fs.Bool("inject-invalid", false, "在批次中混入一条非法记录，用于演练回滚")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage, err
	}

	records := extraReports()
	if *injectFlag {
		broken := records[0]
		broken.RegionCode = "id-aru"
		broken.Casualties = -1
		records = append(records, broken)
	}

	envelopes, err := batch.Envelopes(seed.EventID, records, *sizeFlag)
	if err != nil {
		return ExitBadRequest, err
	}

	before := a.archive.Count()
	commitErr := a.archive.Commit(records)
	after := a.archive.Count()

	payload := map[string]any{
		"event_id":        seed.EventID,
		"submitted":       len(records),
		"envelopes":       len(envelopes),
		"envelope_sizes":  envelopeSizes(envelopes),
		"casualties":      batch.TotalCasualties(envelopes),
		"archived_before": before,
		"archived_after":  after,
		"commits":         a.archive.Commits(),
		"rollbacks":       a.archive.Rollbacks(),
		"ok":              commitErr == nil,
	}
	if commitErr != nil {
		payload["message"] = commitErr.Error()
	}
	if err := a.emit(payload); err != nil {
		return ExitUsage, err
	}
	if commitErr != nil {
		return classify(commitErr), commitErr
	}
	a.tally.AddAll(records)
	return ExitOK, nil
}

func envelopeSizes(envelopes []batch.Envelope) []int {
	out := make([]int, 0, len(envelopes))
	for _, e := range envelopes {
		out = append(out, e.Size())
	}
	return out
}

func extraReports() []model.DamageReport {
	base := time.Date(2026, time.August, 15, 18, 0, 0, 0, time.UTC)
	rows := []struct {
		region               string
		casualties, injured  int
		displaced, collapsed int
		offsetMin            int
	}{
		{"id-banda", 2, 8, 40, 9, 0},
		{"id-maluku", 6, 25, 210, 61, 15},
		{"id-seram", 1, 4, 30, 7, 30},
		{"id-kei", 3, 12, 70, 15, 45},
		{"id-tanimbar", 1, 3, 20, 4, 60},
	}
	out := make([]model.DamageReport, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.DamageReport{
			RegionCode: r.region,
			EventID:    seed.EventID,
			Casualties: r.casualties,
			Injured:    r.injured,
			Displaced:  r.displaced,
			Collapsed:  r.collapsed,
			ReportedAt: base.Add(time.Duration(r.offsetMin) * time.Minute),
			Source:     "演练通道",
		})
	}
	return out
}

func (a *app) runServe(args []string) (int, error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	addrFlag := fs.String("addr", "127.0.0.1:8080", "监听地址")
	if err := fs.Parse(args); err != nil {
		return ExitUsage, err
	}
	srv := httpapi.New(httpapi.Options{
		Roster:   a.roster,
		Stations: a.stations,
		Events:   seed.Events(),
		Tallies:  map[string]*tally.Tally{seed.EventID: a.tally},
		Archives: map[string]*archive.Archiver{seed.EventID: a.archive},
	})
	fmt.Fprintf(a.stdout, "quakectl serve 监听 %s\n", *addrFlag)
	server := &http.Server{
		Addr:              *addrFlag,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return ExitUsage, err
	}
	return ExitOK, nil
}

func (a *app) runSelfcheck(args []string) (int, error) {
	fs := flag.NewFlagSet("selfcheck", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	if err := fs.Parse(args); err != nil {
		return ExitUsage, err
	}

	checks := make([]map[string]any, 0, 8)
	add := func(name string, ok bool, detail string) {
		checks = append(checks, map[string]any{"check": name, "ok": ok, "detail": detail})
	}

	e := seed.MainEvent()
	counts := a.roster.Counts()
	add("roster", counts.Teams == len(seed.Teams()) && counts.Regions == len(seed.Regions()),
		fmt.Sprintf("队伍 %d 支, 分区 %d 个", counts.Teams, counts.Regions))

	// 震源距必须不小于震源深度。
	hypo := seismic.HypocentralDistanceKM(0, e.DepthKM)
	add("hypocentral-distance", hypo >= e.DepthKM-1e-9,
		fmt.Sprintf("震中正上方震源距 %.2fkm, 震源深度 %.2fkm", hypo, e.DepthKM))

	epi, err := seismic.EstimateIntensity(e, 0)
	if err != nil {
		return classify(err), err
	}
	add("epicenter-intensity", epi < 11,
		fmt.Sprintf("震中烈度 %.3f 度（深 %.0fkm 的 M%.1f 事件应低于 11 度）", epi, e.DepthKM, e.Magnitude))

	// 灾情汇总合计必须与内置数据一致。
	add("tally-total", a.tally.Total().Casualties == seed.TotalCasualties(),
		fmt.Sprintf("汇总死亡 %d 人, 内置数据 %d 人", a.tally.Total().Casualties, seed.TotalCasualties()))

	// 分批切分必须内容守恒。
	envelopes, err := batch.Envelopes(seed.EventID, seed.DamageReports(), 3)
	if err != nil {
		return classify(err), err
	}
	add("batch-conserved", batch.TotalCasualties(envelopes) == seed.TotalCasualties(),
		fmt.Sprintf("分批后死亡合计 %d 人, 内置数据 %d 人", batch.TotalCasualties(envelopes), seed.TotalCasualties()))

	// 归档必须与内置灾情条数一致。
	add("archive-count", a.archive.Count() == len(seed.DamageReports()),
		fmt.Sprintf("归档 %d 条, 内置 %d 条", a.archive.Count(), len(seed.DamageReports())))

	// 失败批次必须整批回滚。
	probe := archive.New(seed.EventID)
	okRec := seed.DamageReports()[0]
	badRec := okRec
	badRec.Casualties = -1
	rollbackErr := probe.Commit([]model.DamageReport{okRec, badRec})
	add("archive-rollback", rollbackErr != nil && probe.Count() == 0,
		fmt.Sprintf("含非法记录批次返回错误 = %v, 归档残留 %d 条", rollbackErr != nil, probe.Count()))

	// 未预置能力的队伍必须可以补录能力标记。
	fresh := roster.NewTeam("PROBE-1", "自检队伍", model.KindMediumUSAR, "自检", 10, nil)
	certifyErr := fresh.Certify("probe-skill", 3)
	add("certify-fresh-team", certifyErr == nil && fresh.SkillLevel("probe-skill") == 3,
		fmt.Sprintf("补录返回 %v, 等级 %d", certifyErr, fresh.SkillLevel("probe-skill")))

	sort.Slice(checks, func(i, j int) bool {
		return checks[i]["check"].(string) < checks[j]["check"].(string)
	})
	failed := 0
	for _, c := range checks {
		if !c["ok"].(bool) {
			failed++
		}
	}
	if err := a.emit(map[string]any{"checks": checks, "failed": failed}); err != nil {
		return ExitUsage, err
	}
	if failed > 0 {
		return ExitUsage, fmt.Errorf("自检失败 %d 项", failed)
	}
	return ExitOK, nil
}
