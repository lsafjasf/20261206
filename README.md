# 嵌套子代理交接检查台

这是一个只使用 Go 1.24 标准库的本地服务，用于在主任务接收嵌套子代理结果之前，检查工具版本、参数结构和租约。每次提交都会留下可审计的交接记录；兼容项与拒绝原因在 API 和交接页中并列展示。

## 运行

```bash
go run ./cmd/server
```

默认监听 `:8080`，并把状态保存到 `data/handoffs.json`。打开 <http://localhost:8080> 即可使用交接页。

```bash
go run ./cmd/server -addr :9090 -data ./tmp/handoffs.json
HANDOFF_ADDR=:8080 HANDOFF_DATA=./tmp/handoffs.json go run ./cmd/server
```

服务没有第三方依赖。状态以缩进 JSON 写入临时文件后原子替换，文件权限为 `0600`。

## 检查规则

- 工具名必须是 `subagent.result`。
- 工具版本 `2.0` 为当前版本；`1.0` 为兼容版本，必须通过显式别名映射；`0.9` 和未知版本会被拒绝。
- v1 别名包括 `result -> output`、`score -> confidence`、`trace -> trace_id`。当前版本只接受规范字段。
- 必填字段为 `output` 和 `trace_id`；`confidence` 可选且必须是 JSON 数字。字段类型错误、字段缺失、未知字段和别名冲突都会产生明确拒绝原因。
- 租约必须处于 `active`，任务与子代理归属必须匹配，租约检查点必须与提交检查点及当前检查点一致，且不得过期。
- 任何拒绝都会退回 `origin_agent_id`（缺省时为 `original-agent`）。原始参数、候选结果和旧计划不会被删除或改写。
- 只有兼容提交才能把检查点从 `N` 原子推进到 `N+1`。基于旧检查点的结果会被拒绝，不能覆盖新检查点。

## HTTP 接口

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| `GET` | `/` | 交接页；页面通过下方 JSON 接口读取数据 |
| `GET` | `/api/v1/handoffs?task_id=&limit=` | 按时间倒序列出交接记录及兼容/拒绝原因 |
| `POST` | `/api/v1/handoffs` | 校验并提交一个子代理结果 |
| `GET` | `/api/v1/checkpoints/{taskID}` | 读取当前检查点 |
| `POST` | `/api/v1/checkpoints` | 初始化检查点，版本只能单调递增 |
| `GET` | `/api/v1/mock/samples` | 读取本地多版本协议样本 |
| `GET` | `/api/v1/mock/samples/{id}` | 读取单个协议样本 |
| `POST` | `/api/v1/mock/samples/{id}/run` | 创建隔离任务并执行样本 |
| `GET` | `/api/v1/health` | 健康检查 |

提交示例：

```json
{
  "task_id": "task-001",
  "subagent_id": "nested-worker",
  "origin_agent_id": "root-agent",
  "tool": {"name": "subagent.result", "version": "1.0"},
  "lease": {
    "id": "lease-001",
    "task_id": "task-001",
    "subagent_id": "nested-worker",
    "checkpoint": 1,
    "status": "active",
    "expires_at": "2026-12-07T00:00:00Z"
  },
  "checkpoint": 1,
  "parameters": {
    "result": "candidate output",
    "trace": "trace-001",
    "score": 0.88
  },
  "candidate": {"summary": "candidate value"},
  "plan": {"summary": "old plan value"}
}
```

初始化检查点：

```bash
curl -sS -X POST http://localhost:8080/api/v1/checkpoints \
  -H 'Content-Type: application/json' \
  -d '{"task_id":"task-001","version":1,"candidate":{"summary":"committed"},"plan":{"summary":"old plan"}}'
```

提交结果：

```bash
curl -sS -X POST http://localhost:8080/api/v1/handoffs \
  -H 'Content-Type: application/json' \
  -d @submission.json
```

业务校验失败仍返回 HTTP `200`，响应中的 `handoff.status` 为 `fallback`，并包含 `compatibility`、`rejection_reasons`、`fallback_agent_id` 和未修改的 `parameters`、`candidate`、`plan`。请求 JSON 本身无效时返回 `400`。

## 本地 mock 样本

`internal/handoff/testdata/protocol_samples.json` 内置六类协议：

- `active-v2`：当前版本，正常提交。
- `compatible-v1`：旧字段别名显式映射，正常提交。
- `retired-v09`：已停用版本，拒绝并退回原代理。
- `unmappable-field`：存在无法映射的字段，拒绝且保留原始参数。
- `stale-checkpoint`：旧检查点结果，不能覆盖新检查点。
- `expired-lease`：租约过期，拒绝提交。

在交接页选择样本并点击“运行样本”，或直接调用：

```bash
curl -sS -X POST http://localhost:8080/api/v1/mock/samples/unmappable-field/run
```

每次 mock 执行使用独立任务 ID，避免样本互相污染。

## 验证

```bash
go test ./...
go test -race ./...
go vet ./...
```

测试覆盖版本兼容与字段映射、未知字段不丢参、租约过期、旧结果不覆盖新检查点、JSON 持久化重载、交接页与 mock API。
