package batch

import (
	"testing"
	"time"

	"quakeops/internal/model"
)

func makeReports(n int) []model.DamageReport {
	base := time.Date(2026, time.August, 15, 15, 0, 0, 0, time.UTC)
	out := make([]model.DamageReport, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, model.DamageReport{
			RegionCode: regionCode(i),
			EventID:    "EQ-2026-0815",
			Casualties: i + 1,
			Injured:    (i + 1) * 2,
			Displaced:  (i + 1) * 10,
			Collapsed:  i,
			ReportedAt: base.Add(time.Duration(i) * time.Minute),
			Source:     "地方应急",
		})
	}
	return out
}

func regionCode(i int) string {
	codes := []string{"id-maluku", "id-papua", "id-banda", "id-seram", "id-kei", "id-aru", "id-tanimbar"}
	return codes[i%len(codes)]
}

// TestChunkPreservesEveryRecord 断言切分后各批次内容与原始顺序一致，互不覆盖。
func TestChunkPreservesEveryRecord(t *testing.T) {
	for _, size := range []int{1, 2, 3, 5, 7, 20} {
		reports := makeReports(17)
		chunks, err := Chunk(reports, size)
		if err != nil {
			t.Fatalf("size=%d: Chunk 返回错误: %v", size, err)
		}
		var flat []model.DamageReport
		for _, c := range chunks {
			flat = append(flat, c...)
		}
		if len(flat) != len(reports) {
			t.Fatalf("size=%d: 展平后条数 = %d, 期望 %d", size, len(flat), len(reports))
		}
		for i := range reports {
			if flat[i] != reports[i] {
				t.Fatalf("size=%d: 第 %d 条记录被改动\n期望 %+v\n实际 %+v", size, i, reports[i], flat[i])
			}
		}
	}
}

// TestChunkBatchesAreDistinct 断言不同批次的内容互不相同，不会全部退化为同一批。
func TestChunkBatchesAreDistinct(t *testing.T) {
	reports := makeReports(9)
	chunks, err := Chunk(reports, 3)
	if err != nil {
		t.Fatalf("Chunk 返回错误: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("批次数 = %d, 期望 3", len(chunks))
	}
	wantFirst := []int{1, 2, 3}
	wantSecond := []int{4, 5, 6}
	wantThird := []int{7, 8, 9}
	check := func(idx int, want []int) {
		got := chunks[idx]
		if len(got) != len(want) {
			t.Fatalf("第 %d 批条数 = %d, 期望 %d", idx, len(got), len(want))
		}
		for i := range want {
			if got[i].Casualties != want[i] {
				t.Fatalf("第 %d 批第 %d 条 casualties = %d, 期望 %d（各批次内容不应相互覆盖）",
					idx, i, got[i].Casualties, want[i])
			}
		}
	}
	check(0, wantFirst)
	check(1, wantSecond)
	check(2, wantThird)
}

// TestChunkBatchesDoNotShareStorage 断言修改一个批次不会影响其他批次。
func TestChunkBatchesDoNotShareStorage(t *testing.T) {
	reports := makeReports(8)
	chunks, err := Chunk(reports, 2)
	if err != nil {
		t.Fatalf("Chunk 返回错误: %v", err)
	}
	if len(chunks) != 4 {
		t.Fatalf("批次数 = %d, 期望 4", len(chunks))
	}
	snapshot := chunks[3][0].Casualties
	chunks[0][0].Casualties = 12345
	if chunks[3][0].Casualties != snapshot {
		t.Fatalf("改动第 0 批影响了第 3 批: %d -> %d", snapshot, chunks[3][0].Casualties)
	}
	if chunks[1][0].Casualties == 12345 {
		t.Fatalf("第 0 批与第 1 批共享底层存储")
	}
}

// TestChunkUnevenTail 断言末批不足 size 时内容正确。
func TestChunkUnevenTail(t *testing.T) {
	reports := makeReports(7)
	chunks, err := Chunk(reports, 3)
	if err != nil {
		t.Fatalf("Chunk 返回错误: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("批次数 = %d, 期望 3", len(chunks))
	}
	if len(chunks[2]) != 1 {
		t.Fatalf("末批条数 = %d, 期望 1", len(chunks[2]))
	}
	if chunks[2][0].Casualties != 7 {
		t.Fatalf("末批内容 casualties = %d, 期望 7", chunks[2][0].Casualties)
	}
	if chunks[0][0].Casualties != 1 {
		t.Fatalf("首批内容 casualties = %d, 期望 1（不应被末批覆盖）", chunks[0][0].Casualties)
	}
}

func TestChunkRejectsBadSize(t *testing.T) {
	if _, err := Chunk(makeReports(3), 0); err == nil {
		t.Errorf("size=0 应返回错误")
	}
	if _, err := Chunk(makeReports(3), -2); err == nil {
		t.Errorf("size<0 应返回错误")
	}
}

func TestChunkEmptyInput(t *testing.T) {
	chunks, err := Chunk(nil, 5)
	if err != nil {
		t.Fatalf("空输入不应返回错误: %v", err)
	}
	if len(chunks) != 0 {
		t.Fatalf("空输入应返回 0 批, 实际 %d", len(chunks))
	}
}

// TestEnvelopesCarryDistinctRecords 断言打包后的报文互不覆盖且合计守恒。
func TestEnvelopesCarryDistinctRecords(t *testing.T) {
	reports := makeReports(11)
	envelopes, err := Envelopes("EQ-2026-0815", reports, 4)
	if err != nil {
		t.Fatalf("Envelopes 返回错误: %v", err)
	}
	if len(envelopes) != 3 {
		t.Fatalf("报文数 = %d, 期望 3", len(envelopes))
	}
	if err := Validate(envelopes, 4); err != nil {
		t.Fatalf("Validate 返回错误: %v", err)
	}

	var want int
	for _, r := range reports {
		want += r.Casualties
	}
	if got := TotalCasualties(envelopes); got != want {
		t.Fatalf("报文死亡合计 = %d, 期望 %d（各报文内容不应相互覆盖）", got, want)
	}

	if envelopes[0].Records[0].Casualties == envelopes[2].Records[0].Casualties {
		t.Fatalf("首个报文与末个报文首条记录相同, 疑似共享存储: %+v", envelopes)
	}
}

func TestEnvelopeHelpers(t *testing.T) {
	envelopes, err := Envelopes("EQ-2026-0815", makeReports(6), 3)
	if err != nil {
		t.Fatalf("Envelopes 返回错误: %v", err)
	}
	e := envelopes[0]
	if e.Seq != 1 || e.Size() != 3 {
		t.Fatalf("报文 = %+v", e)
	}
	if got := e.Casualties(); got != 6 {
		t.Fatalf("首报文死亡合计 = %d, 期望 6", got)
	}
	if got := e.RegionCodes(); len(got) != 3 {
		t.Fatalf("分区代码 = %v", got)
	}
}

func TestValidateDetectsProblems(t *testing.T) {
	envelopes, err := Envelopes("EQ-2026-0815", makeReports(4), 2)
	if err != nil {
		t.Fatalf("Envelopes 返回错误: %v", err)
	}
	bad := append([]Envelope(nil), envelopes...)
	bad[1].Seq = 99
	if err := Validate(bad, 2); err == nil {
		t.Errorf("编号不连续应返回错误")
	}
	if err := Validate(envelopes, 1); err == nil {
		t.Errorf("超过上限应返回错误")
	}

	broken, err := Envelopes("EQ-2026-0815", makeReports(2), 2)
	if err != nil {
		t.Fatalf("Envelopes 返回错误: %v", err)
	}
	broken[0].Records[0].Casualties = -1
	if err := Validate(broken, 2); err == nil {
		t.Errorf("非法记录应返回错误")
	}
}

func TestGroupByRegion(t *testing.T) {
	groups := GroupByRegion(makeReports(14))
	if len(groups) != 7 {
		t.Fatalf("分组数 = %d, 期望 7", len(groups))
	}
	for code, group := range groups {
		if len(group) != 2 {
			t.Fatalf("分区 %s 记录数 = %d, 期望 2", code, len(group))
		}
		if group[0].ReportedAt.After(group[1].ReportedAt) {
			t.Fatalf("分区 %s 未按上报时刻排序", code)
		}
	}
}
