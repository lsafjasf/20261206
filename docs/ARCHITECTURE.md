# Handoff Service

Go 1.24 标准库实现的智能体任务交接服务（无第三方依赖）。当一个智能体把任务
交给另一个执行者时，草稿、附件和待审批动作随带租约的交接包整体迁移，目标、
记忆引用和检查点在交接瞬间冻结为不可变 JSON 快照。

## 关键不变量

- 单写者：交接发起后任务进入 `handing_off`，旧执行者的任何写入都被拒绝并记录
  `write.rejected` 事件；只有租约持有者在租约有效期内可写。
- 租约：每个交接包带随机令牌与到期时间，过期写入返回 `lease_expired`，可续期。
- 快照冻结：`ContextSnapshot` 复制目标/记忆/检查点的旧值，之后的在线修改不会
  回写快照；交接包独立落盘为 `handoffs/<id>.json`。
- 副作用互斥：同一 `key` 的副作用同时只允许一个会话执行，第二个会话得到
  `side_effect_in_flight`；完成后重复调用幂等重放同一结果（含进程重启）。
- 可追溯：所有状态变化追加到 `events/<task>.jsonl`，序列号在任务内单调递增。
- 失败与重复接收：mock 传输可注入交付失败，失败后可重试；重复 `accept` 幂等，
  非目标接收者返回 `wrong_receiver`。

## 目录与持久化

```
data/
  tasks/<id>.json        # 任务聚合快照（tmp 文件 + rename 原子写）
  handoffs/<id>.json     # 交接包与冻结上下文快照
  events/<id>.jsonl      # 追加式审计事件，启动时据此重建序列号
```

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/tasks` | 创建任务 |
| GET | `/tasks/{id}` | 读取任务快照 |
| GET | `/tasks/{id}/trace?receiverId=&receiverSession=` | 权限、未完成项、交接包与事件流 |
| PUT | `/tasks/{id}/drafts/{draftId}` | 受单写者保护的草稿更新 |
| POST | `/tasks/{id}/attachments` | 新增附件 |
| POST | `/tasks/{id}/approvals/{approvalId}/decide` | 审批决策 |
| POST | `/tasks/{id}/handoffs` | 发起交接并交付 |
| POST | `/handoffs/{id}/retry` | 失败交付重试 |
| POST | `/handoffs/{id}/accept` | 接收方确认（幂等） |
| POST | `/handoffs/{id}/reject` | 接收方拒绝，写权归还原主 |
| POST | `/handoffs/{id}/renew` | 续期租约 |
| POST | `/tasks/{id}/side-effects` | 执行幂等副作用 |

错误码到 HTTP 状态：`not_found`→404，`stale_executor`/`wrong_receiver`→403，
`lease_expired`→410，`*_in_flight`/`handoff_not_active`→409，`delivery_failed`→502。

## 运行与测试

```
go run ./cmd/handoffd -addr :8080 -data ./data -lease-ttl 15m
go test -race ./...
```

测试用 `FakeClock` 驱动租约过期，用 `MockTransport.FailNext/FailID` 模拟交付
失败，并通过阻塞型副作用处理器验证两个会话无法并发执行同一副作用。
