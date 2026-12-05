# 20261206

Repository initialized for 20261206.

## 重复告警复核合并服务

仅依赖 Go 1.24 标准库的服务，解决重复通知导致同一失败任务进入多个复核队列的问题。

### 核心规则

- 合并键为根请求 + 失败阶段 + 幂等键（`domain.DedupKey`），同键告警只进入一个复核案件。
- 合并后仍分别登记每个受影响任务；任一任务恢复不会自动关闭其他任务，关闭必须逐任务显式执行。
- 执行记录（`domain.ExecRecord`）可追溯，案件内证据（`domain.Evidence`）在记录间共享，恢复动作按任务独立记录。
- 通知、负责人指派、关闭结果按批次持久化为 JSON 文件，写入采用临时文件 + 原子重命名。
- 恢复动作执行前由守卫核对资源租约（存在、未过期、持租者匹配）与操作权限；拒绝原因同样写入执行记录。
- 告警来自本地 mock（`internal/mock`），包含重复告警、过期租约等场景。

### 目录结构

- `internal/domain`：告警、复核案件、任务、证据、执行记录与批次记录类型。
- `internal/merger`：并发安全的事件合并注册表。
- `internal/guard`：权限与资源租约核对。
- `internal/store`：批次 JSON 持久化与回读。
- `internal/service`：摄入、通知、指派、独立恢复与关闭的编排。
- `internal/mock`：本地重复告警数据源。
- `cmd/alertmerge`：端到端演示入口。

### 运行

```bash
go test -race ./...
go run ./cmd/alertmerge --data data/batches
```

运行后可在 `data/batches` 查看 `batch-0001.json` 等批次文件。
