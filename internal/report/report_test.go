package report

import (
	"testing"

	"quakeops/internal/seed"
	"quakeops/internal/tally"
)

func newFixture(t *testing.T) (*Builder, *tally.Tally) {
	t.Helper()
	r, err := seed.Load()
	if err != nil {
		t.Fatalf("seed.Load 失败: %v", err)
	}
	tl := tally.New(seed.EventID)
	tl.AddAll(seed.DamageReports())
	return NewBuilder(r, seed.Stations()), tl
}

// TestSituationTotalsMatchTally 断言态势报表的合计值与灾情汇总一致。
func TestSituationTotalsMatchTally(t *testing.T) {
	b, tl := newFixture(t)
	rep, err := b.Situation(seed.MainEvent(), tl)
	if err != nil {
		t.Fatalf("Situation 返回错误: %v", err)
	}
	if rep.TotalCasualty != seed.TotalCasualties() {
		t.Fatalf("死亡合计 = %d, 期望 %d", rep.TotalCasualty, seed.TotalCasualties())
	}
	if rep.TotalReports != len(seed.DamageReports()) {
		t.Fatalf("上报条数 = %d, 期望 %d", rep.TotalReports, len(seed.DamageReports()))
	}
	var sum int
	for _, line := range rep.Regions {
		sum += line.Casualties
	}
	if sum != rep.TotalCasualty {
		t.Fatalf("分区死亡之和 = %d, 报表合计 = %d", sum, rep.TotalCasualty)
	}
}

func TestSituationSeverityAndTsunami(t *testing.T) {
	b, tl := newFixture(t)
	rep, err := b.Situation(seed.MainEvent(), tl)
	if err != nil {
		t.Fatalf("Situation 返回错误: %v", err)
	}
	if rep.Severity != "level-1" {
		t.Errorf("响应级别 = %s, 期望 level-1", rep.Severity)
	}
	if !rep.TsunamiWatch {
		t.Errorf("近海浅中源 7.7 级应发布海啸关注")
	}
	if len(rep.Zones) == 0 {
		t.Errorf("烈度圈列表为空")
	}
}

func TestSituationRegionNames(t *testing.T) {
	b, tl := newFixture(t)
	rep, err := b.Situation(seed.MainEvent(), tl)
	if err != nil {
		t.Fatalf("Situation 返回错误: %v", err)
	}
	byCode := map[string]RegionLine{}
	for _, l := range rep.Regions {
		byCode[l.RegionCode] = l
	}
	maluku, ok := byCode["id-maluku"]
	if !ok {
		t.Fatalf("缺少 id-maluku 分区行")
	}
	if maluku.RegionName != "马鲁古" {
		t.Errorf("分区名 = %s", maluku.RegionName)
	}
	if maluku.Population != 1_850_000 {
		t.Errorf("人口 = %d", maluku.Population)
	}
	if maluku.AffectedPM <= 0 {
		t.Errorf("受影响千分比 = %.4f, 应为正", maluku.AffectedPM)
	}
}

// TestStationsHypocentralNotBelowDepth 断言台站报表中的震源距不小于震源深度。
func TestStationsHypocentralNotBelowDepth(t *testing.T) {
	b, _ := newFixture(t)
	e := seed.MainEvent()
	lines, err := b.Stations(e)
	if err != nil {
		t.Fatalf("Stations 返回错误: %v", err)
	}
	if len(lines) != len(seed.Stations()) {
		t.Fatalf("台站行数 = %d, 期望 %d", len(lines), len(seed.Stations()))
	}
	for _, l := range lines {
		if l.HypoKM < e.DepthKM-1e-9 {
			t.Errorf("台站 %s 震源距 %.3f 小于震源深度 %.1f", l.Code, l.HypoKM, e.DepthKM)
		}
		if l.HypoKM < l.DistanceKM-1e-9 {
			t.Errorf("台站 %s 震源距 %.3f 小于震中距 %.3f", l.Code, l.HypoKM, l.DistanceKM)
		}
	}
}

// TestStationsIntensityBoundedByDepth 断言深度约束下最近台站烈度不会被高估。
func TestStationsIntensityBoundedByDepth(t *testing.T) {
	b, _ := newFixture(t)
	lines, err := b.Stations(seed.MainEvent())
	if err != nil {
		t.Fatalf("Stations 返回错误: %v", err)
	}
	if lines[0].Intensity >= 11 {
		t.Fatalf("最高烈度 = %.3f, 深度 62km 的 7.7 级事件不应达到 11 度", lines[0].Intensity)
	}
	for i := 1; i < len(lines); i++ {
		if lines[i].Intensity > lines[i-1].Intensity {
			t.Fatalf("台站报表未按烈度降序: %+v", lines)
		}
	}
}

func TestStationsSecondaryEvent(t *testing.T) {
	b, _ := newFixture(t)
	lines, err := b.Stations(seed.SecondaryEvent())
	if err != nil {
		t.Fatalf("Stations 返回错误: %v", err)
	}
	if len(lines) == 0 {
		t.Fatalf("台站报表为空")
	}
	for _, l := range lines {
		if l.Intensity < 1 || l.Intensity > 12 {
			t.Errorf("台站 %s 烈度 %.3f 越界", l.Code, l.Intensity)
		}
	}
}

func TestTeamsSortedByDistance(t *testing.T) {
	b, _ := newFixture(t)
	lines := b.Teams(seed.MainEvent())
	if len(lines) != len(seed.Teams()) {
		t.Fatalf("队伍行数 = %d, 期望 %d", len(lines), len(seed.Teams()))
	}
	for i := 1; i < len(lines); i++ {
		if lines[i].DistanceKM < lines[i-1].DistanceKM {
			t.Fatalf("队伍报表未按距离升序: %+v", lines)
		}
	}
	for _, l := range lines {
		if l.Headcount <= 0 {
			t.Errorf("队伍 %s 人数 = %d", l.TeamID, l.Headcount)
		}
	}
}
