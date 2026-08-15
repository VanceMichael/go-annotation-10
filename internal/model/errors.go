package model

import "errors"

// 领域哨兵错误。上层通过 errors.Is 判定错误类别，禁止依赖错误文本。
var (
	// ErrInvalidEvent 地震事件登记信息非法。
	ErrInvalidEvent = errors.New("model: 地震事件登记信息非法")
	// ErrInvalidReport 灾情记录非法。
	ErrInvalidReport = errors.New("model: 灾情记录非法")
	// ErrUnknownSetting 构造背景代码不存在。
	ErrUnknownSetting = errors.New("model: 未知构造背景")
	// ErrUnknownTeamKind 队伍类型代码不存在。
	ErrUnknownTeamKind = errors.New("model: 未知救援队伍类型")
	// ErrEventUnknown 地震事件不存在。
	ErrEventUnknown = errors.New("model: 地震事件不存在")
	// ErrRegionUnknown 统计分区不存在。
	ErrRegionUnknown = errors.New("model: 统计分区不存在")
	// ErrTeamUnknown 救援队伍不存在。
	ErrTeamUnknown = errors.New("model: 救援队伍不存在")
	// ErrStationUnknown 观测台站不存在。
	ErrStationUnknown = errors.New("model: 观测台站不存在")
	// ErrDuplicateTeam 救援队伍重复登记。
	ErrDuplicateTeam = errors.New("model: 救援队伍重复登记")
	// ErrTeamUnavailable 救援队伍当前不可用。
	ErrTeamUnavailable = errors.New("model: 救援队伍当前不可用")
	// ErrCapacityExceeded 派遣量超出可用运力。
	ErrCapacityExceeded = errors.New("model: 派遣量超出可用运力")
	// ErrNoCandidate 没有满足条件的候选队伍。
	ErrNoCandidate = errors.New("model: 没有满足条件的候选救援队伍")
)
