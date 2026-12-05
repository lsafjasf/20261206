# 检索计划控制服务

仅依赖 Go 1.24 标准库的本地服务。分析员修改检索条件后，可以先得到多个候选
计划，以及每个版本的召回规模、成本、权限影响；只有显式确认过的宽松条件才能
执行。所有版本、选择理由、实验快照、回退点都以 JSON 文件留档。

```bash
go run ./cmd/retrievald -addr :8080 -data ./data
# 浏览器打开 http://localhost:8080
```

可用 flag / 环境变量：

| flag | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-addr` | `RETRIEVAL_ADDR` | `:8080` | HTTP 监听地址 |
| `-data` | `RETRIEVAL_DATA` | `./data` | JSON 状态目录 |
| `-mock-size` | `RETRIEVAL_MOCK_SIZE` | `2500` | 确定性本地 mock 记录数 |

## 核心行为

- **候选生成**：从某个基础版本提交 `proposed_filters` 时生成
  `as-proposed` 与 `scope-bounded` 两个候选；提交 `changes` 时生成
  `as-proposed` 与 `guarded`；也可以直接提交多个 `variants`。
- **估算**：对本地 mock 做完整扫描，得到预计召回数、召回占比、credits 成本，
  以及所需的数据 scope、最大权限风险、是否跨租户。
- **宽松条件闸门**：`contains` / `prefix` / `exists`、多值 `in`、单边时间界、
  显式 `broad`、相对父版本删除或弱化的过滤条件都会生成稳定指纹。执行和
  mock 召回要求该版本内每个指纹都有确认记录；否则返回 409。
- **版本对比**：按过滤条件逐项列出 added / removed / changed，并比较预计召回、
  成本、scope 和权限风险。
- **版本缓存**：缓存文件按 `plan_id + version + filter_hash + dataset_version + limit + include_records`
  绑定。读取时再次校验这些字段，不匹配则忽略。
- **选择留档**：选择理由、对比版本、估算快照、实验快照都写入该版本 JSON。
- **回退留档**：回退不会改写旧版本，而是创建新版本，并在新版本中记录目标版本、
  目标文件、过滤哈希和回退理由。
- **mock 核验**：实际召回会核对预计值、与父版本的差异范围（full counts +
  小样本）、记录级失败，并把失败追加到 `failures.json`。

## 数据布局

```text
data/
  plans/<plan-id>/plan.json                  # 元数据、最新/已选版本
  plans/<plan-id>/versions/vN.json           # 不可变过滤条件 + 留档
  plans/<plan-id>/cache/vN-<key>.json        # 绑定版本与过滤哈希的召回缓存
  failures.json                              # 最近 500 次执行失败记录
```

JSON 使用缩进编码，先写同目录临时文件再原子 rename；文件权限 `0600`，目录
`0700`。计划 ID 会校验，不能逃逸数据目录。

版本 JSON 的主要字段：

```json
{
  "plan_id": "case-review",
  "version": 2,
  "parent_version": 1,
  "filters": [],
  "filter_hash": "...",
  "estimate": {"estimated_recall": 491, "cost": {}, "permissions": {}},
  "broad_conditions": [],
  "confirmations": [],
  "selections": [],
  "experiments": [],
  "rollback_point": {"target_version": 1, "target_file": "versions/v1.json"}
}
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/` | 本地控制台 |
| `GET` | `/healthz` | 健康检查 |
| `POST` | `/api/v1/plans` | 创建初始计划与 v1 |
| `GET` | `/api/v1/plans` | 计划列表 |
| `GET` | `/api/v1/plans/{id}` | 计划元数据 |
| `POST` | `/api/v1/plans/{id}/candidates` | 生成多个候选版本 |
| `GET` | `/api/v1/plans/{id}/versions` | 版本列表及可执行状态 |
| `GET` | `/api/v1/plans/{id}/versions/{n}` | 单版本快照 |
| `GET` | `/api/v1/plans/{id}/compare?left=&right=` | 对比过滤条件与预计结果 |
| `POST` | `/api/v1/plans/{id}/versions/{n}/confirm` | 确认该版本的宽松条件 |
| `POST` | `/api/v1/plans/{id}/versions/{n}/select` | 记录选择理由与实验快照 |
| `POST` | `/api/v1/plans/{id}/versions/{n}/execute` | 受门禁保护的执行 |
| `POST` | `/api/v1/plans/{id}/versions/{n}/recall` | 大范围 mock 召回（同上，含记录） |
| `GET` | `/api/v1/plans/{id}/versions/{n}/cache` | 查看版本缓存元数据 |
| `POST` | `/api/v1/plans/{id}/rollback` | 创建带回退点的新版本 |
| `GET` | `/api/v1/mock/stats` | mock 数据统计 |
| `GET` | `/api/v1/mock/records?limit=` | 查看 mock 记录 |
| `GET` | `/api/v1/failures?limit=` | 查看持久化失败记录 |

完整请求/响应示例见 [`docs/API.md`](docs/API.md)。

## 快速工作流

```bash
# 1. 创建计划
curl -sX POST localhost:8080/api/v1/plans -H 'Content-Type: application/json' -d '{
  "id":"case-review","name":"案件复核","created_by":"alice",
  "filters":[
    {"id":"tenant","field":"tenant","operator":"eq","values":["acme"]},
    {"id":"status","field":"status","operator":"eq","values":["open"]},
    {"id":"window","field":"created_at","operator":"between","values":["2025-01-01","2025-12-31"]}
  ]
}'

# 2. 从 v1 生成两个更宽松的候选
curl -sX POST localhost:8080/api/v1/plans/case-review/candidates \
  -H 'Content-Type: application/json' -d '{
  "base_version":1,"created_by":"alice","goal":"扩大复核覆盖",
  "proposed_filters":[
    {"id":"status","field":"status","operator":"eq","values":["open"]},
    {"id":"recent","field":"created_at","operator":"gte","values":["2025-06-01"]}
  ]
}'

# 3. 未确认时执行会被 409 拦截；确认后执行
curl -sX POST localhost:8080/api/v1/plans/case-review/versions/2/confirm \
  -H 'Content-Type: application/json' \
  -d '{"actor":"alice","note":"已核对召回、成本与跨租户影响"}'
curl -sX POST localhost:8080/api/v1/plans/case-review/versions/2/recall \
  -H 'Content-Type: application/json' -d '{"limit":1000}'
```

## 过滤条件

支持的字段：`id`、`tenant`、`department`、`region`、`classification`、`status`、
`owner`、`created_at`、`amount`、`tags`、`channel`、`summary`。

支持的 operator：`eq`、`in`、`contains`、`prefix`、`gte`、`lte`、`between`、
`exists`。常见别名（如 `=`、`one_of`、`since`）会规范化；未知字段或 operator
返回 400。

## 成本与权限估算

```text
cost = 1.0 credits + estimated_recall * 0.002
     + permission_premium(medium=0.5, high=1.5)
```

字段映射到 scope，例如 `tenant:read`、`records:read`、`identity:read`、
`finance:read`、`content:read`。读取 owner / amount / summary、confidential /
restricted 数据或存在宽松条件时会提高风险；没有租户条件会标记
`tenant:any` 跨租户影响。

## 测试

```bash
go test -race ./...
```

测试覆盖条件语义、宽松判定、JSON 原子存储、候选/确认/执行、版本缓存隔离、
回退留档、mock 失败记录和 HTTP 409 门禁。
