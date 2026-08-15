package dispatch

import (
	"testing"
	"time"

	"quakeops/internal/model"
	"quakeops/internal/seed"
	"quakeops/internal/tally"
)

func fixture(t *testing.T) (*Planner, *tally.Tally) {
	t.Helper()
	r, err := seed.Load()
	if err != nil {
		t.Fatalf("seed.Load 失败: %v", err)
	}
	tl := tally.New(seed.EventID)
	tl.AddAll(seed.DamageReports())
	return NewPlanner(r), tl
}

func TestNeedsPrioritisesHeavyUSAR(t *testing.T) {
	p, tl := fixture(t)
	needs := p.Needs(tl)
	if len(needs) == 0 {
		t.Fatalf("需求列表为空")
	}
	for i := 1; i < len(needs); i++ {
		if needs[i].Priority > needs[i-1].Priority {
			t.Fatalf("需求未按优先级降序: %+v", needs)
		}
	}
	var heavy bool
	for _, n := range needs {
		if n.Kind == model.KindHeavyUSAR && n.RegionCode == "id-maluku" {
			heavy = true
		}
	}
	if !heavy {
		t.Fatalf("重灾区应产生重型救援队需求: %+v", needs)
	}
}

func TestPlanAssignsDistinctTeams(t *testing.T) {
	p, tl := fixture(t)
	departAt := time.Date(2026, time.August, 15, 16, 0, 0, 0, time.UTC)
	assignments, problems := p.Plan(seed.MainEvent(), p.Needs(tl), departAt)
	if len(assignments) == 0 {
		t.Fatalf("派遣方案为空, 问题: %v", problems)
	}
	seen := map[string]struct{}{}
	for _, a := range assignments {
		if _, dup := seen[a.TeamID]; dup {
			t.Fatalf("队伍 %s 被重复派遣", a.TeamID)
		}
		seen[a.TeamID] = struct{}{}
		if a.LeadTime() <= 0 {
			t.Errorf("派遣 %s 抵达时长非正", a.TeamID)
		}
		if a.EventID != seed.EventID {
			t.Errorf("派遣 %s 事件编号 = %s", a.TeamID, a.EventID)
		}
	}
	for i := 1; i < len(assignments); i++ {
		if assignments[i].Priority > assignments[i-1].Priority {
			t.Fatalf("派遣未按优先级降序: %+v", assignments)
		}
	}
}

func TestPlanReportsNoCandidate(t *testing.T) {
	p, tl := fixture(t)
	needs := p.Needs(tl)
	// 把所有通信保障队设为非待命，制造无候选场景。
	for _, team := range []string{"CN-COM-01", "CN-COM-02"} {
		if err := p.roster.SetStandby(team, false); err != nil {
			t.Fatalf("SetStandby 失败: %v", err)
		}
	}
	extra := append(needs, Need{RegionCode: "id-papua", Kind: model.KindCommunication, Priority: 85, Reason: "通信中断"})
	_, problems := p.Plan(seed.MainEvent(), extra, time.Now())
	if len(problems) == 0 {
		t.Fatalf("无候选队伍时应报告问题")
	}
}

func TestComposeBrief(t *testing.T) {
	p, tl := fixture(t)
	brief, err := p.Compose(seed.MainEvent(), tl, time.Date(2026, time.August, 15, 16, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Compose 返回错误: %v", err)
	}
	if brief.EventID != seed.EventID {
		t.Errorf("事件编号 = %s", brief.EventID)
	}
	if brief.Severity != "level-1" {
		t.Errorf("响应级别 = %s, 期望 level-1", brief.Severity)
	}
	if !brief.Tsunami {
		t.Errorf("应发布海啸关注")
	}
	if len(brief.Zones) == 0 {
		t.Errorf("烈度圈为空")
	}
	if len(brief.Assignments) == 0 {
		t.Errorf("派遣方案为空")
	}
}

func TestLeadTimeGrowsWithDistance(t *testing.T) {
	near := leadTimeFor(0)
	far := leadTimeFor(3000)
	if near != 4*time.Hour {
		t.Errorf("零距离抵达时长 = %v, 期望 4h", near)
	}
	if far <= near {
		t.Errorf("远距离抵达时长 %v 应大于近距离 %v", far, near)
	}
	if leadTimeFor(-100) != 4*time.Hour {
		t.Errorf("负距离应按 0 处理")
	}
}
