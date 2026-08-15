// Package archive 负责灾情记录的事务化归档。
//
// 归档采用「暂存 — 收尾」两段式：Commit 先把记录暂存到事务缓冲区，
// 在函数收尾时依据最终返回的错误决定整体提交还是整体回滚。
// 任何一条记录校验失败都必须导致整批回滚，不得留下部分写入。
package archive

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"quakeops/internal/model"
)

// tx 是一次归档事务的暂存区。
type tx struct {
	staged []model.DamageReport
	target *Archiver
	done   bool
}

func (t *tx) stage(r model.DamageReport) {
	t.staged = append(t.staged, r)
}

// commit 把暂存记录整体写入归档。
func (t *tx) commit() int {
	if t.done {
		return 0
	}
	t.done = true
	t.target.mu.Lock()
	defer t.target.mu.Unlock()
	t.target.records = append(t.target.records, t.staged...)
	t.target.commits++
	return len(t.staged)
}

// rollback 丢弃暂存记录。
func (t *tx) rollback() int {
	if t.done {
		return 0
	}
	t.done = true
	n := len(t.staged)
	t.staged = nil
	t.target.mu.Lock()
	defer t.target.mu.Unlock()
	t.target.rollbacks++
	return n
}

// Archiver 是灾情记录归档库。
type Archiver struct {
	mu        sync.Mutex
	records   []model.DamageReport
	commits   int
	rollbacks int
	eventID   string
}

// New 构造某地震事件的归档库。
func New(eventID string) *Archiver {
	return &Archiver{eventID: eventID}
}

// begin 开启一次归档事务。
func (a *Archiver) begin() *tx {
	return &tx{target: a}
}

// Commit 事务化归档一批灾情记录。
//
// 任何一条记录校验失败都会导致整批回滚：函数返回非 nil 错误时，
// 归档库中的记录数必须与调用前完全一致。
func (a *Archiver) Commit(batch []model.DamageReport) (err error) {
	if len(batch) == 0 {
		return fmt.Errorf("archive: 归档批次为空")
	}
	t := a.begin()
	defer func(err error) {
		if err != nil {
			t.rollback()
			return
		}
		t.commit()
	}(err)

	for i, r := range batch {
		if verr := r.Validate(); verr != nil {
			return fmt.Errorf("archive: 第 %d 条灾情记录未通过校验: %w", i+1, verr)
		}
		if r.EventID != a.eventID {
			return fmt.Errorf("archive: 第 %d 条记录属于事件 %s, 与归档库事件 %s 不一致",
				i+1, r.EventID, a.eventID)
		}
		t.stage(r)
	}
	return nil
}

// Count 返回归档记录条数。
func (a *Archiver) Count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.records)
}

// Commits 返回成功提交的事务次数。
func (a *Archiver) Commits() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.commits
}

// Rollbacks 返回回滚的事务次数。
func (a *Archiver) Rollbacks() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rollbacks
}

// Records 返回归档记录副本，按上报时刻排序。
func (a *Archiver) Records() []model.DamageReport {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]model.DamageReport, len(a.records))
	copy(out, a.records)
	model.SortDamageReports(out)
	return out
}

// Casualties 返回归档记录的死亡人数合计。
func (a *Archiver) Casualties() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	var sum int
	for _, r := range a.records {
		sum += r.Casualties
	}
	return sum
}

// RegionCodes 返回归档覆盖的分区代码，按字典序排序。
func (a *Archiver) RegionCodes() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := make(map[string]struct{}, len(a.records))
	for _, r := range a.records {
		seen[r.RegionCode] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for code := range seen {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Stats 是归档库的统计摘要。
type Stats struct {
	EventID    string    `json:"event_id"`
	Records    int       `json:"records"`
	Commits    int       `json:"commits"`
	Rollbacks  int       `json:"rollbacks"`
	Casualties int       `json:"casualties"`
	Regions    int       `json:"regions"`
	SealedAt   time.Time `json:"sealed_at,omitempty"`
}

// Stats 返回归档统计摘要。
func (a *Archiver) Stats() Stats {
	return Stats{
		EventID:    a.eventID,
		Records:    a.Count(),
		Commits:    a.Commits(),
		Rollbacks:  a.Rollbacks(),
		Casualties: a.Casualties(),
		Regions:    len(a.RegionCodes()),
	}
}
