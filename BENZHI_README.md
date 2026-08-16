# BENZHI_README

## 项目说明

- 项目：VanceMichael/go-annotation-10
- 项目用途：quakeops 是一个纯 Go 实现的后端与命令行工具，面向近海与大陆强震的应急响应， 覆盖地震事件登记、台站观测、烈度衰减估算、灾情分区汇总、救援队伍名册、 派遣方案生成与灾情事务化归档。
- Go 工具链：`golang:1.22`
- 前端工具链：无

## 标准构建、运行和测试命令

进入容器后执行：

```bash
# 编译
cd '/app' && GOTOOLCHAIN=local go build ./...

# 启动
cd '/app' && GOTOOLCHAIN=local go run ./cmd/quakectl

# 测试
cd '/app' && GOTOOLCHAIN=local go test ./...
```

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh benzhi-task-10-amd64 linux/amd64
./build_benzhi_docker.sh benzhi-task-10-arm64 linux/arm64
docker run -it benzhi-task-10-amd64:latest
docker run -it --platform linux/arm64 benzhi-task-10-arm64:latest
```

## 题目验证命令

1. 预期退出码 1：`go test ./internal/archive/ -run "TestCommitRollsBackWholeBatchOnInvalidRecord|TestCommitRollsBackOnFirstRecordInvalid|TestCommitRollsBackOnEventMismatch|TestCasualtiesUnaffectedByFailedCommit|TestStatsAfterMixedCommits" -count=1`

## Bug 复现

Bug 现象、触发步骤和完整错误信息见 `BUG_REPRO.md`。
