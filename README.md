# 20261206

Repository initialized for 20261206.

## deadlockctl

仅依赖 Go 1.24 标准库的租约等待图/死锁检测服务。

### 运行

- 本地场景：`go run ./cmd/mockdemo -data ./data/mock`
- HTTP 服务：`go run ./cmd/deadlockd -addr :8080 -data ./data`
- 测试：`go test ./...`（`go test -race ./...` 已通过）

### HTTP 接口

所有响应使用版本信封 `{version, kind, data|error}` 并带 `X-State-Version` 头。

- `GET /api/v1/deadlocks`：等待图分析，环、可打断节点、候选重排；有环返回 409。
- `GET /api/v1/state`、`GET /api/v1/snapshots/{version}`：当前状态与历史版本。
- `POST /api/v1/tasks`：注册任务，请求体保留 `caller`（service/instance/request_id）。
- `POST /api/v1/tasks/{id}/checkpoints`：记录检查点，`safe=false` 不可用于恢复。
- `POST /api/v1/tasks/{id}/leases`：获取租约；被占用则阻塞，形成环时返回 409 死锁报告。
- `POST /api/v1/tasks/{id}/cancel`：人工取消，释放租约并唤醒下游。
- `POST /api/v1/tasks/{id}/resume`：仅允许从安全检查点恢复。
- `POST /api/v1/tasks/{id}/complete`、`POST /api/v1/leases/{name}/release`。
- `POST /api/v1/timeouts`、`POST /api/v1/expirations`：处理等待超时与租约 TTL。
- `GET /api/v1/blocks`、`GET /api/v1/resolutions`：阻塞原因与解除记录。

### 文档

详见 `docs/ARCHITECTURE.md`。
