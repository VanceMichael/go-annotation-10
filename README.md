# quakeops —— 地震应急响应与救援力量调度平台

`quakeops` 是一个纯 Go 实现的后端与命令行工具，面向近海与大陆强震的应急响应，
覆盖地震事件登记、台站观测、烈度衰减估算、灾情分区汇总、救援队伍名册、
派遣方案生成与灾情事务化归档。

项目不依赖任何第三方模块，只使用 Go 标准库。

## 业务背景

平台采用简化的烈度衰减模型：

```
I = a + b*M - c*ln(R + R0)
```

其中 `M` 为面波震级，`R` 为震源距，`R0` 为近场饱和项。系数按构造背景区分：

| 构造背景 | 代码 | a | b | c | R0 |
| --- | --- | --- | --- | --- | --- |
| 板块汇聚俯冲带 | `subduction` | 2.10 | 1.42 | 1.68 | 12 |
| 走滑断裂带 | `strike-slip` | 2.35 | 1.38 | 1.72 | 10 |
| 板内地震 | `intraplate` | 2.55 | 1.31 | 1.80 | 8 |

震源距由震中距与震源深度共同决定：

```
R = sqrt(D^2 + H^2)
```

`D` 为台站到震中的地表大圆距离，`H` 为震源深度。深源地震即使震中距很小，
震源距仍然很大，因此忽略深度会显著高估近场烈度。

响应级别按震级划分：M≥7.0 一级，M≥6.0 二级，M≥5.0 三级，其余四级。
近海、M≥6.5 且深度不超过 70 公里的事件会发布海啸关注。

## 目录结构

```
cmd/quakectl          命令行入口
internal/model        领域模型与哨兵错误
internal/seismic      烈度衰减与影响范围估算
internal/roster       救援队伍名册与专业能力标记
internal/tally        灾情分区并发汇总
internal/batch        灾情上报分批与报文校验
internal/archive      灾情事务化归档
internal/dispatch     救援力量需求推导与派遣方案
internal/report       态势、台站与队伍报表
internal/httpapi      HTTP 查询与灾情上报接口
internal/seed         内置样例数据
internal/cli          quakectl 命令实现
```

## 构建与测试

```bash
export GOTOOLCHAIN=local

go build ./...
go test ./...
go test -race ./...      # 灾情并发汇总需配合 -race 检查

make build               # 产出 bin/quakectl
make selfcheck           # 构建并运行内置自检
```

## 命令行用法

```bash
quakectl event list
quakectl event show --id EQ-2026-0815-BANDA

quakectl intensity at --distance 0
quakectl intensity at --distance 120
quakectl intensity zones --from 9 --to 5

quakectl station list
quakectl region list
quakectl team list --kind medical
quakectl team certify --id CN-USAR-03 --code shoring --level 4

quakectl tally ingest --channels 24 --per-channel 60
quakectl situation report
quakectl dispatch brief --depart 2026-08-15T16:00:00Z

quakectl report submit --batch-size 2
quakectl report submit --batch-size 2 --inject-invalid   # 演练整批回滚

quakectl serve --addr 127.0.0.1:8080
quakectl selfcheck
```

### 退出码

| 退出码 | 含义 |
| --- | --- |
| 0 | 成功 |
| 1 | 用法错误或未归类的内部错误 |
| 2 | 参数非法 |
| 3 | 业务冲突（队伍不可用、无候选力量等） |
| 5 | 资源不存在 |

## HTTP 接口

```
GET  /healthz
GET  /api/events
GET  /api/events/{id}
GET  /api/events/{id}/situation
GET  /api/events/{id}/stations
GET  /api/events/{id}/zones[?from=9&to=5]
GET  /api/events/{id}/brief[?depart_at=RFC3339]
GET  /api/events/{id}/archive
POST /api/events/{id}/reports
GET  /api/regions
GET  /api/teams[?kind=medical]
GET  /api/teams/{id}
POST /api/teams/{id}/skills
```

错误响应统一为：

```json
{ "error": { "code": "team_unknown", "message": "..." } }
```

状态码约定：`404` 资源不存在，`409` 业务冲突，`400` 参数非法，
`503` 调用被取消或超时，`500` 未归类的内部错误。

> 说明：HTTP 接口默认不带鉴权，仅面向内网或本地演练环境。若需暴露到公网，
> 必须在前置网关补充身份认证与访问控制。

## 关键行为约定

- **并发汇总**：灾情高峰期有多个上报通道（台站、地方应急、外事渠道）并发写入
  同一张汇总表，写入路径必须独占访问内部映射。
- **专业能力标记**：队伍初次登记时可能尚未取得任何能力标记，随后逐项补录，
  因此能力映射必须始终可写入。
- **上报分批**：切分结果会被并发上报、缓存与重放，每个批次必须持有独立存储，
  不得与其他批次共享底层数组。
- **事务化归档**：任何一条记录校验失败都必须导致整批回滚，
  函数返回非 nil 错误时归档记录数必须与调用前完全一致。

## 容器运行

```bash
docker build -t quakeops:local .
docker run --rm quakeops:local selfcheck
docker run --rm -p 8080:8080 quakeops:local serve --addr 0.0.0.0:8080
```

镜像基于 `golang:1.22` 构建、`distroless/static` 运行，同时支持
`linux/amd64` 与 `linux/arm64`：

```bash
docker build --platform linux/amd64 -t quakeops:amd64 .
docker build --platform linux/arm64 -t quakeops:arm64 .
```

## 数据来源

内置样例数据（`internal/seed`）包含 2 个地震事件、6 个统计分区、7 个观测台站、
9 支救援队伍与 7 条灾情记录，仅用于本地演练，不代表真实生产数据。
