# 人工复核任务分派服务

基于 Go 1.24 标准库实现的 HTTP 服务。服务从本地 mock 载入复核人员、任务与工作量，按专长、当前队列负载和风险权限计算候选人。每个候选人的分数、硬性条件、分配理由和可转交对象都在 JSON 响应中逐项列出。

## 启动

```bash
go run ./cmd/reviewd -addr :8080 -mock-dir mock -data-dir data
```

可用参数：

- `-addr`：HTTP 监听地址，默认 `:8080`
- `-mock-dir`：mock 数据目录，默认 `mock`
- `-data-dir`：审计 JSON 目录，默认 `data`

示例：

```bash
curl http://127.0.0.1:8080/api/tasks/t-1001/decision
curl -X POST http://127.0.0.1:8080/api/tasks/t-1001/assign \
  -H 'Content-Type: application/json' \
  -d '{"reviewerId":"r-101","actor":"coordinator","reason":"跨境支付专长优先"}'
```

## 分配规则

硬性条件：

- 人员状态必须为 `active`
- 至少匹配一项任务专长
- `maxRisk` 不得低于任务风险等级
- 当前已锁定任务数必须小于容量

综合分总分 100 分：

- 专长覆盖 45 分：`45 × 已匹配专长数 / 任务专长数`
- 剩余负载 35 分：`35 × (1 - 当前占用率)`
- 风险权限 20 分：`20 × 风险等级序号 / 4`

同分时依次比较当前负载更低、人员编号。请求不传 `reviewerId` 时自动选择排名第一的候选人；传入时只接受满足全部硬性条件的候选人。

## HTTP 接口

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| `GET` | `/healthz` | 健康检查 |
| `GET` | `/api/reviewers` | 人员与专长、容量、风险权限 |
| `GET` | `/api/workloads` | 本地 mock 工作量及其来源元数据 |
| `GET` | `/api/tasks` | 任务列表 |
| `GET` | `/api/tasks/{id}` | 单个任务 |
| `GET` | `/api/tasks/{id}/decision` | 候选人、队列占用、分配理由、可转交对象 |
| `POST` | `/api/tasks/{id}/assign` | 锁定并分配任务 |
| `POST` | `/api/tasks/{id}/transfer` | 转交给另一位合格人员 |
| `POST` | `/api/reviewers/{id}/leave` | 标记离岗并自动重排未完成任务 |
| `GET` | `/api/archive?taskId={id}` | 查询 JSON 审计记录 |

分配请求体：

```json
{
  "reviewerId": "r-101",
  "actor": "coordinator",
  "reason": "跨境支付专长优先"
}
```

`reviewerId` 可省略。转交请求使用 `toReviewerId`；离岗请求只需 `actor` 和可选的 `reason`。

`GET /api/tasks/{id}/decision` 的关键字段：

- `queue`：待分配、排队、复核中及高危未分配任务数量
- `candidates[]`：排名、资格、命中/缺失专长、队列占用、三项分数、逐项理由和拒绝原因
- `assignmentRationale[]`：当前锁定或推荐人员的分配理由
- `transferTargets[]`：已锁定任务的合格转交对象

`candidates[].queue` 同时保留 `source`、`processingStatus`、`workloadState` 和 `sourceActiveTasks`，便于核对 mock 来源与实际队列占用。

## 并发与离岗

- 每次分配、转交、离岗操作都在同一服务互斥区内完成校验、快照、落档和提交；同一任务并发分配只会有一个请求成功，其余返回 `409 conflict`。
- 离岗人员先退出候选集合，其 `in_review` 任务逐单释放并按最新负载重新评分。有合格对象时自动重分配，否则转为 `queued`。
- 离岗操作会更新工作量记录的 `processingStatus=reprocessed` 和 `state=on_leave`，`source` 原样保留。

## JSON 留档

审计记录写入 `data/archive.json`。写入采用临时文件加原子替换，每条记录包含：

- `taskLocks[]`：锁定前、锁定后的完整任务及版本变化
- `loadSnapshot.before/after`：操作前后的逐人队列占用
- `loadSnapshot.diff`：发生变化的负载差值与前后数量
- `rationale[]`：分配、转交或重排理由
- `transferTargets[]`：操作完成时仍可转交的候选人

`assign`、`transfer`、`leave_reroute`、`reviewer_leave` 都会留档。审计写入失败时，内存中的任务和人员状态会回滚，接口返回错误。

## Mock 数据

- `mock/reviewers.json`：人员、专长、容量、最高风险权限和状态
- `mock/tasks.json`：任务专长、风险、状态、锁定版本
- `mock/workloads.json`：每人的工作量快照；`source`、`processingStatus`、`state` 为必填保留字段

## 验证

```bash
go test -race ./...
go vet ./...
```

测试覆盖候选人逐项评分、风险拒绝、分配/转交留档、离岗自动重排、mock 字段保留，以及 60 路并发抢锁仅一个成功。
