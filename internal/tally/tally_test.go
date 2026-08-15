package tally

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"quakeops/internal/model"
)

func report(region string, casualties, injured, displaced, collapsed int) model.DamageReport {
	return model.DamageReport{
		RegionCode: region,
		EventID:    "EQ-2026-0815",
		Casualties: casualties,
		Injured:    injured,
		Displaced:  displaced,
		Collapsed:  collapsed,
		ReportedAt: time.Date(2026, time.August, 15, 15, 0, 0, 0, time.UTC),
		Source:     "地方应急",
	}
}

func TestAddAccumulates(t *testing.T) {
	tl := New("EQ-2026-0815")
	tl.AddAll([]model.DamageReport{
		report("id-maluku", 21, 40, 300, 12),
		report("id-maluku", 26, 55, 420, 18),
		report("id-papua", 0, 3, 60, 2),
	})
	got, ok := tl.Region("id-maluku")
	if !ok {
		t.Fatalf("分区未汇总")
	}
	want := Counter{Reports: 2, Casualties: 47, Injured: 95, Displaced: 720, Collapsed: 30}
	if got != want {
		t.Fatalf("分区累计 = %+v, 期望 %+v", got, want)
	}
	total := tl.Total()
	if total.Casualties != 47 || total.Reports != 3 {
		t.Fatalf("合计 = %+v", total)
	}
}

// TestConcurrentAddAcrossRegions 断言多个上报通道并发写入不同分区时汇总表可用且计数正确。
// 该场景覆盖灾情高峰期多通道并发上报，需配合 -race 执行。
func TestConcurrentAddAcrossRegions(t *testing.T) {
	const workers = 24
	const perWorker = 60

	tl := New("EQ-2026-0815")
	var wg sync.WaitGroup
	wg.Add(workers)
	start := make(chan struct{})
	for w := 0; w < workers; w++ {
		go func(w int) {
			defer wg.Done()
			<-start
			for i := 0; i < perWorker; i++ {
				// 每个通道写入互不相同的分区，持续触发新分区计数器的创建。
				region := fmt.Sprintf("rg-%03d-%02d", i, w)
				tl.Add(report(region, 1, 2, 3, 4))
			}
		}(w)
	}
	close(start)
	wg.Wait()

	total := tl.Total()
	wantReports := workers * perWorker
	if total.Reports != wantReports {
		t.Fatalf("上报条数 = %d, 期望 %d", total.Reports, wantReports)
	}
	if total.Casualties != wantReports {
		t.Fatalf("死亡合计 = %d, 期望 %d", total.Casualties, wantReports)
	}
	if got := len(tl.Regions()); got != wantReports {
		t.Fatalf("分区数 = %d, 期望 %d", got, wantReports)
	}
}

// TestConcurrentAddSameRegion 断言并发写入同一分区时累计值不丢失。
func TestConcurrentAddSameRegion(t *testing.T) {
	const workers = 16
	const perWorker = 100

	tl := New("EQ-2026-0815")
	var wg sync.WaitGroup
	wg.Add(workers)
	start := make(chan struct{})
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < perWorker; i++ {
				tl.Add(report("id-maluku", 1, 0, 0, 0))
			}
		}()
	}
	close(start)
	wg.Wait()

	got, ok := tl.Region("id-maluku")
	if !ok {
		t.Fatalf("分区未汇总")
	}
	want := workers * perWorker
	if got.Casualties != want || got.Reports != want {
		t.Fatalf("并发累计 = %+v, 期望 Reports/Casualties 均为 %d", got, want)
	}
}

// TestConcurrentAddWithReaders 断言写入与读取并发进行时汇总表保持一致。
func TestConcurrentAddWithReaders(t *testing.T) {
	const writers = 12
	const readers = 6
	const perWriter = 80

	tl := New("EQ-2026-0815")
	var wg sync.WaitGroup
	done := make(chan struct{})

	wg.Add(writers)
	for w := 0; w < writers; w++ {
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				tl.Add(report(fmt.Sprintf("zone-%02d-%03d", w, i), 1, 1, 1, 1))
			}
		}(w)
	}

	var rwg sync.WaitGroup
	rwg.Add(readers)
	for r := 0; r < readers; r++ {
		go func() {
			defer rwg.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = tl.Total()
					_ = tl.Regions()
				}
			}
		}()
	}

	wg.Wait()
	close(done)
	rwg.Wait()

	if got := tl.Total().Reports; got != writers*perWriter {
		t.Fatalf("上报条数 = %d, 期望 %d", got, writers*perWriter)
	}
}

func TestSnapshotIsCopy(t *testing.T) {
	tl := New("EQ-2026-0815")
	tl.Add(report("id-maluku", 5, 6, 7, 8))
	snap := tl.Snapshot()
	c := snap["id-maluku"]
	c.Casualties = 999
	snap["id-maluku"] = c
	got, _ := tl.Region("id-maluku")
	if got.Casualties != 5 {
		t.Fatalf("快照被改动影响了汇总表: %+v", got)
	}
}

func TestTopByCasualties(t *testing.T) {
	tl := New("EQ-2026-0815")
	tl.AddAll([]model.DamageReport{
		report("a", 10, 0, 0, 0),
		report("b", 30, 0, 0, 0),
		report("c", 20, 0, 0, 0),
	})
	got := tl.TopByCasualties(2)
	if len(got) != 2 || got[0].RegionCode != "b" || got[1].RegionCode != "c" {
		t.Fatalf("TopByCasualties = %+v", got)
	}
	if all := tl.TopByCasualties(0); len(all) != 3 {
		t.Fatalf("n<=0 应返回全部, 实际 %d", len(all))
	}
}

func TestMerge(t *testing.T) {
	a := New("EQ-2026-0815")
	a.Add(report("id-maluku", 10, 5, 0, 1))
	b := New("EQ-2026-0815")
	b.Add(report("id-maluku", 7, 2, 3, 4))
	b.Add(report("id-papua", 1, 1, 1, 1))

	a.Merge(b)
	a.Merge(nil)

	got, _ := a.Region("id-maluku")
	want := Counter{Reports: 2, Casualties: 17, Injured: 7, Displaced: 3, Collapsed: 5}
	if got != want {
		t.Fatalf("合并后 = %+v, 期望 %+v", got, want)
	}
	if len(a.Regions()) != 2 {
		t.Fatalf("合并后分区数 = %d, 期望 2", len(a.Regions()))
	}
}

func TestCounterTotal(t *testing.T) {
	c := Counter{Casualties: 47, Injured: 95, Displaced: 720}
	if got := c.Total(); got != 862 {
		t.Fatalf("Total = %d, 期望 862", got)
	}
}

func TestEventID(t *testing.T) {
	if got := New("EQ-X").EventID(); got != "EQ-X" {
		t.Fatalf("EventID = %s", got)
	}
}
