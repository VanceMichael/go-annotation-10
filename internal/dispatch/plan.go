// Package dispatch 依据灾情与烈度分布生成救援力量派遣方案。
package dispatch

import (
	"fmt"
	"sort"
	"time"

	"quakeops/internal/model"
	"quakeops/internal/roster"
	"quakeops/internal/seismic"
	"quakeops/internal/tally"
)

// Need 表示某分区的救援力量需求。
type Need struct {
	RegionCode string         `json:"region_code"`
	Kind       model.TeamKind `json:"kind"`
	Priority   int            `json:"priority"`
	Reason     string         `json:"reason"`
}

// Planner 生成派遣方案。
type Planner struct {
	roster *roster.Roster
}

// NewPlanner 构造派遣规划器。
func NewPlanner(r *roster.Roster) *Planner {
	return &Planner{roster: r}
}

// Needs 依据灾情汇总推导各分区的力量需求，按优先级降序。
func (p *Planner) Needs(t *tally.Tally) []Need {
	out := make([]Need, 0, 8)
	for _, code := range t.Regions() {
		c, ok := t.Region(code)
		if !ok {
			continue
		}
		switch {
		case c.Collapsed >= 100 || c.Casualties >= 20:
			out = append(out, Need{code, model.KindHeavyUSAR, 90, "大量建筑倒塌或人员伤亡集中"})
		case c.Collapsed >= 20 || c.Casualties >= 5:
			out = append(out, Need{code, model.KindMediumUSAR, 70, "局部建筑倒塌"})
		}
		if c.Injured >= 30 {
			out = append(out, Need{code, model.KindMedical, 80, "伤员规模超出当地救治能力"})
		}
		if c.Displaced >= 200 {
			out = append(out, Need{code, model.KindEngineering, 60, "大规模人员安置需要工程保障"})
		}
		if c.Reports == 0 {
			out = append(out, Need{code, model.KindCommunication, 85, "分区通信中断，无灾情上报"})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		if out[i].RegionCode != out[j].RegionCode {
			return out[i].RegionCode < out[j].RegionCode
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// Plan 为给定需求匹配待命队伍，生成派遣方案。
// 同一支队伍不会被重复派遣；无可用队伍时该条需求返回 model.ErrNoCandidate。
func (p *Planner) Plan(e model.Event, needs []Need, departAt time.Time) ([]model.Assignment, []error) {
	used := make(map[string]struct{})
	out := make([]model.Assignment, 0, len(needs))
	var problems []error

	for _, need := range needs {
		candidates := p.roster.TeamsByKind(need.Kind)
		var picked *roster.Team
		bestDistance := -1.0
		for _, team := range candidates {
			if !team.Standby {
				continue
			}
			if _, taken := used[team.ID]; taken {
				continue
			}
			d := model.GreatCircleKM(e.Latitude, e.Longitude, team.Latitude, team.Longitude)
			if picked == nil || d < bestDistance {
				picked = team
				bestDistance = d
			}
		}
		if picked == nil {
			problems = append(problems, fmt.Errorf("%w: 分区 %s 需要 %s",
				model.ErrNoCandidate, need.RegionCode, need.Kind.DisplayName()))
			continue
		}
		used[picked.ID] = struct{}{}
		out = append(out, model.Assignment{
			TeamID:     picked.ID,
			EventID:    e.ID,
			RegionCode: need.RegionCode,
			DepartAt:   departAt,
			ArriveBy:   departAt.Add(leadTimeFor(bestDistance)),
			Priority:   need.Priority,
		})
	}
	model.SortAssignments(out)
	return out, problems
}

// leadTimeFor 按距离估算抵达时长：空运巡航 600 km/h，另加 4 小时集结与转运。
func leadTimeFor(distanceKM float64) time.Duration {
	if distanceKM < 0 {
		distanceKM = 0
	}
	hours := distanceKM/600.0 + 4
	return time.Duration(hours * float64(time.Hour))
}

// Brief 是派遣简报。
type Brief struct {
	EventID     string             `json:"event_id"`
	Severity    string             `json:"severity"`
	Tsunami     bool               `json:"tsunami_watch"`
	Zones       []seismic.Zone     `json:"zones"`
	Needs       []Need             `json:"needs"`
	Assignments []model.Assignment `json:"assignments"`
	Unmet       []string           `json:"unmet"`
}

// Compose 生成完整派遣简报。
func (p *Planner) Compose(e model.Event, t *tally.Tally, departAt time.Time) (Brief, error) {
	zones, err := seismic.Zones(e, 9, 5)
	if err != nil {
		return Brief{}, err
	}
	needs := p.Needs(t)
	assignments, problems := p.Plan(e, needs, departAt)
	unmet := make([]string, 0, len(problems))
	for _, pb := range problems {
		unmet = append(unmet, pb.Error())
	}
	return Brief{
		EventID:     e.ID,
		Severity:    string(e.Severity()),
		Tsunami:     seismic.TsunamiWatch(e),
		Zones:       zones,
		Needs:       needs,
		Assignments: assignments,
		Unmet:       unmet,
	}, nil
}
