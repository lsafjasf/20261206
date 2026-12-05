# 幂等键对账服务（idemprecon）

Go 1.24、仅标准库实现。解决“委派代理超时，但外部副作用可能已经成功”的场景：
代理不允许自行猜测结果，必须先按幂等键查询本地 mock 的对账记录，再决定重试或补偿。

## 状态模型

每条幂等键记录只有四种对外状态，状态页与 `/v1/status.json` 均按此分组：

| 状态 | 含义 | 允许的操作 |
| --- | --- | --- |
| `not_executed` | 未执行，或副作用已被补偿撤销 | 全部 |
| `executing` | 租约持有中，副作用可能在途 | 提交 / 续约 / 对账 / 补偿 |
| `success` | mock 确认副作用已生效，永不重复提交 | 读取、补偿 |
| `frozen_unknown` | mock 也无法回答（未知），**冻结一切写入** | 仅读取 |

## 核心机制

- **租约 + fencing token**：`POST /v1/leases` 获取带过期时间的租约；重新获取或续约都会
  递增 `fencingToken`。旧代理超时恢复后拿着旧 token 调用任何写入接口都会被拒绝（409），
  因此同一副作用不可能被重复提交。
- **调用参数校验**：首次提交时计算 `action + params` 的规范 JSON SHA-256 哈希并落盘；
  同一幂等键换参数提交返回 409（`ErrParamMismatch`）。
- **先对账后决策**：`POST /v1/reconcile` 先查 mock：
  - `applied` → 置 `success`，不重试；
  - `ambiguous` → 置 `frozen_unknown` 并冻结，返回 423；
  - `failed` → 调用补偿，成功后置 `not_executed` 并记录补偿结果；
  - `absent` → 未超过 3 次上限则重试，超过则补偿。
- **补偿结果校验**：只有 mock 的补偿端点确认后才写入 `compensation` 字段并改状态；
  补偿失败只追加失败记录，不伪装成功。
- **来源与失败留痕**：记录保留 `source`（agentId / requestId / 地址 / 时间）、
  追加式 `failures` 列表（含阶段、原因、来源），成功或补偿后历史也不清除。
- **JSON 原子落盘**：写临时文件 + `fsync` + `rename`，崩溃不会产生半写文件；
  变更回调失败会深拷贝回滚，错误状态（如冻结）不会被回滚逻辑误撤销。

## HTTP 接口

| 方法与路径 | 说明 |
| --- | --- |
| `POST /v1/leases` | 获取租约（冻结键返回 423） |
| `POST /v1/leases/renew` | 续约并轮换 fencing token |
| `POST /v1/effects` | 提交副作用（超时不判失败，保持 `executing`） |
| `POST /v1/reconcile` | 对账，自动决策重试 / 补偿 / 冻结 |
| `POST /v1/compensate` | 手动补偿 |
| `GET  /v1/records/{key}` | 查询单条记录 |
| `GET  /v1/status.json` | 四态分组数据（状态页数据源） |
| `GET  /status` | 四态状态页（每 5 秒自动刷新） |
| `POST /v1/mock/behavior` | 配置 mock 行为：`succeed`/`timeout`/`timeout_lost`/`fail`/`ambiguous` |
| `GET  /healthz` | 健康检查 |

错误码映射：400 参数错误、404 记录不存在、409 租约失效/参数冲突、423 未知态冻结。

## 运行

```bash
go run ./cmd/server -addr :8080 -state data/state.json
# 状态页: http://localhost:8080/status
./scripts/demo.sh            # 一键演示完整超时→对账→冻结→补偿流程
go test ./... -race          # 全部单元与端到端测试
```

## 目录结构

```
cmd/server          服务入口
internal/model      领域类型与哨兵错误
internal/store      JSON 原子持久化（含回滚）
internal/downstream 本地 mock 下游（可模拟超时/失败/歧义）
internal/service    租约、fencing、对账、补偿核心逻辑
internal/api        HTTP 接口与四态状态页
```
