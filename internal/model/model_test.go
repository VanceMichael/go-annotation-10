package model

import (
	"errors"
	"math"
	"testing"
	"time"
)

func validEvent() Event {
	return Event{
		ID: "EQ-1", Name: "测试事件", Magnitude: 7.7, DepthKM: 62,
		Latitude: -6.28, Longitude: 129.84, Setting: SettingSubduction,
		OriginAt: time.Date(2026, time.August, 15, 12, 9, 0, 0, time.UTC), Offshore: true,
	}
}

func TestSeverityForAndRank(t *testing.T) {
	cases := map[float64]Severity{7.7: SeverityLevel1, 7.0: SeverityLevel1, 6.1: SeverityLevel2, 5.0: SeverityLevel3, 4.4: SeverityLevel4}
	for m, want := range cases {
		if got := SeverityFor(m); got != want {
			t.Errorf("SeverityFor(%.1f) = %s, 期望 %s", m, got, want)
		}
	}
	if SeverityLevel1.Rank() <= SeverityLevel2.Rank() {
		t.Errorf("一级响应应比二级更紧急")
	}
	if Severity("x").Rank() != 0 {
		t.Errorf("未知级别 Rank 应为 0")
	}
	if SeverityLevel1.DisplayName() != "一级响应" {
		t.Errorf("级别名称异常")
	}
	if Severity("x").DisplayName() != "x" {
		t.Errorf("未知级别应回落为原值")
	}
}

func TestParseTectonicSetting(t *testing.T) {
	for _, s := range []TectonicSetting{SettingSubduction, SettingStrikeSlip, SettingIntraplate} {
		got, err := ParseTectonicSetting(string(s))
		if err != nil || got != s {
			t.Fatalf("ParseTectonicSetting(%q) = %q, %v", s, got, err)
		}
	}
	if _, err := ParseTectonicSetting("  SUBDUCTION "); err != nil {
		t.Fatalf("应忽略大小写与空白: %v", err)
	}
	if _, err := ParseTectonicSetting("volcanic"); !errors.Is(err, ErrUnknownSetting) {
		t.Fatalf("未知构造背景应返回 ErrUnknownSetting, 实际 %v", err)
	}
	if SettingSubduction.DisplayName() != "板块汇聚俯冲带" {
		t.Errorf("构造背景名称异常")
	}
	if TectonicSetting("x").DisplayName() != "x" {
		t.Errorf("未知构造背景应回落为原值")
	}
}

func TestParseTeamKind(t *testing.T) {
	for _, k := range AllTeamKinds() {
		got, err := ParseTeamKind(string(k))
		if err != nil || got != k {
			t.Fatalf("ParseTeamKind(%q) = %q, %v", k, got, err)
		}
		if k.DisplayName() == "" {
			t.Errorf("%s 缺少中文名", k)
		}
	}
	if _, err := ParseTeamKind("ufo"); !errors.Is(err, ErrUnknownTeamKind) {
		t.Fatalf("未知类型应返回 ErrUnknownTeamKind, 实际 %v", err)
	}
	if TeamKind("x").DisplayName() != "x" {
		t.Errorf("未知类型应回落为原值")
	}
}

func TestEventValidate(t *testing.T) {
	if err := validEvent().Validate(); err != nil {
		t.Fatalf("合法事件不应报错: %v", err)
	}
	mutations := []func(e *Event){
		func(e *Event) { e.ID = "" },
		func(e *Event) { e.Magnitude = 0 },
		func(e *Event) { e.Magnitude = 11 },
		func(e *Event) { e.DepthKM = -1 },
		func(e *Event) { e.DepthKM = 900 },
		func(e *Event) { e.Latitude = 91 },
		func(e *Event) { e.Longitude = 181 },
		func(e *Event) { e.OriginAt = time.Time{} },
		func(e *Event) { e.Setting = "volcanic" },
	}
	for i, mutate := range mutations {
		e := validEvent()
		mutate(&e)
		if err := e.Validate(); !errors.Is(err, ErrInvalidEvent) {
			t.Errorf("第 %d 项非法输入应返回 ErrInvalidEvent, 实际 %v", i, err)
		}
	}
}

func TestEventShallowAndSeverity(t *testing.T) {
	e := validEvent()
	if !e.Shallow() {
		t.Errorf("62km 应判定为浅源(<70km)")
	}
	e.DepthKM = 70
	if e.Shallow() {
		t.Errorf("70km 不应判定为浅源")
	}
	e.DepthKM = 300
	if e.Shallow() {
		t.Errorf("300km 不应判定为浅源")
	}
	if e.Severity() != SeverityLevel1 {
		t.Errorf("7.7 级应为一级响应")
	}
}

func TestDamageReportValidate(t *testing.T) {
	base := DamageReport{
		RegionCode: "id-maluku", EventID: "EQ-1", Casualties: 3, Injured: 4,
		Displaced: 5, Collapsed: 1,
		ReportedAt: time.Date(2026, time.August, 15, 15, 0, 0, 0, time.UTC),
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("合法记录不应报错: %v", err)
	}
	mutations := []func(d *DamageReport){
		func(d *DamageReport) { d.RegionCode = "" },
		func(d *DamageReport) { d.EventID = " " },
		func(d *DamageReport) { d.Casualties = -1 },
		func(d *DamageReport) { d.Injured = -1 },
		func(d *DamageReport) { d.Displaced = -1 },
		func(d *DamageReport) { d.Collapsed = -1 },
		func(d *DamageReport) { d.ReportedAt = time.Time{} },
	}
	for i, mutate := range mutations {
		d := base
		mutate(&d)
		if err := d.Validate(); !errors.Is(err, ErrInvalidReport) {
			t.Errorf("第 %d 项非法输入应返回 ErrInvalidReport, 实际 %v", i, err)
		}
	}
	if got := base.Total(); got != 12 {
		t.Errorf("Total = %d, 期望 12", got)
	}
}

func TestAssignmentLeadTime(t *testing.T) {
	depart := time.Date(2026, time.August, 15, 16, 0, 0, 0, time.UTC)
	a := Assignment{DepartAt: depart, ArriveBy: depart.Add(6 * time.Hour)}
	if got := a.LeadTime(); got != 6*time.Hour {
		t.Errorf("LeadTime = %v, 期望 6h", got)
	}
	if got := (Assignment{}).LeadTime(); got != 0 {
		t.Errorf("缺少时间的派遣 LeadTime = %v, 期望 0", got)
	}
}

func TestSortAssignments(t *testing.T) {
	items := []Assignment{
		{TeamID: "B", Priority: 70},
		{TeamID: "A", Priority: 90},
		{TeamID: "C", Priority: 90},
	}
	SortAssignments(items)
	if items[0].TeamID != "A" || items[1].TeamID != "C" || items[2].TeamID != "B" {
		t.Fatalf("排序结果 = %+v", items)
	}
}

func TestSortDamageReports(t *testing.T) {
	t0 := time.Date(2026, time.August, 15, 15, 0, 0, 0, time.UTC)
	items := []DamageReport{
		{RegionCode: "b", ReportedAt: t0.Add(time.Hour)},
		{RegionCode: "z", ReportedAt: t0},
		{RegionCode: "a", ReportedAt: t0},
	}
	SortDamageReports(items)
	if items[0].RegionCode != "a" || items[1].RegionCode != "z" || items[2].RegionCode != "b" {
		t.Fatalf("排序结果 = %+v", items)
	}
}

func TestGreatCircleKM(t *testing.T) {
	if got := GreatCircleKM(0, 0, 0, 0); got != 0 {
		t.Errorf("同点距离 = %.6f, 期望 0", got)
	}
	// 赤道上经度相差 1 度约 111.19 公里。
	got := GreatCircleKM(0, 0, 0, 1)
	if math.Abs(got-111.19) > 0.5 {
		t.Errorf("赤道 1 度距离 = %.3f, 期望约 111.19", got)
	}
	// 距离应对称。
	a := GreatCircleKM(39.9, 116.4, -6.28, 129.84)
	b := GreatCircleKM(-6.28, 129.84, 39.9, 116.4)
	if math.Abs(a-b) > 1e-9 {
		t.Errorf("距离不对称: %.6f vs %.6f", a, b)
	}
	if a < 4000 || a > 6500 {
		t.Errorf("北京到班达海距离 = %.1f km, 超出合理范围", a)
	}
}
