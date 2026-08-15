// Package batch 负责把灾情记录切分为上报批次。
//
// 上报通道对单次报文的记录条数有上限，因此需要把整批灾情按固定大小切分。
// 切分结果会被并发上报、缓存与重放，每个批次必须持有独立的存储，
// 不得与其他批次共享底层数组。
package batch

import (
	"fmt"
	"sort"

	"quakeops/internal/model"
)

// Chunk 把灾情记录按 size 条一批切分。
// 返回的每个批次互相独立：修改其中一个批次不会影响其他批次，
// 后续批次的写入也不会覆盖先前批次的内容。
func Chunk(reports []model.DamageReport, size int) ([][]model.DamageReport, error) {
	if size <= 0 {
		return nil, fmt.Errorf("batch: 批次大小必须为正, 收到 %d", size)
	}
	if len(reports) == 0 {
		return nil, nil
	}
	out := make([][]model.DamageReport, 0, (len(reports)+size-1)/size)
	for start := 0; start < len(reports); start += size {
		end := start + size
		if end > len(reports) {
			end = len(reports)
		}
		chunk := make([]model.DamageReport, end-start)
		copy(chunk, reports[start:end])
		out = append(out, chunk)
	}
	return out, nil
}

// GroupByRegion 按分区分组，每组内部按上报时刻排序。
func GroupByRegion(reports []model.DamageReport) map[string][]model.DamageReport {
	out := make(map[string][]model.DamageReport)
	for _, r := range reports {
		out[r.RegionCode] = append(out[r.RegionCode], r)
	}
	for code := range out {
		group := out[code]
		model.SortDamageReports(group)
		out[code] = group
	}
	return out
}

// Envelope 是一个上报报文。
type Envelope struct {
	Seq     int                  `json:"seq"`
	EventID string               `json:"event_id"`
	Records []model.DamageReport `json:"records"`
}

// Size 返回报文内记录条数。
func (e Envelope) Size() int {
	return len(e.Records)
}

// Casualties 返回报文内死亡人数合计。
func (e Envelope) Casualties() int {
	var sum int
	for _, r := range e.Records {
		sum += r.Casualties
	}
	return sum
}

// RegionCodes 返回报文覆盖的分区代码，按字典序去重排序。
func (e Envelope) RegionCodes() []string {
	seen := make(map[string]struct{}, len(e.Records))
	for _, r := range e.Records {
		seen[r.RegionCode] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for code := range seen {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Envelopes 把灾情记录打包为顺序编号的上报报文。
func Envelopes(eventID string, reports []model.DamageReport, size int) ([]Envelope, error) {
	chunks, err := Chunk(reports, size)
	if err != nil {
		return nil, err
	}
	out := make([]Envelope, 0, len(chunks))
	for i, chunk := range chunks {
		out = append(out, Envelope{Seq: i + 1, EventID: eventID, Records: chunk})
	}
	return out, nil
}

// Validate 校验一批报文：编号连续、记录合法、条数不超上限。
func Validate(envelopes []Envelope, size int) error {
	for i, e := range envelopes {
		if e.Seq != i+1 {
			return fmt.Errorf("batch: 第 %d 个报文编号为 %d, 期望 %d", i, e.Seq, i+1)
		}
		if e.Size() == 0 {
			return fmt.Errorf("batch: 报文 %d 为空", e.Seq)
		}
		if e.Size() > size {
			return fmt.Errorf("batch: 报文 %d 含 %d 条记录, 超过上限 %d", e.Seq, e.Size(), size)
		}
		for j, r := range e.Records {
			if err := r.Validate(); err != nil {
				return fmt.Errorf("batch: 报文 %d 第 %d 条记录非法: %w", e.Seq, j+1, err)
			}
		}
	}
	return nil
}

// TotalCasualties 返回全部报文的死亡人数合计。
func TotalCasualties(envelopes []Envelope) int {
	var sum int
	for _, e := range envelopes {
		sum += e.Casualties()
	}
	return sum
}
