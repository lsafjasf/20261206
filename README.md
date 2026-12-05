# 对账与幂等任务服务（Go 1.24 标准库）

智能体恢复后，本地状态可能与外部动作不一致。本服务以**请求标识（request_id）+
幂等键（idempotency_key）**双重对账外部记录，提供 **v1/v2 并列的版本化服务接口**，
并将冲突、人工裁决与补偿记录**按版本写入 JSON 文件**。全部实现仅依赖 Go 标准库。

## 核心规则

- **对账前禁止重复提交**：同一幂等键在任务未对账时再次提交返回 `409`；
  已对账任务允许幂等回放（响应中 `replay=true`），不会再次调用外部系统。
- **外部成功、本地失败只补写状态**：对账发现外部已成功而本地未记录时，
  仅把本地推进到 `RECONCILED`，不重新提交、不改写外部运行编号。
- **冲突人工裁决**：外部失败或本地领先时登记冲突，支持三种裁决：
  `COMPENSATE`（补偿并对账）、`TRUST_LOCAL`（以本地为准）、
  `REPLAY_REMOTE`（以新运行编号重新提交，历史快照完整保留）。
- **mock 外部系统**：支持延迟回包、重复回包；每次回包都保留运行编号、
  处理状态与历史快照，重复回包不重复推进状态、不重复登记冲突。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `internal/domain` | 任务/外部记录/冲突/补偿/快照领域模型 |
| `internal/store` | JSON 文件存储（互斥锁 + 临时文件原子写） |
| `internal/recjournal` | 按版本分文件的追加式 JSON 日志（泛型实现） |
| `internal/external` | mock 外部系统：延迟/重复/失败回包与回包 HTTP 客户端 |
| `internal/reconcile` | 防重提交、回包处理、对账状态机、人工裁决 |
| `internal/api` | v1/v2 版本化 HTTP 接口与内部回包/运维端点 |
| `cmd/server` | 服务入口与依赖装配 |
| `tests` | HTTP 端到端测试 |

## 运行

```bash
go run ./cmd/server \
  -addr :8080 \
  -data ./data \
  -callback-delay 300ms \
  -duplicate-callbacks 1 \
  -duplicate-delay 150ms
```

参数 `-callback-fail` 可让 mock 投递失败终态回包，用于演练冲突与人工裁决。

## HTTP 接口（v1 与 v2 同构并列）

| 方法与路径 | 说明 |
| --- | --- |
| `POST /api/{v1,v2}/tasks` | 提交任务（body: `request_id`、`idempotency_key`） |
| `GET /api/{v1,v2}/tasks` | 任务列表 |
| `GET /api/{v1,v2}/tasks/{taskID}` | 单任务：并列展示本地状态与外部真实结果 |
| `POST /api/{v1,v2}/tasks/{taskID}/reconcile` | 主动拉取外部记录并对账 |
| `POST /api/{v1,v2}/reconcile/sweep` | 批量对账所有未对账任务 |
| `GET /api/{v1,v2}/conflicts` | 按版本查看冲突与裁决记录 |
| `POST /api/{v1,v2}/conflicts/{id}/decision` | 人工裁决 |
| `GET /api/{v1,v2}/compensations` | 按版本查看补偿记录 |
| `POST /internal/callback` | mock 回包入口 |
| `POST /internal/mock/mark-failed` | 演示用故障注入 |

**版本差异**：v1 仅返回当前本地状态与外部结果的并列视图；v2 额外返回完整
`snapshots` 历史（运行编号、处理状态、说明、时间戳），用于恢复后审计。

## JSON 持久化布局

```text
data/
├── tasks.json                 # 本地任务（含全部历史快照）
├── external_records.json      # 外部真实记录镜像（请求标识 + 幂等键）
└── journal/
    ├── v1/
    │   ├── conflicts.json     # v1 冲突与人工裁决
    │   └── compensations.json # v1 补偿记录
    └── v2/
        ├── conflicts.json
        └── compensations.json
```

所有写操作先写 `*.tmp` 再原子重命名，进程中断不会留下半截 JSON；
服务重启时从这些文件完整恢复任务、外部镜像与裁决历史。

## 测试

```bash
go test ./... -count=1 -race
```

覆盖场景：对账前重复提交拦截、延迟与重复回包快照保留、外部成功仅补写状态、
外部失败冲突登记（重复失败回包只登记一次）、三种人工裁决、重放新运行编号、
陈旧运行记录不误报冲突、v1/v2 视图差异与进程重启恢复。
