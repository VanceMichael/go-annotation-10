// Package report 生成地震应急响应的统计报表。
package report

import (
	"fmt"
	"sort"

	"quakeops/internal/model"
	"quakeops/internal/roster"
	"quakeops/internal/seismic"
	"quakeops/internal/tally"
)

// RegionLine 是分区维度的报表行。
type RegionLine struct {
	RegionCode string  `json:"region_code"`
	RegionName string  `json:"region_name"`
	Population int     `json:"population"`
	Reports    int     `json:"reports"`
	Casualties int     `json:"casualties"`
	Injured    int     `json:"injured"`
	Displaced  int     `json:"displaced"`
	Collapsed  int     `json:"collapsed"`
	AffectedPM float64 `json:"affected_per_mille"`
}

// SituationReport 是灾情态势报表。
type SituationReport struct {
	EventID       string         `json:"event_id"`
	EventName     string         `json:"event_name"`
	Magnitude     float64        `json:"magnitude"`
	DepthKM       float64        `json:"depth_km"`
	Severity      string         `json:"severity"`
	SeverityName  string         `json:"severity_name"`
	Setting       string         `json:"setting"`
	TsunamiWatch  bool           `json:"tsunami_watch"`
	Regions       []RegionLine   `json:"regions"`
	TotalReports  int            `json:"total_reports"`
	TotalCasualty int            `json:"total_casualties"`
	TotalInjured  int            `json:"total_injured"`
	Zones         []seismic.Zone `json:"zones"`
	Stations      []string       `json:"affected_stations"`
}

// Builder 组装报表所需的数据源。
type Builder struct {
	roster   *roster.Roster
	stations []model.Station
}

// NewBuilder 构造报表生成器。
func NewBuilder(r *roster.Roster, stations []model.Station) *Builder {
	return &Builder{roster: r, stations: stations}
}

// Situation 生成灾情态势报表。
func (b *Builder) Situation(e model.Event, t *tally.Tally) (SituationReport, error) {
	zones, err := seismic.Zones(e, 9, 5)
	if err != nil {
		return SituationReport{}, fmt.Errorf("report: 计算烈度圈失败: %w", err)
	}
	stations, err := seismic.AffectedStations(e, b.stations, 5)
	if err != nil {
		return SituationReport{}, fmt.Errorf("report: 筛选受影响台站失败: %w", err)
	}

	rep := SituationReport{
		EventID:      e.ID,
		EventName:    e.Name,
		Magnitude:    e.Magnitude,
		DepthKM:      e.DepthKM,
		Severity:     string(e.Severity()),
		SeverityName: e.Severity().DisplayName(),
		Setting:      string(e.Setting),
		TsunamiWatch: seismic.TsunamiWatch(e),
		Zones:        zones,
		Stations:     stations,
	}

	for _, code := range t.Regions() {
		c, ok := t.Region(code)
		if !ok {
			continue
		}
		line := RegionLine{
			RegionCode: code,
			Reports:    c.Reports,
			Casualties: c.Casualties,
			Injured:    c.Injured,
			Displaced:  c.Displaced,
			Collapsed:  c.Collapsed,
		}
		if region, rerr := b.roster.Region(code); rerr == nil {
			line.RegionName = region.Name
			line.Population = region.Population
			if region.Population > 0 {
				line.AffectedPM = float64(c.Total()) / float64(region.Population) * 1000
			}
		}
		rep.Regions = append(rep.Regions, line)
		rep.TotalReports += c.Reports
		rep.TotalCasualty += c.Casualties
		rep.TotalInjured += c.Injured
	}
	sort.Slice(rep.Regions, func(i, j int) bool { return rep.Regions[i].RegionCode < rep.Regions[j].RegionCode })
	return rep, nil
}

// StationLine 是台站维度的报表行。
type StationLine struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Online      bool    `json:"online"`
	DistanceKM  float64 `json:"epicentral_distance_km"`
	HypoKM      float64 `json:"hypocentral_distance_km"`
	Intensity   float64 `json:"intensity"`
	RegionCode  string  `json:"region_code"`
	Perceptible bool    `json:"perceptible"`
}

// Stations 生成台站维度报表，按烈度降序。
func (b *Builder) Stations(e model.Event) ([]StationLine, error) {
	out := make([]StationLine, 0, len(b.stations))
	for _, s := range b.stations {
		d := seismic.EpicentralDistanceKM(e, s)
		i, err := seismic.EstimateIntensity(e, d)
		if err != nil {
			return nil, fmt.Errorf("report: 台站 %s 烈度估算失败: %w", s.Code, err)
		}
		out = append(out, StationLine{
			Code:        s.Code,
			Name:        s.Name,
			Online:      s.Online,
			DistanceKM:  d,
			HypoKM:      seismic.HypocentralDistanceKM(d, e.DepthKM),
			Intensity:   i,
			RegionCode:  s.Region,
			Perceptible: i >= 3,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Intensity != out[j].Intensity {
			return out[i].Intensity > out[j].Intensity
		}
		return out[i].Code < out[j].Code
	})
	return out, nil
}

// TeamLine 是队伍维度的报表行。
type TeamLine struct {
	TeamID     string   `json:"team_id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	KindName   string   `json:"kind_name"`
	Base       string   `json:"base"`
	Headcount  int      `json:"headcount"`
	Standby    bool     `json:"standby"`
	DistanceKM float64  `json:"distance_km"`
	Skills     []string `json:"skills"`
}

// Teams 生成队伍维度报表，按到震中距离升序。
func (b *Builder) Teams(e model.Event) []TeamLine {
	teams := b.roster.Teams()
	out := make([]TeamLine, 0, len(teams))
	for _, t := range teams {
		out = append(out, TeamLine{
			TeamID:     t.ID,
			Name:       t.Name,
			Kind:       string(t.Kind),
			KindName:   t.Kind.DisplayName(),
			Base:       t.Base,
			Headcount:  t.Headcount,
			Standby:    t.Standby,
			DistanceKM: model.GreatCircleKM(e.Latitude, e.Longitude, t.Latitude, t.Longitude),
			Skills:     t.SkillCodes(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DistanceKM != out[j].DistanceKM {
			return out[i].DistanceKM < out[j].DistanceKM
		}
		return out[i].TeamID < out[j].TeamID
	})
	return out
}
