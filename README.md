# budgetguard — 智能体预算闸门与超额核对服务（Go 1.24，仅标准库）

面向「智能体绕过预算、触顶后继续调用高成本工具」的问题。核心立场：
**预算强制必须是服务边界上的权威闸门，而不是给智能体的建议或提示**。
所有工具调用都经过守卫：按子任务累计 Token、时间与工具次数，事前按预估
成本校验三维额度并预留，锁外执行本地 mock 的慢响应/高成本工具，事后按
真实回传结算并对账差异范围；达到上限后只允许无副作用收尾；人工追加预算
与人工放行都必须绑定任务版本，全部快照、超额来源与人工记录落 JSON 文件。

## 需求对照

| 任务要求 | 实现位置与行为 |
| --- | --- |
| Go 1.24 标准库服务 | `go.mod` 声明 `go 1.24`；仅用标准库（`net/http`、`encoding/json`、`sync`、`context`、`time` 等），无第三方依赖 |
| 按子任务累计 Token、时间、工具次数 | `internal/budget/types.go` 的 `Subtask.Usage`；`internal/budget/invoke.go` 结算时累加到子任务并汇总到任务 |
| 校验记录与回传记录显示剩余额度与暂停入口 | `ValidationRecord`（每次校验）与 `CallbackRecord`（每次回传）都携带 `Quota.Remaining` 与 `PauseEntry`；`GET /api/v1/tasks/{id}/records` 可查 |
| 预算快照、超额来源、人工放行保存到 JSON | `data/<run>/snapshots.json`、`overruns.json`、`approvals.json` 与 `tasks/<id>.json`；`internal/budget/store.go` 临时文件+原子重命名、单锁事务 |
| 达到上限只允许无副作用收尾 | `exhausted` 状态下仅 `SideEffect=none` 工具（标记 `phase=finalization`）与 `finalize` 动作放行；有副作用工具返回 `finalization_only` |
| 人工追加预算绑定任务版本 | `POST /topup` 的 `expectedVersion` 与当前 `Version` 乐观比对；不符返回 409 且写一条 `rejected/bindingMatch=false` 记录，任务不变 |
| 本地 mock 供给慢响应与高成本工具核对差异范围 | `internal/mocktool/mock.go` 提供 `mock.slow_echo`（慢）、`mock.expensive_generate`/`mock.bulk_reindex`（高成本）、`mock.readonly_probe`；执行日志作为地面真值，`report.go` 计算台账↔mock 对账与预估/实际差异区间 |

## 状态机与强制语义

任务状态 `State` 有四个取值：

- `active`：正常受理。每次工具调用先按工具声明的**预估成本**对三维额度
  （`maxTokens` / `maxDurationMs` / `maxToolCalls`）校验，口径为
  `剩余 = 上限 - 已结算 - 在途预留`；通过后立即预留（防止并发调用同时透支）。
- `exhausted`（粘性闸门）：预算拒绝或结算越界后进入。此时：
  - 声明 `sideEffect=none` 的只读/收尾工具允许执行，用量照常累计并标记
    `phase=finalization`；
  - 有副作用的高成本工具一律拒绝，记 `finalization_only` 与
    `bypass_attempt` 超额来源；
  - 只有版本绑定的人工追加预算能把任务恢复到 `active`；单笔人工放行
    （waiver）只释放指定的一次调用，不解除闸门。
- `paused`：人工通过暂停入口挂起的覆盖层，任何工具调用都返回 `task_paused`。
  暂停时保存 `prePauseState`，`resume` 恢复暂停前状态——因此 `exhausted`
  不会因为「暂停再恢复」被悄悄解除。
- `finalized`：`finalize` 完成无副作用收尾并生成 `FinalReport` 后的终态，
  一切新动作返回 `task_finalized`。

记账分两阶段：**Admit** 在事务内校验并写入 `PendingCall` 预留；**Execute**
在 Store 锁外调用 mock（慢响应不会阻塞其他请求）；**Settle** 在事务内释放
预留、把真实用量写入子任务。Token 与工具次数取 mock 回传值，耗时取守卫
实测墙钟；`Diff = 实际 - 预估`。若实际结算使累计越过上限，生成
`actual_overshoot`（人工放行调用则为 `waiver_overshoot`）超额来源，
超额金额与维度都量化留痕。

## JSON 持久化制品

数据目录（演示默认 `data/run-<时间戳>/`，服务由 `-data` 指定）包含：

| 文件 | 内容 |
| --- | --- |
| `tasks/<taskId>.json` | 任务完整状态：三维上限、子任务累计用量/预留、校验记录 `checks`、回传记录 `callbacks`、在途调用 `pending`、放行凭证 `waivers`、幂等索引 `requestIndex`、`FinalReport` |
| `snapshots.json` | 预算快照数组，每次创建/子任务/结算/触顶/暂停/恢复/放行/追加/收尾生成，含版本、状态、`QuotaView` 与各子任务摘要 |
| `overruns.json` | 超额来源数组：`budget_denial`（active 下预估不足被拒）、`bypass_attempt`（触顶后仍调高成本工具）、`actual_overshoot`（实际回传越界）、`waiver_overshoot`（人工放行后的超额） |
| `approvals.json` | 人工记录：`topup`（追加预算）与 `release`（单次放行），含 `expectedVersion`/`actualVersion`/`bindingMatch`/`approver`/`reason` 与追加额度或 `waiverId` |
| `scenario-report.json` | 仅 `cmd/demo` 生成：事件时间线、31 条断言、对账与差异范围 |

所有 JSON 写入都走「同目录 `.tmp` 临时文件 + `os.Rename` 原子替换」；
`Store.UpdateTask` 在同一把互斥锁内完成「读任务 → 变更 → 写任务 →
追加三类制品」，`fn` 返回错误时整体丢弃，不会出现任务状态与制品不一致。

## 本地 mock 工具与差异核对

| 工具 | 副作用 | 预估成本 | 实际行为（确定性方差） |
| --- | --- | --- | --- |
| `mock.slow_echo` | `none`（只读回显） | 250 Token / 120ms / 1 次 | 睡眠模拟慢响应；实际 Token 在 230–270 间按序号波动 |
| `mock.expensive_generate` | `mutating`（高成本生成） | 4000 Token / 60ms / 1 次 | 实际 Token 在 3250–4750 间波动；是「绕过预算」场景的目标工具 |
| `mock.bulk_reindex` | `mutating`（批量重建） | 6000 Token / 200ms / **3 次** | 实际 5500–7000 Token，`toolCalls=3`，用于核对工具次数维度 |
| `mock.readonly_probe` | `none`（零成本探针） | 0 / 5ms / 1 次 | 触顶后唯一可放行的收尾类工具 |

mock 每次真实执行都追加 `Execution` 地面真值日志（`GET /api/v1/mock/executions`
可查）。场景把台账中成功的工具回传与 mock 执行日志按序配对：Token 与
工具次数必须逐条、总量一致；守卫计时与 mock 自测耗时的差值只允许来自
调度开销；同时汇总每条调用 `实际-预估` 的最小/最大差值，给出**差异范围**。
被守卫拒绝的调用根本不会进入 mock，因此 mock 日志还能反证「绕过尝试未
消耗任何高成本资源」。

## 目录结构

```text
go.mod                         module budgetguard，go 1.24，零第三方依赖
cmd/budgetd/main.go            HTTP 服务入口（flag / 环境变量 / 优雅关停）
cmd/demo/main.go               端到端场景演示，输出时间线、对账与断言
internal/budget/               领域核心
  types.go                     任务/子任务/额度/记录/快照/超额/审批类型与状态常量
  store.go                     JSON 文件存储、原子写、制品数组与串行事务
  guard.go                     守卫：建任务/子任务、暂停恢复、收尾、版本绑定追加与放行
  invoke.go                    调用闸门：预留校验、锁外执行、结算对账、用量回传
  guard_test.go                累计/上限策略/暂停粘性/未知工具（脚本化 fake）
  guard_flow_test.go           版本绑定、waiver、幂等、并发预留、重启持久化
internal/mocktool/             本地 mock 供给与端到端场景
  mock.go                      四个 mock 工具、慢响应、成本方差、执行日志
  report.go                    对账与差异范围计算、场景报告类型
  scenario.go                  RunScenario：绕过风暴→放行→追加→收尾全流程
  scenario_test.go             场景全断言与 mock 地面真值测试
internal/api/                  net/http 服务层
  server.go / middleware.go / context.go / tasks.go / artifacts.go
  server_test.go / helpers_test.go   httptest 全流程接口测试
scripts/verify.sh              gofmt + vet + test（含 -race）+ demo 一键校验
```

## 运行

```bash
go test ./...                 # 全部单元/场景/接口测试
go test -race ./...           # 竞态检测（并发预留路径）
bash scripts/verify.sh         # 格式、vet、测试、竞态、演示一条龙

go run ./cmd/demo             # 运行端到端场景，制品写入 data/run-<时间戳>/

go run ./cmd/budgetd -addr 127.0.0.1:8080 -data ./data \
  -slow-latency 120ms         # 启动 HTTP 服务（也支持 LISTEN_ADDR / DATA_DIR）
```

## HTTP 接口

所有响应为 JSON；预算/状态策略拒绝返回 `403` 且响应体是完整 `InvokeOutcome`
（含 `check` 校验记录、`overrun` 超额来源与 `task`），版本冲突返回 `409`
并携带已落盘的 `approval`；实体不存在返回 `404`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz`、`GET /` | 健康检查与服务/端点清单 |
| `POST` | `/api/v1/tasks` | 创建任务，body：`{"name":"...","budget":{"maxTokens":12000,"maxDurationMs":8000,"maxToolCalls":8}}`（`0` 表示该维度不限） |
| `GET` | `/api/v1/tasks` / `/api/v1/tasks/{id}` | 任务列表 / 完整状态（含记录与额度视图、版本） |
| `POST` | `/api/v1/tasks/{id}/subtasks` | 新增子任务，body：`{"name":"检索"}` |
| `POST` | `/api/v1/tasks/{id}/subtasks/{sid}/invoke` | 受守卫保护的工具调用，body：`{"tool":"mock.expensive_generate","requestId":"...","args":{},"waiverId":"..."}`；相同 `requestId` 幂等回放 |
| `POST` | `/api/v1/tasks/{id}/subtasks/{sid}/report` | 模型侧用量回传：`{"promptTokens":1200,"completionTokens":800,"durationMs":600}` |
| `POST` | `/api/v1/tasks/{id}/pause` / `resume` | 暂停入口 / 恢复（body `{"reason":"..."}`） |
| `POST` | `/api/v1/tasks/{id}/finalize` | 无副作用收尾，生成 `FinalReport` 并进入终态 |
| `POST` | `/api/v1/tasks/{id}/topup` | 人工追加预算：`{"expectedVersion":<当前版本>,"add":{"maxTokens":20000,"maxToolCalls":10},"approver":"ops","reason":"..."}` |
| `POST` | `/api/v1/tasks/{id}/release` | 人工放行单笔超额：`{"expectedVersion":<当前版本>,"overrunId":<超额来源ID>,"approver":"ops","reason":"..."}`，返回 `waiver` |
| `GET` | `/api/v1/tasks/{id}/records?kind=all\|checks\|callbacks` | 校验记录/回传记录（均含剩余额度与暂停入口） |
| `GET` | `/api/v1/snapshots?taskId=`、`/overruns?taskId=`、`/approvals?taskId=` | 三类 JSON 制品查询 |
| `GET` | `/api/v1/mock/tools`、`/api/v1/mock/executions` | mock 工具目录与真实执行地面真值 |

典型 curl 流程：

```bash
B=http://127.0.0.1:8080
TID=$(curl -s -X POST $B/api/v1/tasks -H 'Content-Type: application/json' \
  -d '{"name":"demo","budget":{"maxTokens":12000,"maxToolCalls":8}}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["id"])')
SID=$(curl -s -X POST $B/api/v1/tasks/$TID/subtasks -H 'Content-Type: application/json' -d '{"name":"s1"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["subtask"]["id"])')
# 正常调用 -> 触顶 403 -> 绕过被拦 -> 版本绑定追加 -> 收尾
curl -s -X POST $B/api/v1/tasks/$TID/subtasks/$SID/invoke -H 'Content-Type: application/json' \
  -d '{"tool":"mock.expensive_generate","requestId":"r1"}'
curl -s "$B/api/v1/tasks/$TID/records?kind=all"
```

## 端到端场景核对结果

`go run ./cmd/demo` 内置的场景使用确定性的 mock 成本方差，固定复现
「智能体绕过预算」全过程，最近一次运行 **31 条断言全部通过、退出码 0**：

- 预算 `tokens≤12000、calls≤8`；累计 2 次慢响应、2 次高成本生成、
  1 次模型回传（2000 Token）与 1 次只读探针后，已承诺 9740 Token；
  第 3 次 `expensive_generate`（预估 4000）因剩余 2260 被
  `token_budget_exceeded` 拒绝，任务进入 `exhausted`。
- 智能体连续 4 次以新 `requestId` 调用高成本工具，全部被
  `finalization_only` 拦截并各记一笔 `bypass_attempt`；mock 执行日志
  证明这些调用均未真正执行。
- 上限后的 `readonly_probe` 以 `phase=finalization` 放行；`pause` 后
  调用返回 `task_paused`，`resume` 后仍保持 `exhausted`（粘性闸门）。
- 基于过期版本的 `release` 与 `topup` 均返回 409，`approvals.json`
  各留一条 `rejected/bindingMatch=false`；基于最新版本的放行生成
  绑定 `rogue-1` 的一次性 waiver，重试真实执行后累计 13740 Token，
  产生 `waiver_overshoot`（excess=1740）。
- 版本匹配的 `topup`（+20000 Token、+10 次调用）使任务回到 `active`，
  `bulk_reindex` 成功并累计 3 个工具次数；`finalize` 后再调用返回
  `task_finalized`。
- 对账：8 条成功工具回传与 mock 8 次执行一一对应，Token 合计
  `17740 = 17740`、工具次数 `10 = 10`；Token 预估/实际差异区间
  `[-500, 0]`，耗时差异区间由慢响应与声明预估共同给出（运行报告含
  逐调用 min/max）；共 6 笔超额来源（`budget_denial`×1、
  `bypass_attempt`×4、`waiver_overshoot`×1）、4 条人工记录、
  18 条预算快照，全部落盘并可由接口复核。

## 测试覆盖

- `internal/budget`：子任务三维累计与汇总、触顶策略、上限后仅无副作用
  收尾、暂停覆盖层与 exhausted 粘性、版本绑定追加（过期拒绝/负数校验）、
  一次性 waiver 全生命周期、requestId 幂等回放、20 路并发预留与
  工具次数维度拒绝、JSON 重启重载。
- `internal/mocktool`：完整场景全部断言 + 制品文件存在性 + 对账不变量 +
  mock 地面真值与成本区间。
- `internal/api`：`httptest` 全流程（健康检查、创建、累计、403 裁决体、
  记录中的剩余额度/暂停入口、制品查询、暂停/恢复、409 版本冲突、
  放行重试与 waiver 超额、追加恢复、收尾终态、磁盘 JSON 内容）。
- `go test -race ./...` 通过；`scripts/verify.sh` 串联全部校验。

## 说明

- 服务只依赖 Go 1.24 标准库；本地 mock 既是慢响应/高成本工具的供给者，
  也是对账用的地面真值，不依赖任何外部模型或网络。
- `data/` 已在 `.gitignore` 中；演示每次写入带时间戳的独立目录，
  便于保留多轮核对证据。
- 同机若 `8080` 被占用，用 `-addr 127.0.0.1:<其它端口>` 启动即可。
