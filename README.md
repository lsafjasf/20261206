# plansvc — 计划版本比对与选择性撤销对账服务（Go 1.24，仅标准库）

智能体执行长任务时用户中途修改目标，服务**不整批重启原计划**，而是比对计划版本：
只撤销受影响步骤、保留已完成读取，按实时权限处理新旧依赖；变更、回退点与人工锁定项
去重后写入 JSON 快照。迟到的旧结果只作证据，绝不触发写入；本地 mock 模拟冲突计划，
执行中的副作用在对账完成后才继续结算。

## 语义对照

- **版本比对**：步骤以稳定 `id` 跨版本匹配，`internal/replan/diff.go` 产出
  `added / removed / changed / unchanged` 变更集与字段级差异，并保留
  `old_dependencies`、`new_dependencies` 两组依赖边；受影响集合沿旧依赖图向下游传播。
- **只撤销受影响步骤**：`internal/replan/reconcile.go` 对每个步骤给出裁决：
  未变更的已完成读取 `preserve`（状态转 `preserved`，结果保留、不再派发）；
  定义变更的读取 `reread`（旧结果入证据后按新定义重读）；被移除/变更的已完成或在途
  写入 `revoke`（生成回退点并经 mock 网关补偿）；未开始且被移除的步骤 `cancel`；
  新步骤 `execute`。
- **保留已完成读取**：读取无副作用，跨版本不撤销；未变更读取在再次 `run` 时被跳过
  （测试断言同一读取的网关调用次数为 1）。
- **按权限处理新旧依赖**：每个动作派发前用 `PermissionStore` 实时复检 `scope`，
  不缓存授权；补偿撤销同样需要对应写权限，权限不足时回退点置 `blocked_permission`、
  快照状态 `awaiting_permission`，授权后可调用补偿接口重试。新计划依赖边驱动拓扑执行，
  依赖被撤销/未完成的下游步骤自动阻塞。
- **人工锁定**：`POST /runs/{id}/locks` 或计划步骤的 `locked:true` 声明锁定；
  同一材质的重复锁定幂等去重。锁定项不被 diff 自动撤销；若新计划要移除/改动锁定步骤，
  裁决 `lock_conflict`，快照状态 `awaiting_lock` 并列出 blocker，等待人工裁决。
- **JSON 快照去重**：`Snapshot` 汇总变更、回退点、锁定项与新旧依赖，
  `DedupChanges / DedupRollbacks / DedupLocks / DedupSnapshot` 按稳定键去重并记录
  `dedup` 计数；每次对账原子写入 `snapshots.json` 与独立文件
  `data/snapshots/<snap-id>.json`。
- **迟到旧结果仅作证据**：`POST /runs/{id}/results` 校验 `plan_version` 与节点执行
  版本；旧版本、已撤销/退役步骤或非运行中节点的结果一律写入 `evidence.json`
  （`disposition=evidence_only`）并返回 `409`，不更新节点状态、不派发任何写入。
  在途旧写入在对账后返回的结果同样只入证据，先补偿再把节点置 `revoked`。
- **冲突计划 mock 与对账屏障**：`internal/replan/mock_plans.go` 内置 v1（月度报表链，
  含一个被 hold 的在途写入 `w-old` 与下游 `w-down`）与 v2（用户改目标后的周报链）；
  `internal/replan/scenario.go` 用 `ScriptedGateway` 驱动“运行到在途 → 提交 revise →
  释放副作用 → 按裁决补偿并继续 v2”的完整流程。执行循环在每个步骤边界检查计划版本，
  版本切换后按新计划拓扑重启；在途副作用的结算必须命中对账裁决后才入账。

## 运行

```sh
go run ./cmd/plansvc -addr 127.0.0.1:18080 -data data -mock
```

`-mock` 会写入本地冲突样例：v1/v2 两个计划版本、一条人工锁定（含重复提交）、
  部分执行的检查点、一个已补偿回退点、一份去重快照和一条迟到旧结果证据。

一键查看实时屏障演示（服务启动后）：

```sh
curl -s -X POST http://127.0.0.1:18080/mock/scenario | python3 -m json.tool
```

返回的 `gateway_calls` 期望为
`["read-a","read-lock","w-old","read-b","w-new"]`：已完成读取各只执行一次，
旧下游 `w-down` 零派发，`w-old` 被补偿，两条迟到结果被拒为证据。

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/runs` | 创建运行与初始计划（校验 id 唯一、依赖存在、无环） |
| GET | `/runs/{id}` | 运行、当前计划、检查点、最新快照、锁与回退点 |
| POST | `/runs/{id}/run` | 按当前计划拓扑执行至完成/阻塞 |
| POST | `/runs/{id}/revise` | 提交修改后的目标与新版本计划，对账并写快照 |
| POST | `/runs/{id}/results` | 异步工具结果回传；旧版本结果仅入证据并返回 409 |
| GET | `/runs/{id}/diff?from=v1&to=v2` | 版本差异与新旧依赖边 |
| GET/POST | `/runs/{id}/locks` | 列出/添加人工锁定（同步骤幂等） |
| DELETE | `/runs/{id}/locks/{stepID}` | 解除锁定 |
| GET | `/runs/{id}/snapshots` | 快照列表 |
| GET | `/runs/{id}/snapshots/{snapID}` | 单个去重快照 JSON |
| POST | `/runs/{id}/rollbacks/{rbID}/compensate` | 授权后重试回退补偿 |
| GET | `/permissions` | 实时权限快照 |
| POST | `/permissions/grant` / `/revoke` | 授予/撤销 scope（记审计） |
| GET | `/audit` | 审计日志 |
| POST | `/mock/scenario` | 运行脚本化冲突计划屏障场景并返回追踪报告 |
| GET | `/healthz` | 健康检查 |

## 数据文件（全部 JSON、原子替换写入）

- `runs.json` / `plans.json`：运行与不可变计划版本历史；
- `checkpoints/<run-id>.json`：节点状态、事件流、副作用引用；
- `snapshots.json` 与 `snapshots/<snap-id>.json`：去重后的对账快照；
- `locks.json`、`rollbacks.json`、`sideeffects.json`：人工锁定、回退点、副作用台账；
- `evidence.json`：迟到/被取代结果等只作证据的记录；
- `permissions.json`、`audit.json`、`meta.json`：权限快照、审计、自增 id 计数。

## 测试

```sh
go test ./...
go test -race -count=3 ./...
go vet ./...
```

测试覆盖：版本 diff/影响闭包/环校验、快照去重计数与落盘、对账裁决矩阵
（保留/重读/撤销/取消/锁定冲突/权限阻塞）、完整冲突场景的并发屏障与补偿、
授权后重试补偿，以及 `httptest` 全 HTTP 链路（含 409 迟到结果与磁盘快照校验）。

## 目录

- `cmd/plansvc/main.go`：服务入口与 flags；
- `internal/replan/model.go`：领域类型；
- `internal/replan/diff.go`：版本比对、依赖图、拓扑与校验；
- `internal/replan/reconcile.go` / `snapshot.go`：对账裁决与去重快照；
- `internal/replan/engine.go` / `run.go` / `revision.go` / `actions.go`：执行循环、
  对账编排、补偿与结果准入；
- `internal/replan/store.go` / `store_collections.go` / `authz.go`：JSON 持久化与权限；
- `internal/replan/gateway.go` / `mock_plans.go` / `scenario.go`：mock 网关与冲突场景；
- `internal/replan/server.go` / `server_admin.go`：HTTP API。
