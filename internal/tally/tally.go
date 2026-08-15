// Package tally 汇总各分区上报的灾情数据。
//
// 灾情高峰期会有多个上报通道（台站、地方应急、外事渠道）并发写入同一张
// 汇总表，因此 Tally 的写入路径必须持写锁独占访问内部映射。
package tally

import (
	"sort"
	"sync"

	"quakeops/internal/model"
)

// Counter 是单个分区的灾情累计值。
type Counter struct {
	Reports    int `json:"reports"`
	Casualties int `json:"casualties"`
	Injured    int `json:"injured"`
	Displaced  int `json:"displaced"`
	Collapsed  int `json:"collapsed"`
}

// Total 返回受影响人数合计。
func (c Counter) Total() int {
	return c.Casualties + c.Injured + c.Displaced
}

// Tally 是并发安全的灾情汇总表。
type Tally struct {
	mu       sync.RWMutex
	byRegion map[string]*Counter
	eventID  string
}

// New 构造某地震事件的灾情汇总表。
func New(eventID string) *Tally {
	return &Tally{byRegion: make(map[string]*Counter), eventID: eventID}
}

// EventID 返回所属事件编号。
func (t *Tally) EventID() string {
	return t.eventID
}

// Add 累加一条灾情记录。
// 该方法会按需新建分区计数器，属于写路径，必须独占访问内部映射。
func (t *Tally) Add(r model.DamageReport) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, ok := t.byRegion[r.RegionCode]
	if !ok {
		c = &Counter{}
		t.byRegion[r.RegionCode] = c
	}
	c.Reports++
	c.Casualties += r.Casualties
	c.Injured += r.Injured
	c.Displaced += r.Displaced
	c.Collapsed += r.Collapsed
}

// AddAll 顺序累加一批灾情记录。
func (t *Tally) AddAll(reports []model.DamageReport) {
	for _, r := range reports {
		t.Add(r)
	}
}

// Region 返回某分区的累计值。
func (t *Tally) Region(code string) (Counter, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	c, ok := t.byRegion[code]
	if !ok {
		return Counter{}, false
	}
	return *c, true
}

// Regions 返回已汇总的分区代码，按字典序排序。
func (t *Tally) Regions() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]string, 0, len(t.byRegion))
	for code := range t.byRegion {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Snapshot 返回全部分区累计值的副本。
func (t *Tally) Snapshot() map[string]Counter {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make(map[string]Counter, len(t.byRegion))
	for code, c := range t.byRegion {
		out[code] = *c
	}
	return out
}

// Total 返回全部分区的合计值。
func (t *Tally) Total() Counter {
	t.mu.RLock()
	defer t.mu.RUnlock()
	var sum Counter
	for _, c := range t.byRegion {
		sum.Reports += c.Reports
		sum.Casualties += c.Casualties
		sum.Injured += c.Injured
		sum.Displaced += c.Displaced
		sum.Collapsed += c.Collapsed
	}
	return sum
}

// Line 是排名输出的一行。
type Line struct {
	RegionCode string  `json:"region_code"`
	Counter    Counter `json:"counter"`
}

// TopByCasualties 返回按死亡人数降序的前 n 个分区。
func (t *Tally) TopByCasualties(n int) []Line {
	snap := t.Snapshot()
	out := make([]Line, 0, len(snap))
	for code, c := range snap {
		out = append(out, Line{RegionCode: code, Counter: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Counter.Casualties != out[j].Counter.Casualties {
			return out[i].Counter.Casualties > out[j].Counter.Casualties
		}
		return out[i].RegionCode < out[j].RegionCode
	})
	if n > 0 && n < len(out) {
		out = out[:n]
	}
	return out
}

// Merge 把另一张汇总表并入当前表。
func (t *Tally) Merge(other *Tally) {
	if other == nil {
		return
	}
	for code, c := range other.Snapshot() {
		t.mu.Lock()
		dst, ok := t.byRegion[code]
		if !ok {
			dst = &Counter{}
			t.byRegion[code] = dst
		}
		dst.Reports += c.Reports
		dst.Casualties += c.Casualties
		dst.Injured += c.Injured
		dst.Displaced += c.Displaced
		dst.Collapsed += c.Collapsed
		t.mu.Unlock()
	}
}
