package seismic

import (
	"errors"
	"math"
	"testing"
	"time"

	"quakeops/internal/model"
)

func deepEvent() model.Event {
	return model.Event{
		ID: "EQ-DEEP", Name: "深源事件", Magnitude: 7.7, DepthKM: 120,
		Latitude: -6.0, Longitude: 130.0, Setting: model.SettingSubduction,
		OriginAt: time.Date(2026, time.August, 15, 14, 9, 0, 0, time.UTC), Offshore: true,
	}
}

func shallowEvent() model.Event {
	return model.Event{
		ID: "EQ-SHALLOW", Name: "浅源事件", Magnitude: 5.2, DepthKM: 10,
		Latitude: 23.8, Longitude: 121.6, Setting: model.SettingStrikeSlip,
		OriginAt: time.Date(2026, time.August, 15, 13, 39, 0, 0, time.UTC), Offshore: true,
	}
}

// TestHypocentralDistanceUsesDepth 断言震源距由震中距与震源深度共同决定。
func TestHypocentralDistanceUsesDepth(t *testing.T) {
	cases := []struct {
		epi, depth, want float64
	}{
		{0, 120, 120},
		{0, 0, 0},
		{30, 40, 50},
		{90, 120, 150},
		{100, 0, 100},
	}
	for _, tc := range cases {
		got := HypocentralDistanceKM(tc.epi, tc.depth)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("HypocentralDistanceKM(%.1f, %.1f) = %.6f, 期望 %.6f", tc.epi, tc.depth, got, tc.want)
		}
	}
}

// TestHypocentralDistanceNeverBelowDepth 断言震源距不小于震源深度。
func TestHypocentralDistanceNeverBelowDepth(t *testing.T) {
	for _, depth := range []float64{5, 35, 70, 120, 300} {
		for _, epi := range []float64{0, 1, 10, 50, 200} {
			got := HypocentralDistanceKM(epi, depth)
			if got < depth-1e-9 {
				t.Fatalf("震中距 %.1f 深度 %.1f 时震源距 = %.4f, 不应小于深度", epi, depth, got)
			}
		}
	}
}

// TestDeepEventEpicenterIntensityBounded 断言深源地震震中处烈度受震源深度约束，不会被高估。
func TestDeepEventEpicenterIntensityBounded(t *testing.T) {
	e := deepEvent()
	got, err := EstimateIntensity(e, 0)
	if err != nil {
		t.Fatalf("EstimateIntensity 返回错误: %v", err)
	}
	// 震源深度 120km 时震中正上方震源距即为 120km，烈度应明显低于近场饱和上限。
	if got >= 8.0 {
		t.Fatalf("深源事件(M%.1f, 深 %.0fkm)震中烈度 = %.3f, 期望低于 8.0", e.Magnitude, e.DepthKM, got)
	}
	if got <= 1.0 {
		t.Fatalf("深源事件震中烈度 = %.3f, 不应被裁剪到下限", got)
	}
}

// TestDepthReducesIntensityAtSameEpicentralDistance 断言同震中距下震源越深烈度越低。
func TestDepthReducesIntensityAtSameEpicentralDistance(t *testing.T) {
	base := deepEvent()
	prev := math.Inf(1)
	for _, depth := range []float64{10, 35, 70, 120, 250} {
		e := base
		e.DepthKM = depth
		got, err := EstimateIntensity(e, 20)
		if err != nil {
			t.Fatalf("EstimateIntensity 返回错误: %v", err)
		}
		if got >= prev {
			t.Fatalf("深度 %.0fkm 时烈度 = %.4f, 应低于更浅时的 %.4f", depth, got, prev)
		}
		prev = got
	}
}

// TestShallowVersusDeepIntensityOrdering 断言浅源近场烈度高于同震中距的深源。
func TestShallowVersusDeepIntensityOrdering(t *testing.T) {
	deep := deepEvent()
	shallow := deep
	shallow.DepthKM = 10

	deepI, err := EstimateIntensity(deep, 15)
	if err != nil {
		t.Fatalf("EstimateIntensity 返回错误: %v", err)
	}
	shallowI, err := EstimateIntensity(shallow, 15)
	if err != nil {
		t.Fatalf("EstimateIntensity 返回错误: %v", err)
	}
	if shallowI <= deepI {
		t.Fatalf("浅源烈度 %.4f 应高于深源烈度 %.4f", shallowI, deepI)
	}
}

func TestEstimateIntensityUnknownSetting(t *testing.T) {
	e := deepEvent()
	e.Setting = model.TectonicSetting("volcanic")
	if _, err := EstimateIntensity(e, 10); !errors.Is(err, model.ErrUnknownSetting) {
		t.Fatalf("未知构造背景应返回 ErrUnknownSetting, 实际 %v", err)
	}
}

func TestIntensityDecaysWithDistance(t *testing.T) {
	e := deepEvent()
	prev := math.Inf(1)
	for _, d := range []float64{0, 25, 60, 150, 400} {
		got, err := EstimateIntensity(e, d)
		if err != nil {
			t.Fatalf("EstimateIntensity 返回错误: %v", err)
		}
		if got > prev {
			t.Fatalf("震中距 %.0fkm 烈度 = %.4f, 不应高于更近处的 %.4f", d, got, prev)
		}
		prev = got
	}
}

// TestRadiusRoundTrip 断言烈度圈半径与烈度估算互为反解。
func TestRadiusRoundTrip(t *testing.T) {
	e := deepEvent()
	for _, target := range []float64{4, 5, 6} {
		r, err := RadiusForIntensityKM(e, target)
		if err != nil {
			t.Fatalf("RadiusForIntensityKM 返回错误: %v", err)
		}
		if r <= 0 {
			continue
		}
		got, err := EstimateIntensity(e, r)
		if err != nil {
			t.Fatalf("EstimateIntensity 返回错误: %v", err)
		}
		if math.Abs(got-target) > 1e-6 {
			t.Errorf("烈度 %.1f 对应半径 %.4fkm, 反算烈度 = %.6f", target, r, got)
		}
	}
}

func TestZonesDescending(t *testing.T) {
	e := shallowEvent()
	zones, err := Zones(e, 7, 3)
	if err != nil {
		t.Fatalf("Zones 返回错误: %v", err)
	}
	if len(zones) == 0 {
		t.Fatalf("烈度圈列表为空")
	}
	for i := 1; i < len(zones); i++ {
		if zones[i].Intensity >= zones[i-1].Intensity {
			t.Fatalf("烈度圈未按降序: %+v", zones)
		}
		if zones[i].RadiusKM <= zones[i-1].RadiusKM {
			t.Fatalf("烈度越低半径应越大: %+v", zones)
		}
	}
}

func TestAffectedStationsSkipsOffline(t *testing.T) {
	e := shallowEvent()
	stations := []model.Station{
		{Code: "TW01", Name: "花莲", Latitude: 23.9, Longitude: 121.6, Online: true},
		{Code: "TW02", Name: "台东", Latitude: 22.7, Longitude: 121.1, Online: true},
		{Code: "TW03", Name: "离线台", Latitude: 23.85, Longitude: 121.62, Online: false},
	}
	got, err := AffectedStations(e, stations, 3)
	if err != nil {
		t.Fatalf("AffectedStations 返回错误: %v", err)
	}
	for _, code := range got {
		if code == "TW03" {
			t.Fatalf("离线台站不应出现在结果中: %v", got)
		}
	}
	if len(got) == 0 || got[0] != "TW01" {
		t.Fatalf("最近台站应排首位, 实际 %v", got)
	}
}

func TestTsunamiWatch(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*model.Event)
		expected bool
	}{
		{"近海浅源强震", func(e *model.Event) { e.Magnitude = 7.7; e.DepthKM = 30; e.Offshore = true }, true},
		{"内陆强震", func(e *model.Event) { e.Magnitude = 7.7; e.DepthKM = 30; e.Offshore = false }, false},
		{"近海深源", func(e *model.Event) { e.Magnitude = 7.7; e.DepthKM = 300; e.Offshore = true }, false},
		{"近海中强", func(e *model.Event) { e.Magnitude = 5.2; e.DepthKM = 20; e.Offshore = true }, false},
	}
	for _, tc := range cases {
		e := deepEvent()
		tc.mutate(&e)
		if got := TsunamiWatch(e); got != tc.expected {
			t.Errorf("%s: TsunamiWatch = %v, 期望 %v", tc.name, got, tc.expected)
		}
	}
}

func TestSeverityFor(t *testing.T) {
	cases := map[float64]model.Severity{
		7.7: model.SeverityLevel1,
		7.0: model.SeverityLevel1,
		6.4: model.SeverityLevel2,
		5.2: model.SeverityLevel3,
		4.1: model.SeverityLevel4,
	}
	for m, want := range cases {
		if got := model.SeverityFor(m); got != want {
			t.Errorf("SeverityFor(%.1f) = %s, 期望 %s", m, got, want)
		}
	}
}
