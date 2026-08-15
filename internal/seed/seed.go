// Package seed 提供内置的地震事件、台站、分区、队伍与灾情样例数据。
package seed

import (
	"fmt"
	"time"

	"quakeops/internal/model"
	"quakeops/internal/roster"
)

// EventID 是内置主事件编号。
const EventID = "EQ-2026-0815-BANDA"

// MainEvent 返回内置主事件：近海浅中源强震。
func MainEvent() model.Event {
	return model.Event{
		ID:        EventID,
		Name:      "班达海 7.7 级地震",
		Magnitude: 7.7,
		DepthKM:   62,
		Latitude:  -6.28,
		Longitude: 129.84,
		OriginAt:  time.Date(2026, time.August, 15, 12, 9, 0, 0, time.UTC),
		Setting:   model.SettingSubduction,
		Offshore:  true,
	}
}

// SecondaryEvent 返回内置次生事件：浅源中强震。
func SecondaryEvent() model.Event {
	return model.Event{
		ID:        "EQ-2026-0815-TW",
		Name:      "台湾东部海域 5.2 级地震",
		Magnitude: 5.2,
		DepthKM:   18,
		Latitude:  23.72,
		Longitude: 121.68,
		OriginAt:  time.Date(2026, time.August, 15, 13, 39, 0, 0, time.UTC),
		Setting:   model.SettingStrikeSlip,
		Offshore:  true,
	}
}

// Events 返回全部内置事件。
func Events() []model.Event {
	return []model.Event{MainEvent(), SecondaryEvent()}
}

// Regions 返回内置统计分区。
func Regions() []model.Region {
	return []model.Region{
		{Code: "id-maluku", Name: "马鲁古", Population: 1_850_000, Country: "印度尼西亚"},
		{Code: "id-banda", Name: "班达群岛", Population: 18_000, Country: "印度尼西亚"},
		{Code: "id-seram", Name: "斯兰岛", Population: 435_000, Country: "印度尼西亚"},
		{Code: "id-kei", Name: "凯伊群岛", Population: 122_000, Country: "印度尼西亚"},
		{Code: "id-tanimbar", Name: "塔宁巴尔群岛", Population: 118_000, Country: "印度尼西亚"},
		{Code: "id-papua", Name: "西巴布亚", Population: 1_130_000, Country: "印度尼西亚"},
	}
}

// Stations 返回内置观测台站。
func Stations() []model.Station {
	return []model.Station{
		{Code: "BND", Name: "班达内拉台", Region: "id-banda", Latitude: -4.53, Longitude: 129.90, Online: true},
		{Code: "AMB", Name: "安汶台", Region: "id-maluku", Latitude: -3.70, Longitude: 128.18, Online: true},
		{Code: "SRM", Name: "斯兰台", Region: "id-seram", Latitude: -3.10, Longitude: 129.50, Online: true},
		{Code: "TUL", Name: "图阿尔台", Region: "id-kei", Latitude: -5.63, Longitude: 132.75, Online: true},
		{Code: "SAU", Name: "绍姆拉基台", Region: "id-tanimbar", Latitude: -7.98, Longitude: 131.30, Online: true},
		{Code: "SOQ", Name: "索龙台", Region: "id-papua", Latitude: -0.88, Longitude: 131.25, Online: false},
		{Code: "DIL", Name: "帝力台", Region: "id-maluku", Latitude: -8.55, Longitude: 125.58, Online: true},
	}
}

// Teams 返回内置救援队伍。
func Teams() []*roster.Team {
	specs := []struct {
		id        string
		name      string
		kind      model.TeamKind
		base      string
		headcount int
		lat, lon  float64
		skills    map[string]int
	}{
		{"CN-USAR-01", "中国国家地震灾害紧急救援队", model.KindHeavyUSAR, "北京", 120, 39.90, 116.40,
			map[string]int{"collapsed-structure-search": 5, "heavy-lifting": 5}},
		{"CN-USAR-02", "广东省地震灾害紧急救援队", model.KindMediumUSAR, "广州", 68, 23.13, 113.26,
			map[string]int{"collapsed-structure-search": 4}},
		{"CN-USAR-03", "云南省地震灾害紧急救援队", model.KindMediumUSAR, "昆明", 60, 25.04, 102.72, nil},
		{"CN-MED-01", "国家紧急医学救援队（上海）", model.KindMedical, "上海", 72, 31.23, 121.47,
			map[string]int{"field-hospital": 5, "epidemic-control": 4}},
		{"CN-MED-02", "国家紧急医学救援队（海南）", model.KindMedical, "海口", 48, 20.04, 110.32, nil},
		{"CN-ENG-01", "国家电网应急抢险队", model.KindEngineering, "南京", 90, 32.06, 118.80,
			map[string]int{"power-restore": 5}},
		{"CN-ENG-02", "水利应急抢险队", model.KindEngineering, "武汉", 56, 30.59, 114.30, nil},
		{"CN-COM-01", "应急通信保障队（广西）", model.KindCommunication, "南宁", 34, 22.82, 108.37,
			map[string]int{"satellite-link": 5, "uav-relay": 3}},
		{"CN-COM-02", "应急通信保障队（西藏）", model.KindCommunication, "林芝", 28, 29.65, 94.36, nil},
	}
	out := make([]*roster.Team, 0, len(specs))
	for _, s := range specs {
		t := roster.NewTeam(s.id, s.name, s.kind, s.base, s.headcount, s.skills)
		t.Latitude = s.lat
		t.Longitude = s.lon
		out = append(out, t)
	}
	return out
}

// DamageReports 返回内置灾情记录。
func DamageReports() []model.DamageReport {
	base := time.Date(2026, time.August, 15, 13, 0, 0, 0, time.UTC)
	rows := []struct {
		region                                    string
		casualties, injured, displaced, collapsed int
		offsetMin                                 int
		source                                    string
	}{
		{"id-banda", 12, 34, 260, 88, 20, "地方应急"},
		{"id-maluku", 21, 96, 1240, 412, 35, "地方应急"},
		{"id-seram", 8, 41, 380, 96, 52, "地方应急"},
		{"id-kei", 4, 18, 150, 34, 70, "外事渠道"},
		{"id-tanimbar", 2, 9, 60, 12, 95, "外事渠道"},
		{"id-maluku", 5, 22, 300, 74, 130, "地方应急"},
		{"id-banda", 3, 11, 90, 27, 155, "台站联动"},
	}
	out := make([]model.DamageReport, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.DamageReport{
			RegionCode: r.region,
			EventID:    EventID,
			Casualties: r.casualties,
			Injured:    r.injured,
			Displaced:  r.displaced,
			Collapsed:  r.collapsed,
			ReportedAt: base.Add(time.Duration(r.offsetMin) * time.Minute),
			Source:     r.source,
		})
	}
	return out
}

// TotalCasualties 返回内置灾情死亡人数合计，供自检使用。
func TotalCasualties() int {
	var sum int
	for _, r := range DamageReports() {
		sum += r.Casualties
	}
	return sum
}

// Load 构造带内置样例数据的名册。
func Load() (*roster.Roster, error) {
	r := roster.New()
	for _, region := range Regions() {
		if err := r.AddRegion(region); err != nil {
			return nil, fmt.Errorf("seed: 登记分区 %s 失败: %w", region.Code, err)
		}
	}
	for _, team := range Teams() {
		if err := r.Register(team); err != nil {
			return nil, fmt.Errorf("seed: 登记队伍 %s 失败: %w", team.ID, err)
		}
	}
	return r, nil
}
