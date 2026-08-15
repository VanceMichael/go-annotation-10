// Package model 定义地震应急响应与救援力量调度平台的领域模型。
//
// 平台面向近海与大陆强震的应急响应，覆盖地震事件登记、台站观测、
// 灾情分区汇总、救援队伍名册、派遣决策与归档上报。
package model

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Severity 表示应急响应级别。
type Severity string

const (
	// SeverityLevel4 四级响应，最低。
	SeverityLevel4 Severity = "level-4"
	// SeverityLevel3 三级响应。
	SeverityLevel3 Severity = "level-3"
	// SeverityLevel2 二级响应。
	SeverityLevel2 Severity = "level-2"
	// SeverityLevel1 一级响应，最高。
	SeverityLevel1 Severity = "level-1"
)

// DisplayName 返回响应级别中文名。
func (s Severity) DisplayName() string {
	switch s {
	case SeverityLevel1:
		return "一级响应"
	case SeverityLevel2:
		return "二级响应"
	case SeverityLevel3:
		return "三级响应"
	case SeverityLevel4:
		return "四级响应"
	default:
		return string(s)
	}
}

// Rank 返回级别序号，数字越大越紧急。
func (s Severity) Rank() int {
	switch s {
	case SeverityLevel1:
		return 4
	case SeverityLevel2:
		return 3
	case SeverityLevel3:
		return 2
	case SeverityLevel4:
		return 1
	default:
		return 0
	}
}

// SeverityFor 依据震级判定响应级别。
func SeverityFor(magnitude float64) Severity {
	switch {
	case magnitude >= 7.0:
		return SeverityLevel1
	case magnitude >= 6.0:
		return SeverityLevel2
	case magnitude >= 5.0:
		return SeverityLevel3
	default:
		return SeverityLevel4
	}
}

// TectonicSetting 表示构造背景。
type TectonicSetting string

const (
	// SettingSubduction 板块汇聚俯冲带。
	SettingSubduction TectonicSetting = "subduction"
	// SettingStrikeSlip 走滑断裂带。
	SettingStrikeSlip TectonicSetting = "strike-slip"
	// SettingIntraplate 板内地震。
	SettingIntraplate TectonicSetting = "intraplate"
)

// DisplayName 返回构造背景中文名。
func (t TectonicSetting) DisplayName() string {
	switch t {
	case SettingSubduction:
		return "板块汇聚俯冲带"
	case SettingStrikeSlip:
		return "走滑断裂带"
	case SettingIntraplate:
		return "板内地震"
	default:
		return string(t)
	}
}

// ParseTectonicSetting 解析构造背景代码。
func ParseTectonicSetting(s string) (TectonicSetting, error) {
	v := TectonicSetting(strings.ToLower(strings.TrimSpace(s)))
	switch v {
	case SettingSubduction, SettingStrikeSlip, SettingIntraplate:
		return v, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrUnknownSetting, s)
	}
}

// Event 表示一次地震事件。
type Event struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Magnitude float64         `json:"magnitude"`
	DepthKM   float64         `json:"depth_km"`
	Latitude  float64         `json:"latitude"`
	Longitude float64         `json:"longitude"`
	OriginAt  time.Time       `json:"origin_at"`
	Setting   TectonicSetting `json:"setting"`
	Offshore  bool            `json:"offshore"`
}

// Validate 校验地震事件登记信息。
func (e Event) Validate() error {
	if strings.TrimSpace(e.ID) == "" {
		return fmt.Errorf("%w: 事件编号为空", ErrInvalidEvent)
	}
	if e.Magnitude <= 0 || e.Magnitude > 10 {
		return fmt.Errorf("%w: 事件 %s 震级 %.2f 越界", ErrInvalidEvent, e.ID, e.Magnitude)
	}
	if e.DepthKM < 0 || e.DepthKM > 800 {
		return fmt.Errorf("%w: 事件 %s 震源深度 %.1f 越界", ErrInvalidEvent, e.ID, e.DepthKM)
	}
	if e.Latitude < -90 || e.Latitude > 90 {
		return fmt.Errorf("%w: 事件 %s 纬度越界", ErrInvalidEvent, e.ID)
	}
	if e.Longitude < -180 || e.Longitude > 180 {
		return fmt.Errorf("%w: 事件 %s 经度越界", ErrInvalidEvent, e.ID)
	}
	if e.OriginAt.IsZero() {
		return fmt.Errorf("%w: 事件 %s 缺少发震时刻", ErrInvalidEvent, e.ID)
	}
	if _, err := ParseTectonicSetting(string(e.Setting)); err != nil {
		return fmt.Errorf("%w: 事件 %s 构造背景非法", ErrInvalidEvent, e.ID)
	}
	return nil
}

// Severity 返回该事件对应的响应级别。
func (e Event) Severity() Severity {
	return SeverityFor(e.Magnitude)
}

// Shallow 报告是否为浅源地震（震源深度不足 70 公里）。
func (e Event) Shallow() bool {
	return e.DepthKM < 70
}

// Station 表示一个观测台站。
type Station struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Region    string  `json:"region"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Online    bool    `json:"online"`
}

// Observation 表示一条台站观测记录。
type Observation struct {
	StationCode string    `json:"station_code"`
	EventID     string    `json:"event_id"`
	PGA         float64   `json:"pga"`
	Intensity   float64   `json:"intensity"`
	RecordedAt  time.Time `json:"recorded_at"`
}

// Region 表示一个灾情统计分区。
type Region struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Population int    `json:"population"`
	Country    string `json:"country"`
}

// DamageReport 表示一条上报的灾情记录。
type DamageReport struct {
	RegionCode  string    `json:"region_code"`
	EventID     string    `json:"event_id"`
	Casualties  int       `json:"casualties"`
	Injured     int       `json:"injured"`
	Displaced   int       `json:"displaced"`
	Collapsed   int       `json:"collapsed"`
	ReportedAt  time.Time `json:"reported_at"`
	Source      string    `json:"source"`
	Provisional bool      `json:"provisional"`
}

// Validate 校验灾情记录。
func (d DamageReport) Validate() error {
	if strings.TrimSpace(d.RegionCode) == "" {
		return fmt.Errorf("%w: 缺少分区代码", ErrInvalidReport)
	}
	if strings.TrimSpace(d.EventID) == "" {
		return fmt.Errorf("%w: 分区 %s 缺少事件编号", ErrInvalidReport, d.RegionCode)
	}
	if d.Casualties < 0 || d.Injured < 0 || d.Displaced < 0 || d.Collapsed < 0 {
		return fmt.Errorf("%w: 分区 %s 灾情计数不得为负", ErrInvalidReport, d.RegionCode)
	}
	if d.ReportedAt.IsZero() {
		return fmt.Errorf("%w: 分区 %s 缺少上报时刻", ErrInvalidReport, d.RegionCode)
	}
	return nil
}

// Total 返回受影响人数合计。
func (d DamageReport) Total() int {
	return d.Casualties + d.Injured + d.Displaced
}

// TeamKind 表示救援队伍类型。
type TeamKind string

const (
	// KindHeavyUSAR 重型地震救援队。
	KindHeavyUSAR TeamKind = "heavy-usar"
	// KindMediumUSAR 中型地震救援队。
	KindMediumUSAR TeamKind = "medium-usar"
	// KindMedical 医疗防疫队。
	KindMedical TeamKind = "medical"
	// KindEngineering 工程抢险队。
	KindEngineering TeamKind = "engineering"
	// KindCommunication 应急通信保障队。
	KindCommunication TeamKind = "communication"
)

// DisplayName 返回队伍类型中文名。
func (k TeamKind) DisplayName() string {
	switch k {
	case KindHeavyUSAR:
		return "重型地震救援队"
	case KindMediumUSAR:
		return "中型地震救援队"
	case KindMedical:
		return "医疗防疫队"
	case KindEngineering:
		return "工程抢险队"
	case KindCommunication:
		return "应急通信保障队"
	default:
		return string(k)
	}
}

// AllTeamKinds 返回全部队伍类型。
func AllTeamKinds() []TeamKind {
	return []TeamKind{KindHeavyUSAR, KindMediumUSAR, KindMedical, KindEngineering, KindCommunication}
}

// ParseTeamKind 解析队伍类型代码。
func ParseTeamKind(s string) (TeamKind, error) {
	v := TeamKind(strings.ToLower(strings.TrimSpace(s)))
	for _, k := range AllTeamKinds() {
		if v == k {
			return v, nil
		}
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownTeamKind, s)
}

// Assignment 表示一次派遣。
type Assignment struct {
	TeamID     string    `json:"team_id"`
	EventID    string    `json:"event_id"`
	RegionCode string    `json:"region_code"`
	DepartAt   time.Time `json:"depart_at"`
	ArriveBy   time.Time `json:"arrive_by"`
	Priority   int       `json:"priority"`
}

// LeadTime 返回从出动到抵达的计划时长。
func (a Assignment) LeadTime() time.Duration {
	if a.DepartAt.IsZero() || a.ArriveBy.IsZero() {
		return 0
	}
	return a.ArriveBy.Sub(a.DepartAt)
}

// SortAssignments 按优先级降序、队伍编号升序排序，保证输出稳定。
func SortAssignments(items []Assignment) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Priority != items[j].Priority {
			return items[i].Priority > items[j].Priority
		}
		return items[i].TeamID < items[j].TeamID
	})
}

// SortDamageReports 按上报时刻、分区排序。
func SortDamageReports(items []DamageReport) {
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].ReportedAt.Equal(items[j].ReportedAt) {
			return items[i].ReportedAt.Before(items[j].ReportedAt)
		}
		return items[i].RegionCode < items[j].RegionCode
	})
}

// GreatCircleKM 返回两点间大圆距离，单位公里。
func GreatCircleKM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKM = 6371.0
	toRad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat := toRad(lat2 - lat1)
	dLon := toRad(lon2 - lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return earthRadiusKM * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}
