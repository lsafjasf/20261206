# 20261206

Repository initialized for 20261206.

## 证据仲裁服务（Go 1.24，仅标准库）

当多位标注者对同一答案给出不一致证据时，本服务为每个
「主张（claim）+ 引用（citation）+ 标注版本（annotationVersion）」
维护一条只追加的仲裁链。每一次判断都独立保留，矛盾引用同时保留来源、
业务状态与处理状态；仲裁完成后才到达的新证据只能重开相关项，
不能覆盖历史理由。

### 设计不变量

- 每次判断一条记录：`Judgment` 只追加，不原地改写；矛盾双方各自保留
  `sources`（来源）与 `processingStatus`（处理状态）。
- 两类状态分离：`state` 描述仲裁业务状态（`open/conflicted/decided/reopened`），
  `processingStatus` 描述证据处理状态（`received/comparing/conflicted/
  accepted/rejected/quarantined`）。
- 迟到证据隔离：`decided` 后到达的判断标记为 `quarantined`，仲裁项转为
  `reopened`，原决定与历史理由原样保留。
- 决定留痕：再次决定时旧决定进入 `decisionHistory`，并记录 `replacedId`。
- 回退保留旧值：每次决定前创建 `RollbackPoint`，回退只恢复状态与决定字段，
  判断、异议、事件链继续累积。
- 消息投递：决定、异议、回退、重开都会带 `oldValue` 投递到
  `outbox.json`；完整状态原子写入 `state.json`（临时文件 + rename）。

### 目录结构

- `internal/domain`：领域模型（仲裁项、判断、决定、异议、回退点、会话、对照）。
- `internal/store`：内存索引 + `sync.RWMutex` + JSON 文件原子持久化。
- `internal/service`：分步提交、冲突检测、仲裁、异议、回退、重开与投递编排。
- `internal/mock`：本地确定性矛盾引用数据源，无外部依赖。
- `internal/httpapi`：基于 `net/http` 方法化路由的 JSON 接口。
- `cmd/arbiter`：服务入口。

### 运行与测试

```bash
go test ./...
go run ./cmd/arbiter -addr :8080 -data-dir ./data/arbiter
```

也可用环境变量 `ARBITER_ADDR`、`ARBITER_DATA_DIR` 覆盖默认值。

### HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/sessions` | 创建分步提交会话 |
| GET  | `/api/sessions/{id}` | 查看会话与所有步骤 |
| POST | `/api/sessions/{id}/steps` | 追加一步提交，返回逐项对照 |
| GET  | `/api/sessions/{id}/comparison` | 会话维度逐项对照与冲突清单 |
| POST | `/api/sessions/{id}/finalize` | 完成会话 |
| POST | `/api/sessions/{id}/abandon` | 放弃会话 |
| GET  | `/api/items` | 列出全部仲裁项 |
| GET  | `/api/items/{claimId}/{citationId}/{version}` | 查看完整仲裁链 |
| POST | `/api/decisions` | 下最终决定（自动建回退点并投递） |
| POST | `/api/dissents` | 对决定追加异议 |
| POST | `/api/rollbacks` | 按回退点恢复旧值 |
| POST | `/api/mock/contradictions` | 摄入本地 mock 的矛盾引用说明 |
| GET  | `/api/outbox` | 查看已投递消息（含 `oldValue`） |

### 端到端示例

```bash
# 1) 摄入互相矛盾的引用说明，两方来源与处理状态同时保留
curl -s -X POST localhost:8080/api/mock/contradictions \
  -H 'Content-Type: application/json' \
  -d '{"claimId":"claimA","citationId":"citA","annotationVersion":"v2"}'

# 2) 仲裁决定（决定前自动保留回退点并投递旧值）
curl -s -X POST localhost:8080/api/decisions \
  -H 'Content-Type: application/json' \
  -d '{"key":{"claimId":"claimA","citationId":"citA","annotationVersion":"v2"},
       "arbiterId":"arb-1","outcome":"supports","reason":"采纳营收口径"}'

# 3) 分步提交迟到证据：只重开，不覆盖历史理由
SID=$(curl -s -X POST localhost:8080/api/sessions \
  -H 'Content-Type: application/json' -d '{"annotatorId":"ann-late"}' | jq -r .id)
curl -s -X POST localhost:8080/api/sessions/$SID/steps \
  -H 'Content-Type: application/json' \
  -d '{"note":"late evidence","items":[{"key":
       {"claimId":"claimA","citationId":"citA","annotationVersion":"v2"},
       "citation":{"id":"citA"},"verdict":"refutes",
       "reason":"仲裁后新证据","sources":["local-mock://new"]}]}'

# 4) 查看仲裁链与投递文件
curl -s localhost:8080/api/items/claimA/citA/v2
cat ./data/arbiter/outbox.json
```

### 持久化文件

- `state.json`：全部仲裁项、会话、投递消息与 ID 计数器，写盘采用
  `写临时文件 → rename`，避免半写文件。
- `outbox.json`：投递消息数组，每条包含 `kind`、`key`、`oldValue`、
  `payload` 与 `publishedAt`，重启后仍可继续消费。
