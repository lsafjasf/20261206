# 数据说明文档与数据卡版本服务（datacard）

使用 Go 1.24 标准库实现的本地数据卡服务。数据卡同时记录**字段含义、质量问题、
敏感等级、缺失统计、责任人和变更来源**；表结构按版本对照，控制接口支持逐段修订，
JSON 归档持久化。表结构回滚或字段删除、单位变化后，相关数据卡会重新计算，
而人工说明始终保留。

## 需求对应

- **字段含义 + 质量问题 + 变更来源**：`DataCard.Fields[].Meaning`、`QualityIssues`、
  `Sources` / `SchemaDiff` 同卡输出。
- **Go 1.24 标准库服务**：`go.mod` 声明 `go 1.24`，仅使用 `net/http`、
  `encoding/json`、`crypto/sha256`、`sync` 等标准库。
- **对照表结构与历史版本**：`data/schemas.json` 内置 `orders/v1`、`orders/v2`，
  接口返回新增、删除、类型、单位、敏感等级和责任人差异。
- **按版本逐段修订**：`PATCH .../fields/{field}/segments/{segment}` 支持
  `meaning`、`sensitivity`、`owner`、`manual_note`，每次修订追加历史并重建卡片。
- **JSON 留档**：运行期状态原子写入 `<state>`，默认 `var/datacard-archive.json`；
  包含 schema、cards、overrides、revisions、events。
- **回滚重算与人工保护**：回滚到历史版本会递增 `generation` 并重算；
  重建时只替换自动统计和质量问题，已有人工段按 key 合并保留。
- **本地 mock 异常分布**：`data/mock_quality.json` 提供缺失数、异常码和目录，
  服务聚合卡级/字段级分布，不依赖网络。
- **删除字段或单位变化再生卡**：v2 删除 `legacy_channel`，
  `order_amount` 从 `fen` 改为 `yuan`，`delivery_duration` 从 `ms` 改为 `s`；
  测试还覆盖通过接口发布 v3 的同类场景。

## 目录

```text
cmd/server/main.go              HTTP 服务入口
cmd/demo/main.go                一键演示修订、变更、回滚并导出报告
internal/datacard/types.go     领域模型与 JSON 结构
internal/datacard/seed.go       本地种子加载与键值规则
internal/datacard/diff.go       版本对照、哈希和单位变化识别
internal/datacard/card.go       数据卡计算、异常分布、质量问题、人工段合并
internal/datacard/service.go    并发安全服务、读取与重建
internal/datacard/control.go    逐段修订、发布、激活、回滚
internal/datacard/store.go      JSON 原子持久化
internal/httpapi/               net/http 路由与处理器
data/schemas.json               历史表结构 v1/v2
data/mock_quality.json          本地缺失与异常分布 mock
artifacts/data-card-archive.json 已运行场景的完整 JSON 归档
artifacts/data-card-demo.json    已运行的演示报告与检查结果
```

## 快速验证

```bash
go test ./... -count=1
go test -race ./...
go vet ./...
go run ./cmd/demo
```

默认演示归档写入 `var/datacard-demo-archive.json`。若要把可直接检查的归档
也放到 `artifacts/`，运行：

```bash
go run ./cmd/demo \
  -state artifacts/data-card-archive.json \
  -output artifacts/data-card-demo.json
```

演示命令会执行：写入人工说明 → 对照 v1/v2 → 激活 v2 → 回滚 v1 →
校验删除字段恢复、单位变化、异常分布和人工说明保留。当前仓库中的
`artifacts/data-card-archive.json` 与 `artifacts/data-card-demo.json`
即由上述命令生成，六项检查全部通过。

## 启动服务

```bash
go run ./cmd/server -addr 127.0.0.1:8080 \
  -seed-dir data \
  -state var/datacard-archive.json
```

主要接口：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查与运行时 Go 版本 |
| GET | `/api/v1/datasets` | 数据集与当前激活版本 |
| GET | `/api/v1/schemas/{dataset}` | 全部历史表结构 |
| GET | `/api/v1/schemas/{dataset}/versions/{version}` | 单个版本结构 |
| GET | `/api/v1/schema-diff/{dataset}?from=v1&to=v2` | 版本对照 |
| GET | `/api/v1/cards/{dataset}/versions/{version}` | 完整数据卡 |
| GET | `/api/v1/cards?dataset=orders` | 数据卡列表 |
| GET | `/api/v1/mock-distribution/{dataset}?version=v1` | 本地 mock 异常分布 |
| PATCH | `/api/v1/cards/{dataset}/versions/{version}/fields/{field}/segments/{segment}` | 逐段修订 |
| POST | `/api/v1/schemas/{dataset}/activate` | 激活版本 |
| POST | `/api/v1/schemas/{dataset}/rollback` | 回滚历史版本并重算 |
| POST | `/api/v1/cards/{dataset}/versions/{version}/rebuild` | 手动重算 |
| POST | `/api/v1/schemas/{dataset}/versions` | 发布新表结构版本 |
| GET | `/api/v1/revisions?dataset=orders` | 修订历史 |
| GET | `/api/v1/events/{dataset}` | 控制事件与回滚记录 |

详细请求示例见 `docs/API.md`。

## 数据卡不变量

- 自动段 `missing_stats`、`anomaly_distribution`、`quality_issues` 随 schema/mock 重算。
- 人工段 `meaning`、`sensitivity`、`owner`、`manual_note` 以
  `dataset/version/field/segment` 为键保存；重算时合并，不被自动结果覆盖。
- 每次修订、激活、回滚和手动重建都递增卡片 `generation`，并写入事件/修订历史。
- 删除字段只从新版本卡的 `fields` 中消失，差异和事件保留删除来源；回滚后旧字段重新出现。
- 单位变化生成 `unit_changed=true`、`previous_unit` 和 `UNIT_CHANGED` 质量问题。
- 所有统计与控制值都带 `SourceRef`，归档采用临时文件加 `rename` 原子替换。
