# pendingq：待确认问题保留与分段受理服务

纯 Go 1.24 标准库实现，无第三方依赖。用户暂离后，待确认问题会原样保留而不是反复追问；
新一轮证据只重开受影响问题，已回答内容不会重复询问。

## 能力

- 待答项保留：问题持续留在待问队列，已回答/已跳过/已闭环的问题不会重复出现。
- 分段受理：一个批次可提交多个分段（回答或跳过），逐段产出回执，跳过必须带原因。
- 超时管理：每个问题带 `deadline`；超时标记 `expired`，补交回答仍受理并标记 `late`。
- 任务版本：计划修订或证据重开都会递增版本；过期版本提交受理/证据返回 409。
- 证据驱动：证据按 `question_key` 或 `tag` 命中，只重开受影响问题，旧回答进入 `history`。
- 含糊与冲突：本地 mock 的含糊回答、多调用方冲突回答保留差异范围、处理状态、调用方与回执。
- JSON 留存：任务、计划、问题、批次、差异、证据各一份 JSON，回执使用 `receipts.jsonl` 追加。

## 目录结构

- `internal/model`：领域模型（任务、计划、问题、回执、批次、差异、证据）。
- `internal/store`：JSON 文件持久化，临时文件 + rename 原子写。
- `internal/service`：核心规则（受理、超时、版本、证据、差异消解）。
- `internal/httpapi`：JSON HTTP 接口。
- `internal/mock`：本地 mock 调用方，产出含糊/冲突/跳过分段。
- `cmd/server`：HTTP 服务入口。
- `cmd/demo`：端到端演示，输出与 `artifacts/demo-transcript.txt` 同构的流程。

## 运行

```bash
go test ./...
go run ./cmd/demo ./demo-data
PENDINGQ_ADDR=:8080 PENDINGQ_DATA_DIR=./data go run ./cmd/server
```

## HTTP 接口

- `POST /tasks`：创建任务（可传 `timeout_seconds`，默认 86400）。
- `POST /tasks/{id}/plans`：登记计划；再次调用会把旧计划标为 `superseded` 并递增版本。
- `POST /tasks/{id}/intake`：分段受理，body 带 `version` 与 `segments`。
- `GET /tasks/{id}/queue`：当前待问队列（懒标记超时）。
- `POST /tasks/{id}/evidence`：提交证据，只重开命中的已回答/已跳过问题。
- `POST /tasks/{id}/diffs/resolve`：人工消解含糊/冲突差异。
- `GET /tasks/{id}/questions|plans|evidence|diffs|batches`：查询留存数据。

## 留存文件

| 文件 | 内容 |
| --- | --- |
| `tasks.json` | 任务聚合与当前版本、超时秒数 |
| `plans.json` | 全部计划版本，含 `superseded` 旧计划 |
| `questions.json` | 问题状态、当前回答、历史回答、证据关联、重开次数、截止时间 |
| `batches.json` | 受理批次汇总（accepted/competing/rejected、差异与回执引用） |
| `receipts.jsonl` | 每分段一条回执（JSON Lines 追加） |
| `diffs.json` | 含糊/冲突差异的范围、原始说法、调用方、回执与消解结果 |
| `evidence.json` | 证据及其对每个命中问题的重开影响 |

## 受理口径

- 明确回答：`accepted`，问题转为 `answered`。
- 含糊回答：回执 `accepted` 但问题保持 `pending`，同时登记 `vague` 差异。
- 冲突回答：同一问题出现多个不同值，相关回执 `competing`，问题保持 `pending` 并登记 `conflict` 差异。
- 跳过：必须带 `reason`，问题转为 `skipped`；缺原因或未知问题的分段记为 `rejected`，不改变问题状态。
