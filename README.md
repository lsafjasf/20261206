# toolplan

一个 Go 1.24 标准库实现的工具规划、审批与安全执行服务。目录中的两个工具
都声明 `docs.lookup` 能力，但权限范围、预估成本和副作用不同：

| 工具 | 版本 | 权限 | 成本 | 副作用 |
| --- | --- | --- | --- | --- |
| `docs.search` | `1.4.2` | `docs:read` | `0.35` | `read_only`，可逆 |
| `docs.reindex` | `2.1.0` | `docs:read`、`docs:write`、`index:admin` | `3.8` | `index_mutation`，不可逆 |

## 核心语义

- **规划阶段只读**：比较候选的能力重叠、缺失权限、预算、预估成本、副作用
  目标和不可逆标记；不调用任何工具。
- **可回放**：计划、候选、差异、选择理由和回放 SHA-256 写入
  `data/plans/<plan_id>.json`，`GET /api/v1/plans/{id}/replay` 原样返回。
- **审批绑定精确版本**：计划创建后处于 `pending_confirmation`；审批必须指定
  计划选中的 `tool_id` 和 `tool_version`。不可逆工具还要求
  `acknowledge_irreversible=true`。
- **执行前重新核对**：每一次执行都从本地 mock 重新读取 actor、工具版本和权限。
  不缓存计划期授权。若工具下线、版本漂移、权限被撤销或 mock 返回
  `capability_degraded`，执行立即停止并回到 `pending_confirmation`。
- **绝不自动切换工具**：失败响应固定包含 `automatic_fallback=false`。服务
  不会在失败后调用同能力但权限更强的 `docs.reindex`；旧审批失效，操作人必须
  重新确认同一版本，或创建新计划显式选择其他候选。
- **本地 mock 双重校验**：服务先核对权限，mock 在真正执行前再次核对工具
  权限与模式。降级响应、失败记录、权限快照和逐项权限检查都会落盘。

## 运行

```bash
go run ./cmd/pland -addr 127.0.0.1:8080 -data ./data -mock ./mock
```

也支持 `LISTEN_ADDR`、`DATA_DIR`、`MOCK_DIR` 环境变量。只依赖标准库。

身份通过 `X-User-ID` 请求头提供；缺省为 `alice`。本地用户目录：

- `alice`：`docs:read`
- `bob`：`docs:read`、`docs:write`、`index:admin`

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz` | 健康检查 |
| `POST` | `/api/v1/plans` | 创建只读规划并返回候选/差异 |
| `GET` | `/api/v1/plans/{id}` | 当前计划状态 |
| `GET` | `/api/v1/plans/{id}/replay` | 可回放候选、差异、选择理由 |
| `POST` | `/api/v1/plans/{id}/approve` | 记录批准或拒绝，绑定工具版本 |
| `POST` | `/api/v1/plans/{id}/execute` | 仅执行已批准工具 |
| `GET` | `/api/v1/audit` | 选择理由、版本和审批审计 |
| `GET` | `/api/v1/failures` | 执行失败、权限检查和 mock 响应 |
| `GET` | `/api/v1/mock/tools`、`/users` | 本地 mock 目录 |
| `POST` | `/api/v1/mock/tools/{id}/degrade` | 模拟能力降级 |
| `POST` | `/api/v1/mock/tools/{id}/restore` | 恢复正常模式 |
| `POST` | `/api/v1/mock/tools/{id}/mode` | 设置 `normal`/`degraded`/`unavailable` |
| `POST` | `/api/v1/mock/tools/{id}/version` | 模拟审批后的版本漂移 |
| `PUT` | `/api/v1/mock/users/{id}/permissions` | 替换用户权限，模拟撤销/恢复 |
| `POST` | `/api/v1/mock/reset` | 从 `mock/` 夹具重置运行态 |

## 示例

创建计划：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/v1/plans \
  -H 'X-User-ID: alice' -H 'Content-Type: application/json' \
  -d '{
    "goal": "look up a document without mutating the index",
    "capability": "docs.lookup",
    "budget": 2
  }'
```

响应中 `candidates` 同时展示两个工具；`comparisons[].differences` 逐项给出
`permissions`、`estimated_cost`、`irreversible`、`side_effect_scope` 和
`side_effect_targets` 的差异。默认选择 `docs.search 1.4.2`，状态为
`pending_confirmation`。

批准和执行：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/v1/plans/<plan_id>/approve \
  -H 'X-User-ID: alice' -H 'Content-Type: application/json' \
  -d '{
    "approver": "alice",
    "decision": "approved",
    "tool_id": "docs.search",
    "tool_version": "1.4.2",
    "note": "read-only lookup reviewed"
  }'

curl -sS -X POST http://127.0.0.1:8080/api/v1/plans/<plan_id>/execute \
  -H 'Content-Type: application/json' \
  -d '{"approval_id":"<approval_id>"}'
```

验证能力降级：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/v1/mock/tools/docs.search/degrade
curl -sS -i -X POST http://127.0.0.1:8080/api/v1/plans/<plan_id>/execute \
  -H 'Content-Type: application/json' -d '{}'
```

第二次调用返回 HTTP `409`，响应包含：

```json
{
  "state": "pending_confirmation",
  "automatic_fallback": false,
  "allowed_next_actions": [
    "reapprove_the_same_tool_version",
    "create_a_new_plan_to_choose_another_tool"
  ],
  "failure": {
    "code": "mock_capability_degraded",
    "tool_id": "docs.search",
    "expected_version": "1.4.2",
    "automatic_fallback": false,
    "permission_checks": [{"permission": "docs:read", "granted": true}],
    "mock_response": {"status": "capability_degraded"}
  },
  "plan": {"state": "pending_confirmation"}
}
```

不可逆工具必须显式确认：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/v1/plans \
  -H 'X-User-ID: bob' -H 'Content-Type: application/json' \
  -d '{"goal":"rebuild the index","capability":"docs.lookup","preferred_tool":"docs.reindex"}'

curl -sS -X POST http://127.0.0.1:8080/api/v1/plans/<plan_id>/approve \
  -H 'X-User-ID: bob' -H 'Content-Type: application/json' \
  -d '{
    "approver":"bob",
    "decision":"approved",
    "tool_id":"docs.reindex",
    "tool_version":"2.1.0",
    "acknowledge_irreversible":true,
    "note":"index rebuild approved"
  }'
```

## JSON 产物

所有写入均为临时文件加原子重命名，文件权限 `0600`。

| 文件 | 内容 |
| --- | --- |
| `data/plans/<id>.json` | 请求、权限快照、候选、两工具差异、选择理由、工具版本、审批历史、执行与状态历史 |
| `data/audit.json` | `plan_created`、`plan_approved`、`execution_completed`、`execution_failed` 等审计记录，含理由、版本和审批对象 |
| `data/failures.json` | 失败阶段、错误码、预期/实际版本、权限快照、逐项权限检查、mock 响应和 `automatic_fallback=false` |

## 验证

```bash
gofmt -w ./cmd ./internal
go vet ./...
go test -race ./...
```

测试覆盖：安全候选选择、成本/权限/不可逆差异、审批版本绑定、JSON 回放、
能力降级不回落、权限撤销、版本漂移、不可逆确认和重新确认后的成功执行。
