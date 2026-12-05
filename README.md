# rewriteguard — 查询改写来源守卫

Go 1.24 纯标准库实现的查询改写治理服务。它从本地 mock 读取歧义问法，
为原问句冻结不可变查询快照，再为每个改写版本保留独立过滤约束、范围变化
标记与否定条件。受控查询接口只按来源并列返回召回结果；否定词或否定过滤
丢失时整条链路在召回前停止。改写版本、人工选择与失效原因经过整份归档
校验后，原子写入 JSON 文件。

## 核心不变量

- **原问句不可变**：快照保存原文、语言、mock 来源、歧义说明、否定项和
  原始过滤约束；所有改写都引用同一个 `snapshot_id` 与 `snapshot_digest`。
- **改写自带约束**：每个 `RewriteVariant.constraints` 都是显式列表，不能
  依赖原问句或其他改写隐式补全。范围放宽必须标 `scope_broadened=true`，
  并在约束中写出新增范围。
- **否定必须同时存在于文本和过滤器**：任一否定标记词或否定目标从改写
  文本消失，或 `not_contains` 约束被删除，都会产生 `negation_lost`，
  快照状态变为 `stopped`，召回接口返回 `409 execution_stopped`。
- **结果绝不合并成无来源列表**：查询响应只有 `results_by_source`，每项
  结果仍带 `source_id`；顶层不存在 `results` 数组。
- **先校验后留档**：归档写入前整体交叉校验改写版本唯一性、快照共享、
  人工选择是否指向有效版本、失效原因是否与无效改写一一对应。
- **本地 mock**：内置中英文歧义问法，覆盖范围歧义与否定歧义；服务不访问
  外部模型或网络。

## 运行

```bash
go test ./...
go test -race ./...
go vet ./...
go run ./cmd/server -addr 127.0.0.1:8080 -data ./data
```

生成可审阅的归档证据：

```bash
go run ./cmd/demo -out ./artifacts
```

不传 `-data` 时演示使用临时数据目录，避免污染服务数据；传入 `-data` 可
保留中间快照与召回文件。

`artifacts/rewrite-archive.json` 是完整归档；`artifacts/demo-report.json`
汇总三组问法、召回来源数与停止原因。

## 快速验证

### 1. 查看本地 mock 歧义问法

```bash
curl -sS localhost:8080/mock/queries
```

内置问法：

| mock id | 歧义 |
| --- | --- |
| `amb-scope-phone` | 手机单品 vs. 数码产品范围 |
| `amb-neg-nuts` | 不含坚果的零食 vs. 全部零食 |
| `amb-neg-laptop` | 无数码小键盘笔记本 vs. 任意笔记本 |
| `amb-neg-headphone` | 非入耳式降噪耳机 vs. 任意降噪耳机 |

### 2. 从 mock 创建快照与版本化改写

```bash
curl -sS -X POST localhost:8080/api/snapshots \
  -H 'Content-Type: application/json' \
  -d '{"mock_id":"amb-scope-phone"}'
```

返回 `snapshot`、`rewrites`、`status` 与 `validation.checks`。每个改写带
`version`、`strategy`、`constraints`、`scope_broadened` 和
`negation_changed`。范围放宽版本会同时保留原始 `phone` 与新增
`digital`，而不是只留下一个无来源的宽泛列表。

### 3. 受控查询：按来源并列

```bash
curl -sS -X POST localhost:8080/api/snapshots/<snapshot_id>/query \
  -H 'Content-Type: application/json' \
  -d '{"sources":["rw-01-synonym_expand","rw-02-scope_widen"],"limit":20}'
```

响应结构：

```json
{
  "snapshot_id": "snap-...",
  "snapshot_digest": "...",
  "original_text": "推荐几款学生党用的手机，预算两千以内",
  "merge_mode": "per_source",
  "source_count": 3,
  "results_by_source": [
    {"source_id": "original", "source_text": "...", "results": []},
    {"source_id": "rw-01-synonym_expand", "rewrite_version": 1, "source_text": "...", "results": []},
    {"source_id": "rw-02-scope_widen", "rewrite_version": 2, "source_text": "...", "results": []}
  ]
}
```

原问句始终与所选改写并列出现；每个来源保留自己的约束、版本和召回结果。
`sources` 为空表示原问句加全部有效改写。每个 `results` 项还带
`source_id`，即使序列化后单独流转也不会失去来源；`source_text` 则保留
该来源实际使用的原问句或改写文本。

### 4. 否定丢失时停止

```bash
curl -sS -X POST localhost:8080/api/snapshots \
  -H 'Content-Type: application/json' \
  -d '{"mock_id":"amb-neg-nuts"}'
```

`rw-03-negation_relax` 会故意删除“不含坚果”，校验结果包含：

```json
{
  "code": "negation_lost",
  "missing_tokens": ["不含"],
  "missing_targets": ["坚果"],
  "reason": "rewrite \"rw-03-negation_relax\" lost negation condition(s): ...; pipeline stopped before recall"
}
```

该快照状态为 `stopped`。再调用查询接口会得到 `409`，且不会写出任何召回
结果文件。

### 5. 人工选择并归档

```bash
curl -sS -X POST localhost:8080/api/snapshots/<snapshot_id>/selections \
  -H 'Content-Type: application/json' \
  -d '{
    "rewrite_id":"rw-02-scope_widen",
    "operator":"reviewer",
    "rationale":"范围放宽，但全部原始过滤与否定约束仍显式保留"
  }'
```

选择只能指向同一快照中的 `valid` 版本；每个快照最多一条人工选择。停止
快照拒绝选择。写入前会重新校验整份归档。

```bash
curl -sS localhost:8080/api/archive
curl -sS localhost:8080/api/archive/verify
```

`/api/archive/verify` 从磁盘重新加载 JSON，并核对改写版本唯一性、原问句
指纹、快照摘要、选择版本状态，以及失效原因与无效改写的一一对应关系。

## HTTP 接口

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| `GET` | `/healthz` | 存活检查 |
| `GET` | `/mock/queries` | 本地 mock 歧义问法 |
| `GET` | `/mock/queries/{id}` | 单条 mock 问法 |
| `GET` | `/api/snapshots` | 全部快照 |
| `POST` | `/api/snapshots` | 按 `mock_id` 创建快照、改写并校验归档 |
| `GET` | `/api/snapshots/{id}` | 快照 + 归档记录 + 已有召回 + 选择 |
| `POST` | `/api/snapshots/{id}/query` | 执行受控召回，按来源并列返回 |
| `GET` | `/api/snapshots/{id}/query` | 读取已执行的分组召回 |
| `POST` | `/api/snapshots/{id}/selections` | 归档人工选择 |
| `POST` | `/api/query` | 等价查询入口，body 带 `snapshot_id` |
| `GET` | `/api/query/{id}` | 读取分组召回 |
| `GET` | `/api/archive` | 完整 rewrite archive |
| `GET` | `/api/archive/verify` | 从磁盘回读并整体校验 |

`POST /api/snapshots` 对否定丢失问法仍返回 `201`，因为记录本身有效且已
归档；真正的执行阻断发生在查询接口，返回 `409 execution_stopped` 并携带
全部失效原因。

## JSON 持久化

```text
data/
├── rewrite-archive.json       # 改写版本 + 人工选择 + 失效原因
├── snapshots/<snapshot_id>.json
└── recalls/<snapshot_id>.json
```

归档字段与不变量：

| 字段 | 说明 |
| --- | --- |
| `rewrite_records[].original` | 原问句、否定项与原始过滤约束 |
| `rewrite_records[].snapshot_digest` | 原问句与过滤条件的 SHA-256 |
| `rewrite_records[].rewrites[].version` | 快照内唯一递增版本 |
| `rewrite_records[].rewrites[].constraints` | 每个版本自己的显式过滤约束 |
| `rewrite_records[].rewrites[].invalidation` | 无效版本的失效原因 |
| `selections[]` | 人工选择、操作人、理由与校验结果 |
| `invalidations[]` | 从无效改写汇总的失效原因 |

所有写入使用“同目录临时文件 + `fsync` + `rename`”；归档在任何一次写入
前都会重新校验整份文档。停止快照的召回文件不会被创建。

## 实现结构

```text
cmd/server/              HTTP 服务入口
cmd/demo/                端到端演示与归档产物生成
internal/domain/         快照、改写、约束、召回、归档稳定类型与摘要
internal/mock/           本地歧义问法
internal/rewrite/        改写生成与否定/约束守卫
internal/recall/         按来源分组的确定性本地召回
internal/archive/        整份归档交叉校验
internal/service/        创建、查询、人工选择、归档编排
internal/httpapi/        net/http JSON 路由与错误映射
internal/store/          原子 JSON 读写
```

## 关键判定

- 范围放宽只改变 `category` 约束的显式值并置 `scope_broadened=true`；
  预算、否定和其他原始过滤值仍必须存在。
- 否定检查同时看文本标记词、否定目标与 `not_contains` 约束；只保留字样
  但删除约束同样判为 `negation_lost`。
- 只有 `valid` 改写参与召回；`invalid` 改写和失效原因始终留在快照与归档
  中，不会从查询视图静默消失。
- 召回结果按 `original` 与每个改写独立执行；原问句永远保留在自己的来源
  组中，不与其他改写混排。
- 人工选择在写入前校验：同快照、版本有效、标签一致、操作人与理由非空。
- 归档回读校验覆盖策略、版本、选择与失效原因四类交叉引用，失败则不写盘。
