package archive

import (
	"errors"
	"testing"
	"time"

	"quakeops/internal/model"
)

const eventID = "EQ-2026-0815"

func good(region string, casualties int) model.DamageReport {
	return model.DamageReport{
		RegionCode: region,
		EventID:    eventID,
		Casualties: casualties,
		Injured:    casualties * 2,
		Displaced:  casualties * 5,
		Collapsed:  casualties,
		ReportedAt: time.Date(2026, time.August, 15, 15, 0, 0, 0, time.UTC),
		Source:     "地方应急",
	}
}

func bad(region string) model.DamageReport {
	r := good(region, 3)
	r.Casualties = -1 // 非法计数
	return r
}

func TestCommitAcceptsValidBatch(t *testing.T) {
	a := New(eventID)
	batch := []model.DamageReport{good("id-maluku", 21), good("id-papua", 4)}
	if err := a.Commit(batch); err != nil {
		t.Fatalf("合法批次应归档成功: %v", err)
	}
	if got := a.Count(); got != 2 {
		t.Fatalf("归档条数 = %d, 期望 2", got)
	}
	if got := a.Commits(); got != 1 {
		t.Fatalf("提交次数 = %d, 期望 1", got)
	}
	if got := a.Rollbacks(); got != 0 {
		t.Fatalf("回滚次数 = %d, 期望 0", got)
	}
}

// TestCommitRollsBackWholeBatchOnInvalidRecord 断言批次内出现非法记录时整批回滚，
// 归档库记录数与调用前一致。
func TestCommitRollsBackWholeBatchOnInvalidRecord(t *testing.T) {
	a := New(eventID)
	if err := a.Commit([]model.DamageReport{good("id-maluku", 10)}); err != nil {
		t.Fatalf("首批归档失败: %v", err)
	}
	before := a.Count()

	batch := []model.DamageReport{good("id-papua", 5), bad("id-banda"), good("id-seram", 7)}
	err := a.Commit(batch)
	if err == nil {
		t.Fatalf("含非法记录的批次应返回错误")
	}
	if !errors.Is(err, model.ErrInvalidReport) {
		t.Fatalf("errors.Is(err, model.ErrInvalidReport) = false, 错误为 %v", err)
	}

	after := a.Count()
	if after != before {
		t.Fatalf("失败批次不应写入归档: 调用前 %d 条, 调用后 %d 条", before, after)
	}
	if got := a.Rollbacks(); got != 1 {
		t.Fatalf("回滚次数 = %d, 期望 1", got)
	}
	if got := a.Commits(); got != 1 {
		t.Fatalf("提交次数 = %d, 期望仍为 1", got)
	}
}

// TestCommitRollsBackOnFirstRecordInvalid 断言首条记录即非法时不产生任何写入。
func TestCommitRollsBackOnFirstRecordInvalid(t *testing.T) {
	a := New(eventID)
	err := a.Commit([]model.DamageReport{bad("id-maluku"), good("id-papua", 3)})
	if err == nil {
		t.Fatalf("应返回错误")
	}
	if got := a.Count(); got != 0 {
		t.Fatalf("归档条数 = %d, 期望 0", got)
	}
	if got := a.Casualties(); got != 0 {
		t.Fatalf("死亡合计 = %d, 期望 0", got)
	}
}

// TestCommitRollsBackOnEventMismatch 断言事件编号不匹配时整批回滚。
func TestCommitRollsBackOnEventMismatch(t *testing.T) {
	a := New(eventID)
	mismatch := good("id-maluku", 8)
	mismatch.EventID = "EQ-OTHER"
	err := a.Commit([]model.DamageReport{good("id-papua", 2), mismatch})
	if err == nil {
		t.Fatalf("事件编号不匹配应返回错误")
	}
	if got := a.Count(); got != 0 {
		t.Fatalf("归档条数 = %d, 期望 0", got)
	}
	if got := a.Rollbacks(); got != 1 {
		t.Fatalf("回滚次数 = %d, 期望 1", got)
	}
}

// TestCasualtiesUnaffectedByFailedCommit 断言失败批次不影响归档合计值。
func TestCasualtiesUnaffectedByFailedCommit(t *testing.T) {
	a := New(eventID)
	if err := a.Commit([]model.DamageReport{good("id-maluku", 21), good("id-papua", 26)}); err != nil {
		t.Fatalf("首批归档失败: %v", err)
	}
	want := a.Casualties()
	if want != 47 {
		t.Fatalf("首批死亡合计 = %d, 期望 47", want)
	}

	if err := a.Commit([]model.DamageReport{good("id-banda", 100), bad("id-kei")}); err == nil {
		t.Fatalf("含非法记录的批次应返回错误")
	}
	if got := a.Casualties(); got != want {
		t.Fatalf("失败批次污染了合计值: 期望 %d, 实际 %d", want, got)
	}
	if got := len(a.RegionCodes()); got != 2 {
		t.Fatalf("归档分区数 = %d, 期望 2", got)
	}
}

// TestStatsAfterMixedCommits 断言统计摘要正确区分提交与回滚。
func TestStatsAfterMixedCommits(t *testing.T) {
	a := New(eventID)
	if err := a.Commit([]model.DamageReport{good("id-maluku", 5)}); err != nil {
		t.Fatalf("归档失败: %v", err)
	}
	if err := a.Commit([]model.DamageReport{bad("id-papua")}); err == nil {
		t.Fatalf("应返回错误")
	}
	if err := a.Commit([]model.DamageReport{good("id-banda", 9)}); err != nil {
		t.Fatalf("归档失败: %v", err)
	}

	s := a.Stats()
	if s.Records != 2 {
		t.Errorf("Records = %d, 期望 2", s.Records)
	}
	if s.Commits != 2 {
		t.Errorf("Commits = %d, 期望 2", s.Commits)
	}
	if s.Rollbacks != 1 {
		t.Errorf("Rollbacks = %d, 期望 1", s.Rollbacks)
	}
	if s.Casualties != 14 {
		t.Errorf("Casualties = %d, 期望 14", s.Casualties)
	}
	if s.Regions != 2 {
		t.Errorf("Regions = %d, 期望 2", s.Regions)
	}
	if s.EventID != eventID {
		t.Errorf("EventID = %s", s.EventID)
	}
}

func TestCommitRejectsEmptyBatch(t *testing.T) {
	a := New(eventID)
	if err := a.Commit(nil); err == nil {
		t.Fatalf("空批次应返回错误")
	}
	if got := a.Count(); got != 0 {
		t.Fatalf("归档条数 = %d, 期望 0", got)
	}
}

func TestRecordsSorted(t *testing.T) {
	a := New(eventID)
	late := good("id-maluku", 1)
	late.ReportedAt = late.ReportedAt.Add(2 * time.Hour)
	early := good("id-papua", 2)
	if err := a.Commit([]model.DamageReport{late, early}); err != nil {
		t.Fatalf("归档失败: %v", err)
	}
	got := a.Records()
	if len(got) != 2 {
		t.Fatalf("记录数 = %d", len(got))
	}
	if got[0].RegionCode != "id-papua" {
		t.Fatalf("记录未按上报时刻排序: %+v", got)
	}
}
