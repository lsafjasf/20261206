# 20261206

Repository initialized for 20261206.

## permsvc — 权限撤销 / 检查点 / 恢复服务（Go 1.24，仅标准库）

长任务执行模型：任务由若干节点组成（`read`/`write`，各声明所需 scope、
产出能力 `provides`、影响目标 `targets` 与依赖 `dependsOn`）。执行器在
**每个动作前**用实时权限快照重验 scope，不缓存授权。

撤销语义（用户中途撤销工具权限时）：

- 已获准的在途读取允许完成，结果正常入账；
- 未开始的写入立即取消（`cancelled`），网关不会收到派发；
- 在途写入的结果在撤销后到达一律作废（`invalidated` 事件）；
- 本地 mock 网关（`MockGateway`）每次派发前复检权限与租约，
  mock 的“成功”响应无法绕过已生效的撤销。

持久化（全部为 JSON 文件，原子写入）：

- `data/permissions.json` — 版本化权限快照 + 变更历史（含操作人）；
- `data/checkpoints/<task>.json` — 节点状态、事件流、租约列表；
- `data/audit.json` — 审计日志（grant/revoke/resume 的操作人）。

恢复语义：

- `POST /tasks/{id}/resume` 必须携带与未完成节点目标完全一致的
  `confirmTargets`，否则 409；
- 恢复时作废旧租约并签发新租约；旧租约上的迟到子任务结果一律
  失效（`invalidated`，返回 409）；
- 恢复操作的操作人写入事件流与审计日志。

### 运行与接口

```sh
go run ./cmd/permsvc -addr 127.0.0.1:8080 -data data
```

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/tasks` | 创建任务（校验依赖无环） |
| POST | `/tasks/{id}/run` | 运行至完成或阻塞 |
| POST | `/tasks/{id}/resume` | 重新确认目标并恢复 |
| POST | `/tasks/{id}/results` | 异步子任务结果回传 |
| GET | `/tasks/{id}/replay` | 可回放结果：事件流 + 被阻塞节点 + 替代路径 |
| GET | `/tasks/{id}` | 任务与检查点 |
| GET/POST | `/permissions`, `/permissions/grant`, `/permissions/revoke` | 权限快照与变更 |
| GET | `/audit` | 审计日志 |

替代路径：回放报告中，每个被阻塞/取消的节点会列出提供相同能力
（`provides`）且 scope 当前仍被允许的其他节点，以及“重新授权 +
resume”的回退路径。

### 测试

```sh
go test ./...
```
