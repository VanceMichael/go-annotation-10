// Package seismic 实现地震动强度与影响范围的经验估算。
//
// 平台采用简化的烈度衰减模型：
//
//	I = a + b*M - c*ln(R + R0)
//
// 其中 M 为面波震级，R 为震源距（hypocentral distance），
// R0 为近场饱和项。震源距由震中距与震源深度共同决定：
//
//	R = sqrt(D^2 + H^2)
//
// D 为台站到震中的地表大圆距离，H 为震源深度。深源地震即使震中距很小，
// 震源距仍然很大，因此忽略深度会显著高估近场烈度。
package seismic

import (
	"fmt"
	"math"
	"sort"

	"quakeops/internal/model"
)

// 衰减模型系数，按构造背景区分。
type coeffs struct {
	a, b, c, r0 float64
}

var settingCoeffs = map[model.TectonicSetting]coeffs{
	model.SettingSubduction: {a: 2.10, b: 1.42, c: 1.68, r0: 12},
	model.SettingStrikeSlip: {a: 2.35, b: 1.38, c: 1.72, r0: 10},
	model.SettingIntraplate: {a: 2.55, b: 1.31, c: 1.80, r0: 8},
}

// HypocentralDistanceKM 返回震源距：由震中距与震源深度构成的斜距。
func HypocentralDistanceKM(epicentralKM, depthKM float64) float64 {
	if epicentralKM < 0 {
		epicentralKM = 0
	}
	if depthKM < 0 {
		depthKM = 0
	}
	return math.Sqrt(epicentralKM*epicentralKM + depthKM*depthKM)
}

// EpicentralDistanceKM 返回台站到震中的地表大圆距离。
func EpicentralDistanceKM(e model.Event, s model.Station) float64 {
	return model.GreatCircleKM(e.Latitude, e.Longitude, s.Latitude, s.Longitude)
}

// EstimateIntensity 估算某震中距处的地震烈度，结果裁剪到 [1, 12]。
func EstimateIntensity(e model.Event, epicentralKM float64) (float64, error) {
	c, ok := settingCoeffs[e.Setting]
	if !ok {
		return 0, fmt.Errorf("%w: %s", model.ErrUnknownSetting, e.Setting)
	}
	r := HypocentralDistanceKM(epicentralKM, e.DepthKM)
	i := c.a + c.b*e.Magnitude - c.c*math.Log(r+c.r0)
	return clamp(i, 1, 12), nil
}

// IntensityAtStation 估算某台站处的地震烈度。
func IntensityAtStation(e model.Event, s model.Station) (float64, error) {
	return EstimateIntensity(e, EpicentralDistanceKM(e, s))
}

// RadiusForIntensityKM 反解给定烈度对应的震中距上限，单位公里。
// 若该烈度在震中处也无法达到，返回 0。
func RadiusForIntensityKM(e model.Event, intensity float64) (float64, error) {
	c, ok := settingCoeffs[e.Setting]
	if !ok {
		return 0, fmt.Errorf("%w: %s", model.ErrUnknownSetting, e.Setting)
	}
	// I = a + b*M - c*ln(R + r0)  =>  R = exp((a + b*M - I)/c) - r0
	r := math.Exp((c.a+c.b*e.Magnitude-intensity)/c.c) - c.r0
	if r <= e.DepthKM {
		return 0, nil
	}
	// 由震源距反解震中距。
	return math.Sqrt(r*r - e.DepthKM*e.DepthKM), nil
}

// Zone 表示一个烈度圈。
type Zone struct {
	Intensity float64 `json:"intensity"`
	RadiusKM  float64 `json:"radius_km"`
}

// Zones 返回从 intensity 起逐级递减的烈度圈列表，按烈度降序。
func Zones(e model.Event, from, to float64) ([]Zone, error) {
	if from < to {
		from, to = to, from
	}
	out := make([]Zone, 0, 8)
	for i := from; i >= to; i-- {
		r, err := RadiusForIntensityKM(e, i)
		if err != nil {
			return nil, err
		}
		if r <= 0 {
			continue
		}
		out = append(out, Zone{Intensity: i, RadiusKM: r})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Intensity > out[b].Intensity })
	return out, nil
}

// AffectedStations 返回烈度不低于阈值的在线台站代码，按烈度降序。
func AffectedStations(e model.Event, stations []model.Station, minIntensity float64) ([]string, error) {
	type row struct {
		code string
		i    float64
	}
	rows := make([]row, 0, len(stations))
	for _, s := range stations {
		if !s.Online {
			continue
		}
		i, err := IntensityAtStation(e, s)
		if err != nil {
			return nil, err
		}
		if i >= minIntensity {
			rows = append(rows, row{code: s.Code, i: i})
		}
	}
	sort.Slice(rows, func(a, b int) bool {
		if rows[a].i != rows[b].i {
			return rows[a].i > rows[b].i
		}
		return rows[a].code < rows[b].code
	})
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.code)
	}
	return out, nil
}

// TsunamiWatch 报告是否需要发布海啸关注：近海浅源强震。
func TsunamiWatch(e model.Event) bool {
	return e.Offshore && e.Magnitude >= 6.5 && e.DepthKM <= 70
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
