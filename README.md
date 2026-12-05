# 向量索引扩容迁移模拟服务（UID 4-0052）

仅使用 Go 1.24 标准库实现的向量索引扩容前仿真服务。它从本地 mock 读取不同维度的向量快照，比较新旧索引的容量与路由，输出可复核的迁移批次，并模拟分片迁移、查询延迟与回退窗口。

核心保证：

- 迁移过程中任意查询只命中一个索引版本：路由表为不可变快照，通过 `atomic.Pointer` 原子发布，不存在跨版本读取或双写。
- 部分分片失败只影响该分片在新索引的落地；旧索引 `v1` 全程继续服务，已加载向量不丢失。
- 分片状态与回退点始终保留旧值（`v1`/8d 快照、容量、向量数、旧路由），再原子投递到 `data/*.json`。
- 扩容前的查询结果（迁移中、回退后）绑定来源快照：快照 id、mock 文件 SHA-256、维度、向量数、生成时间。

## 领域设定

- 逻辑分片：`shard-0` … `shard-5` 共 6 个；默认每批 2 个分片，得到 3 个迁移批次。
- 旧索引 `idx-old` / `v1`：维度 8，每分片容量 20，总容量 120；绑定快照 `snap-old-d8`（108 条向量，每分片 18，源容量使用 90%）。
- 新索引 `idx-new` / `v2`：维度 32，每分片容量 4096，总容量 24576（容量为旧索引 204.8 倍）；绑定快照 `snap-new-d32`（144 条向量）。
- 本地 mock 另含 16d（32 条）与 64d（12 条）异构快照，合计 4 个维度、296 条向量、6 条查询规格。查询维度与活动索引维度不一致时返回 `dimension_mismatch`，不会改打另一个版本。
- 可复核/可复现：mock 由固定种子生成；延迟抖动来自种子化 mulberry32；`cmd/simulate` 使用固定虚拟时钟 `2026-12-06T00:00:00Z`，同一输入下 `migration-batches.json` 等迁移制品字节一致（真实测量的 `measuredMs` 除外）。

## 目录结构

- `cmd/genmock`：按固定种子重新生成 `mock/vectors.json`。
- `cmd/indexd`：HTTP 服务，默认监听 `:8080`。
- `cmd/simulate`：一次性执行完整生命周期，写出全部 `data/*.json` 并运行自检。
- `cmd/check`：独立复核 `data/*.json` 的不变量，写出 `check-report.json`。
- `internal/vector`：维度校验余弦检索、确定性 RNG、百分位统计。
- `internal/mockdata`：多维度 mock 模型、生成、加载、快照清单与 SHA-256。
- `internal/index`：版本化分片索引与原子单版本路由。
- `internal/migrate`：批次规划/执行、失败注入、cutover、回退窗口、延迟模型、剧本与报告。
- `internal/store`：临时文件 + rename 的原子 JSON 写入。
- `internal/verify`：制品独立复核器。
- `internal/api`：HTTP 路由与 JSON 协议。
- `mock/vectors.json`：本地 mock 夹具（4 个维度快照 + 查询规格）。
- `data/`：已附带一次 canonical 仿真的全部 JSON 制品。

## 快速开始

```sh
# 生成 mock（仓库已附带生成结果，可跳过）
go run ./cmd/genmock -seed 40052

# 一键确定性仿真：写出 data/*.json，执行 16 项场景检查 + 11 项独立复核
go run ./cmd/simulate

# 仅复核已有制品
go run ./cmd/check -data data -mock mock/vectors.json

# 启动 HTTP 服务（默认 :8080）
go run ./cmd/indexd -addr :8080 -mock mock/vectors.json -data data
```

本机另有 Go 1.24.4（`/home/hj/go124/go/bin/go`）；使用系统 Go 1.27 构建同样通过，模块声明 `go 1.24.0`，且零第三方依赖。

## 仿真剧本

`cmd/simulate` 与 `POST /api/simulation/lifecycle` 执行同一套确定性剧本：

1. 加载 mock，比较新旧索引容量/维度/路由，写 `index-comparison.json`。
2. 规划批次 `batch-1=[shard-0,shard-1]`、`batch-2=[shard-2,shard-3]`、`batch-3=[shard-4,shard-5]`；每批携带可从 mock 重算的 SHA-256 校验和，并为每个分片创建保留旧值的回退点。
3. 首次执行注入 `shard-2` 传输失败：`batch-2` 为 failed，`shard-2` 为 failed，其余 5 分片迁入暂存的 v2；路由仍为 `v1`。
4. 迁移中 8d 查询命中 v1 并绑定旧快照；32d/16d/64d 查询以 `dimension_mismatch` 被拒，证明无跨版本命中。
5. 存在失败分片时 cutover 返回 `409 migration_not_complete`。
6. `retry` 仅重跑失败批次且不再注入失败：`shard-2` 成功，6/6 分片迁移完成。
7. cutover 原子发布 v2 路由并打开 1800s 回退窗口；32d 查询命中 v2 并绑定新快照；8d 查询被拒。
8. 窗口内 rollback 用回退点旧值把路由原子切回 v1，分片状态变为 `restored`，窗口置 `used`。
9. 回退后 8d 查询重新绑定旧快照；重复回退返回 `409 already_rolled_back`。
10. 汇总三阶段延迟百分位，写出 `migration-report.json`（含 16 项检查与制品哈希清单）；`cmd/check` 独立重算校验和、快照哈希与绑定关系。

回退窗口过期路径由 `internal/migrate/flow_test.go` 的 `TestRollbackWindowExpiryRejectsLateRollback` 覆盖（30s 窗口 + 虚拟时钟前进 31s）。

## HTTP API

错误响应统一为 `{"error":{"code":"...","message":"...","status":409}}`；查询接口直接返回 `QueryResult`，并以 HTTP 状态表达结果（成功 200；维度不匹配 400）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 服务健康、当前活动版本与阶段 |
| GET | `/` | 服务说明与端点清单 |
| POST | `/api/mock/load` | 重新读取本地 mock，返回文件清单与维度库存 |
| GET | `/api/index/compare` | 新旧索引容量、维度、容量增量与路由对比 |
| GET | `/api/index/{old\|new\|v1\|v2}` | 单个索引的容量/分片/快照视图 |
| POST | `/api/migration/plan` | 生成批次计划与回退点；body 可含 `batchSize`、`failShards`、`windowSeconds`、`seed`、`runId` |
| POST | `/api/migration/run` | 执行当前计划（按 `failShards` 注入失败） |
| POST | `/api/migration/retry` | 重跑失败批次/分片（清除注入） |
| POST | `/api/migration/cutover` | 全部成功后原子切换 v1→v2 并打开回退窗口 |
| POST | `/api/migration/rollback` | 窗口内用保留旧值回退 v2→v1 |
| POST | `/api/migration/reset` | 回到基线 v1 状态并重写基线制品 |
| GET | `/api/migration/state` | 运行状态、路由表、分片状态、回退窗口与回退点 |
| POST | `/api/query` | 单次查询；body 用 `queryId`（mock 查询）或 `values`，可带 `topK`、`repetitions`、`seed` |
| POST | `/api/query/workload` | 运行 mock 查询负载并聚合延迟百分位，写延迟制品 |
| POST | `/api/simulation/lifecycle` | 一键执行完整剧本并返回 `ScenarioReport`（默认注入 `shard-2` 失败） |
| GET | `/api/artifacts` | 列出 `data/` 中 JSON 制品的字节数与 SHA-256 |
| GET | `/artifacts/{name}.json` | 直接静态读取已投递的 JSON 文件 |

### 调用示例

```sh
# 一键剧本（等价于 cmd/simulate，但走 HTTP，时间为墙钟）
curl -s -X POST http://127.0.0.1:8080/api/simulation/lifecycle \
  -H 'Content-Type: application/json' -d '{"repetitions":20}' | jq '.ok, [.checks[]|select(.ok==false)]'

# 手工分步：带失败的计划 -> 执行 -> 观察旧索引查询 -> 守卫 cutover -> 重试 -> 切换 -> 回退
curl -s -X POST localhost:8080/api/migration/plan -d '{"batchSize":2,"failShards":["shard-2"]}'
curl -s -X POST localhost:8080/api/migration/run
curl -s -X POST localhost:8080/api/query -d '{"queryId":"q-old-d8-01","topK":3}'
curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:8080/api/migration/cutover   # 409
curl -s -X POST localhost:8080/api/migration/retry
curl -s -X POST localhost:8080/api/migration/cutover -d '{"reason":"drill"}'
curl -s -X POST localhost:8080/api/query -d '{"queryId":"q-new-d32-01"}'
curl -s -X POST localhost:8080/api/migration/rollback -d '{"reason":"drill"}'
```

`POST /api/query` 的成功结果关键字段：`activeVersion`（唯一命中版本）、`phase`、`matches[]`（含 `id/shard/score/rank`）、`latency`（确定性模拟样本 + 真实检索耗时与 p50/p95/p99）、`sourceSnapshot`（`id/fileSha256/dim/vectorCount`）与 `snapshotBound=true`。

## JSON 制品（`data/`）

| 文件 | 内容 |
| --- | --- |
| `index-comparison.json` | 新旧索引容量/维度/分片使用率、`capacityDelta`、路由表、mock 维度库存与结论 |
| `migration-plan.json` | 批次划分、每批分片、计划向量数、批次 SHA-256、快照绑定、失败注入清单 |
| `migration-batches.json` | 批次状态、尝试日志、每分片结果（读取数/校验和/模拟延迟/错误码）、聚合计数 |
| `shard-states.json` | 6 个分片当前状态、活动版本、尝试次数，以及不可变的 `old` 旧值块 |
| `rollback-points.json` | 6 个回退点（保留 v1 旧值与新旧快照绑定）+ 回退窗口（开启/截止/回退时间/状态） |
| `query-results.json` | 剧本中各阶段成功查询与维度拒绝记录，全部绑定来源快照 |
| `query-latency.json` | 按 `migrating(v1)/cutover_window(v2)/rolled_back(v1)` 分组的延迟统计 |
| `migration-report.json` | 剧本时间线、16 项不变量检查、最终状态与制品文件哈希清单 |
| `check-report.json` | `cmd/check`/`cmd/simulate` 独立复核的 11 项检查 |

所有写入均为“同目录临时文件 + `fsync` + `rename`”的原子替换，读者不会看到半写 JSON。

## 测试与校验

```sh
go test -count=1 ./...          # 全部单元/HTTP/复核测试
go test -race -count=1 ./...    # 含并发读与原子路由的竞态检测
go vet ./... && gofmt -l .
go run ./cmd/simulate && go run ./cmd/check
```

测试覆盖：余弦检索与维度错误、确定性 RNG/百分位、mock 校验与夹具哈希、索引排名与分片容量、原子路由、完整生命周期制品、部分失败隔离、cutover 守卫、重试恢复、窗口过期拒绝回退、重复回退守卫、快照绑定、HTTP 全流程与独立 verifier。

## 设计说明

- 服务是“控制面 + 仿真数据面”：索引检索是真实的标准库余弦 TopK（对 mock 向量实际计算），迁移传输与查询延迟使用种子化模型模拟，避免等待并保证可复现；`latency.measuredSamplesMs` 同时记录真实检索墙钟。
- 路由切换只改一个 `atomic.Pointer[RouteTable]`；查询在一次调用内读取一次表并只使用对应索引，因此迁移期间不可能同时命中两个版本。
- 新索引在批次成功时才 `LoadShard` 落地向量；失败分片不落地、旧索引不受影响；回退所需的全部旧值在规划阶段冻结进 `ShardState.Old` 与 `RollbackPoint.Old`，后续状态更新只改当前字段，不改旧值块。
- 本仓库不依赖任何第三方模块，`go.mod` 仅声明 `go 1.24.0`。
