# runtimeguard — 运行能力变更守卫

Go 1.24 纯标准库实现的运行环境能力守卫服务。服务在首次启动时冻结
模型、工具、资料的能力快照，后台持续把当前能力与启动快照做比较。发现
`added`、`removed`、`modified`、`delayed` 任一差异后：

- 查询接口继续保留异常项，并在计划中逐步骤标出 `needs_reconfirmation`；
- 在差异获得人工放行前，所有业务写入返回 `428 write_paused`；
- 查询、快照、批次、mock 调用记录保持只读可查；
- 差异、人工放行和旧步骤结果按不可变批次写入 `data/batches/*.json`；
- 本地 mock 可新增、修改、删除、延迟上线能力，并保留调用方、处理状态与失败记录。

## 运行

```bash
go test ./...
go run ./cmd/server -addr 127.0.0.1:8080 -data ./data -scan 2s
```

首次启动会生成 `data/mock_state.json`，默认能力为：

| 能力 ID | 类型 | 版本 |
| --- | --- | --- |
| `model/assistant` | model | `gpt-4.1-mini` |
| `tool/search` | tool | `search-1` |
| `material/handbook` | material | `2026.10` |

约定 `caller` 必填且会进入批次、失败日志或 mock 调用记录，便于审计。

## 快速验证

```bash
# 1. 建计划
curl -sS -X POST localhost:8080/api/plans -H 'Content-Type: application/json' -d '{
  "caller":"alice","name":"release",
  "steps":[
    {"id":"draft","action":"draft","required_capabilities":["model/assistant"]},
    {"id":"publish","action":"publish","required_capabilities":["model/assistant"]}
  ]}'

# 2. 执行第一步（写入成功后保存旧结果）
curl -sS -X POST localhost:8080/api/plans/plan-000001/steps/draft/execute \
  -H 'Content-Type: application/json' -d '{"caller":"alice"}'

# 3. mock 修改模型版本，触发扫描并关闭写门禁
curl -sS -X POST localhost:8080/mock/capabilities/update \
  -H 'Content-Type: application/json' -d '{
    "caller":"ops",
    "capability":{"id":"model/assistant","kind":"model","version":"gpt-5.2-mini"}
  }'

# 4. 查询：异常、待确认步骤、旧结果都仍可见
curl -sS localhost:8080/api/plans
curl -sS localhost:8080/api/changes
curl -sS localhost:8080/api/batches

# 5. 未放行时执行写入，返回 428 write_paused
curl -sS -i -X POST localhost:8080/api/plans/plan-000001/steps/publish/execute \
  -H 'Content-Type: application/json' -d '{"caller":"alice"}'

# 6. 人工放行（change id 来自 /api/changes）
curl -sS -X POST localhost:8080/api/changes/change-000001/approve \
  -H 'Content-Type: application/json' -d '{"caller":"reviewer","note":"接受升级"}'

# 7. 写入恢复，新结果记录新能力摘要
curl -sS -X POST localhost:8080/api/plans/plan-000001/steps/publish/execute \
  -H 'Content-Type: application/json' -d '{"caller":"alice"}'
```

`mock` 场景：

```bash
# 新增能力
curl -sS -X POST localhost:8080/mock/capabilities/add -H 'Content-Type: application/json' -d '{
  "caller":"ops",
  "capability":{"id":"material/catalog","kind":"material","version":"v1"}
}'

# 延迟上线（触发 delayed 差异）
curl -sS -X POST localhost:8080/mock/capabilities/delay -H 'Content-Type: application/json' -d '{
  "caller":"ops","id":"tool/search","until":"2026-12-07T00:00:00Z"
}'

# 删除能力；删除不存在的能力会留下失败调用记录
curl -sS -X POST localhost:8080/mock/capabilities/remove -H 'Content-Type: application/json' -d '{
  "caller":"ops","id":"material/handbook"
}'

# 模拟调用：立即可用返回 200，延迟能力返回 202 pending，不存在返回 404
curl -sS -X POST localhost:8080/mock/invoke -H 'Content-Type: application/json' -d '{
  "caller":"worker","capability_id":"tool/search","operation":"tool.call"
}'
curl -sS 'localhost:8080/mock/calls?caller=worker'
```

## HTTP 接口

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| `GET` | `/healthz` | 存活检查 |
| `GET` | `/api/snapshot` | 启动快照（持久化，重启不会静默接受停机期间变化） |
| `GET` | `/api/capabilities` | 基线、当前能力、全部差异、写门禁 |
| `GET` | `/api/changes` | 异常列表，含已人工放行项 |
| `POST` | `/api/changes/{id}/approve` | 人工放行 `{caller,note}` |
| `GET` | `/api/plans` | 全部计划、异常、待确认步骤摘要、写门禁 |
| `POST` | `/api/plans` | 建计划 `{caller,name,steps[]}`，受写门禁约束 |
| `GET` | `/api/plans/{id}` | 单计划完整视图，包含异常步骤与旧结果 |
| `POST` | `/api/plans/{id}/steps/{stepID}/execute` | 执行步骤 `{caller}`，受写门禁约束 |
| `GET` | `/api/batches` | 批次索引 |
| `GET` | `/api/batches/{id}` | 批次完整 JSON |
| `GET` | `/api/failures?caller=` | 被拒绝或失败的业务操作记录 |
| `POST` | `/api/scan` | 手动触发一次比较（系统动作，不解除门禁） |
| `GET` | `/mock/capabilities` | 当前本地 mock 能力 |
| `POST` | `/mock/capabilities/add` | 新增能力 |
| `POST` | `/mock/capabilities/update` | 修改能力内容 |
| `POST` | `/mock/capabilities/remove` | 删除能力 |
| `POST` | `/mock/capabilities/delay` | 设置延迟上线时间 |
| `POST` | `/mock/invoke` | 模拟调用能力 |
| `GET` | `/mock/calls?caller=&status=` | 调用记录，状态 `succeeded/pending/failed` |

## 持久化文件

```text
data/
├── state.json                 # 启动基线、活动差异、计划、下一次编号
├── mock_state.json            # 当前 mock 能力与调用记录
├── failures.json              # 被拒写入/失败步骤的审计日志
└── batches/
    ├── batch-000001.json      # capability_scan：差异 + 旧结果 + 当时的门禁
    └── batch-000002.json      # manual_approval：差异快照 + 放行人 + 恢复后的门禁
```

所有 JSON 使用“同目录临时文件 + `fsync` + `rename`”原子写入。批次文件创建
后不可覆盖；差异、人工放行和旧结果保存在同一批次文档中。被拒业务操作进入
`failures.json`，mock 的调用方、处理状态与失败进入 `mock_state.json`。

## 实现结构

```text
cmd/server/             启动、定时扫描、优雅退出
internal/domain/        能力快照、差异、计划步骤、批次等稳定类型
internal/mock/          本地能力供给、增删改/延迟、调用与失败留痕
internal/store/         原子 JSON、批次编号、状态与失败日志
internal/guard/         快照比对、步骤标红、写门禁、放行与执行
internal/httpapi/       net/http JSON 接口与错误映射
internal/jsonfile/      临时文件 + fsync + rename 的通用 JSON 读写
```

## 关键判定

- `removed` / `modified` / `delayed` 会标记所有依赖该能力的计划步骤；
  `added` 作为异常保留并关闭全局写门禁，但不会凭空把旧步骤标为失效。
- 已完成步骤保留 `result` 与能力摘要，变更时把旧结果复制进批次；
  查询仍返回该步骤，状态与 `needs_reconfirmation` 都不会被过滤。
- 放行只清除与该 `change_id` 关联的步骤标记；若存在其他未确认差异，
  写门禁继续保持关闭。
- 启动基线持久化，因此停机期间的能力增删改会在下次启动后立即暴露，
  而不是被新快照悄悄吸收。
- 定时扫描负责捕捉“延迟能力到期上线”等时间驱动差异；mock 变更接口在
  返回前主动扫描一次，使调用方无需等待轮询。
