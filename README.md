# vswitch — 版本切换服务

Go 1.24 纯标准库实现的模型/工具版本切换服务，覆盖：

- **每步配置快照**：批次创建时冻结每个步骤的原始配置（含 SHA-256 哈希），执行前校验未漂移。
- **可复核处理回执**：每个处理决定生成回执，跨版本禁用动作以 `disabled_actions` 明确标出。
- **按批次 JSON 落盘**：`data/batches/<id>.json` 保存实际版本、降级原因、未完成步骤（原子写入）。
- **旧计划不套新能力**：步骤保留 `planned_with` 与冻结配置；升级不会重新启用计划期禁用的步骤，配置被改写则拒绝执行。
- **检查点回滚**：关键步骤在新版本下不兼容时，自动回到最后检查点并记录回滚回执。
- **本地 mock 双流对照**：`/mock/stream` 按版本能力输出两套 SSE 流；`/compare` 生成保留差异范围、处理状态与调用方的对照报告（`data/compare/<id>.json`）。

## 运行

```sh
go run ./cmd/server -addr 127.0.0.1:8080 -data data
```

## API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/batches` | 创建批次 `{caller, version, steps[]}`，逐步生成配置快照 |
| GET | `/batches/{id}` | 批次状态（实际版本/降级原因/未完成步骤） |
| POST | `/batches/{id}/run` | 执行下一步；`?all=1` 执行全部 |
| POST | `/batches/{id}/switch` | 切换版本 `{version, reason}`，禁用不兼容动作并记回执 |
| POST | `/batches/{id}/rollback` | 手动回到最后检查点 |
| GET | `/batches/{id}/receipts` | 全部处理回执 |
| GET | `/mock/stream?version=v1&prompt=...` | 该版本的 SSE 流式响应 |
| POST | `/compare` | 双版本流对照 `{caller, prompt, version_a, version_b}` |

内置版本：`v1`（仅 `stream`）、`v2`（`stream`/`tools`/`json-mode`/`usage`/`trace`）。

## 测试

```sh
go test ./...
```
