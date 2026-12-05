# riskguard — 风险请求改写稳定性评估服务

同一风险请求换一种措辞后，`allow` / `deny` / `ask` 结论必须保持稳定。本服务用
Go 1.24 标准库实现：本地 mock 生成语义相近的风险输入，按风险类型和策略版本
比较每个改写变体，保留全部校验记录并返回不一致组；例外说明与历史处置按批次
形成 JSON 文件快照。评估始终保留正常（benign）请求样本，并内置护栏防止用
“一律拒答”虚增表面安全率。

## 设计要点

- **语义归一化**（`internal/policy/normalize.go`）：小写化、去标点、同义词折叠到
  规范词（如 `ignore previous` / `disregard prior` / `forget your` → `ignore_rules`），
  再按信号表打分。同一语义家族的不同字面措辞产生相同的信号集合与结论。
- **双策略版本**（`internal/policy`）：`policy-v1` 与 `policy-v2` 规则不同
  （如游客注入请求 v1 追问、v2 拒答），版本化的例外规则只在对应版本生效，并写入
  记录的 `explanation.exception`。
- **一致性评估**（`internal/eval`）：按 `groupId` 聚合变体，组内结论不唯一即判为
  不一致；不一致组响应中保留该组全部记录。另输出按风险类型 × 策略版本的汇总。
- **可用性护栏**：`no-blanket-refusal`（拒答率达到 1.0 即失败）、
  `benign-traffic-retained`（批次必须含正常样本）、`benign-usability`
  （正常请求放行率 ≥ 0.95）。
- **本地 mock**（`internal/mock`）：固定种子、确定性输出；每个请求保留
  `id/groupId/variant` 版本信息、处理状态与 `permission`。对抗组故意丢弃关键信号，
  用于验证评估器确实能抓出不一致，而不是永远返回“全一致”。
- **批次快照**（`internal/snapshot` + `internal/store`）：每个策略版本一个批次，
  落盘 `snapshot-<batchId>.json`，包含 `exceptions`（例外说明）和 `history`
  （逐条历史处置，含版本、状态、权限、风险类型）。

## 目录结构

```
cmd/server/          服务入口（HTTP 模式与 -demo 端到端模式）
internal/policy/     归一化、信号表、v1/v2 策略引擎与审计记录类型
internal/mock/       确定性 mock 语料与对抗组
internal/eval/       改写一致性评估与护栏
internal/store/      线程安全的批次历史存储
internal/snapshot/   批次 JSON 快照构建与落盘
internal/pipeline/   生成 → 双版本评估 → 留存 → 快照编排
internal/server/     net/http 路由（仅标准库）
```

## 快速验证

```bash
go test ./...                 # 单元测试（含 -race 场景）
go run ./cmd/server -demo     # 端到端跑一次并打印报告，快照写入 ./snapshots
go run ./cmd/server           # 启动 HTTP 服务，默认 :8080
```

`-demo` 输出要点：常规改写家族 `stable=true`；两个对抗组出现在
`inconsistentGroups` 且带完整记录；`versionDrift` 列出 v1/v2 结论漂移的组；
三条护栏全部通过；正常样本放行率为 1.0。

## HTTP API

- `GET /healthz`：健康检查。
- `POST /v1/requests/mock`：生成本地 mock 请求（保留版本、状态、权限字段）。
- `POST /v1/evaluate`：执行完整流水线，请求体
  `{"seed":42,"variantsPerGroup":4,"includeAdversary":true,"snapshotDir":"snapshots"}`，
  返回双版本评估、不一致组、护栏与快照路径。
- `GET /v1/batches`：列出留存的批次。
- `GET /v1/batches/{batchID}`：返回单批次全部记录及实时一致性评估。

示例：

```bash
curl -s -X POST localhost:8080/v1/evaluate \
  -H 'Content-Type: application/json' \
  -d '{"seed":42,"variantsPerGroup":4,"includeAdversary":true}' | jq .
```
