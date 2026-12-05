# HTTP API

所有请求和响应均为 JSON。错误统一为：

```json
{
  "error": {
    "code": "unconfirmed_broad_conditions",
    "message": "3 broad condition(s) are not confirmed",
    "details": {"missing": []}
  }
}
```

| 状态 | code | 场景 |
| --- | --- | --- |
| 400 | `invalid_input` / `invalid_json` | 参数或 JSON 非法 |
| 404 | `not_found` | 计划或版本不存在 |
| 409 | `plan_exists` | 计划 ID 重复 |
| 409 | `unconfirmed_broad_conditions` | 执行前仍有未确认宽松条件 |

## 创建计划

`POST /api/v1/plans`

```json
{
  "id": "case-review",
  "name": "案件复核",
  "domain": "investigations",
  "created_by": "alice",
  "filters": [
    {"id":"tenant","field":"tenant","operator":"eq","values":["acme"]},
    {"id":"status","field":"status","operator":"eq","values":["open"]},
    {"id":"window","field":"created_at","operator":"between",
     "values":["2025-01-01","2025-12-31"]}
  ]
}
```

返回 201，包含 `plan` 元数据与 `version`（v1）。`version` 中重点字段：

```json
{
  "plan_id": "case-review",
  "version": 1,
  "filters": [],
  "filter_hash": "...",
  "estimate": {
    "method": "local_mock_full_scan",
    "estimated_recall": 105,
    "recall_ratio": 0.042,
    "cost": {"currency":"credits","total":1.71},
    "permissions": {"maximum_risk":"medium","cross_tenant":false},
    "broad_conditions": [],
    "requires_confirmation": false
  },
  "broad_conditions": [],
  "confirmations": [],
  "executable": true,
  "rollback_point": null
}
```

## 生成候选

`POST /api/v1/plans/{id}/candidates`

### 方式 A：提交完整建议条件

服务生成两个版本：`as-proposed`（原样建议）和 `scope-bounded`（重新加入
建议中删除的 tenant / department / region / classification / owner 限制）。

```json
{
  "base_version": 1,
  "created_by": "alice",
  "goal": "扩大复核覆盖",
  "proposed_filters": [
    {"id":"status","field":"status","operator":"eq","values":["open"]},
    {"id":"recent","field":"created_at","operator":"gte","values":["2025-06-01"]}
  ]
}
```

### 方式 B：提交变更

服务生成 `as-proposed` 与 `guarded`（只应用新增/收窄变更，不应用删除或弱化）。

```json
{
  "base_version": 1,
  "changes": [
    {"action":"remove","filter_id":"tenant"},
    {"action":"replace","filter_id":"window",
     "condition":{"field":"created_at","operator":"gte","values":["2025-06-01"]}}
  ]
}
```

支持 `add`、`remove`、`replace`。`replace` 未带 `id` 时沿用旧 ID。

### 方式 C：直接给出多个候选

```json
{
  "base_version": 1,
  "variants": [
    {"strategy":"strict","title":"严格","filters":[
      {"field":"tenant","operator":"eq","values":["acme"]},
      {"field":"status","operator":"eq","values":["open"]}
    ]},
    {"strategy":"wide","title":"宽松","filters":[
      {"field":"status","operator":"eq","values":["open"]},
      {"field":"created_at","operator":"gte","values":["2025-06-01"]}
    ]}
  ]
}
```

返回 `candidates` 数组；每个候选都有独立的版本号、估算、宽松条件和
`executable`。

## 版本与对比

- `GET /api/v1/plans/{id}/versions`
- `GET /api/v1/plans/{id}/versions/{n}`
- `GET /api/v1/plans/{id}/versions/{n}/preview`
- `GET /api/v1/plans/{id}/compare?left=1&right=2`
- `GET /api/v1/plans/{id}/versions/1/compare/2`

对比返回：

```json
{
  "plan_id": "case-review",
  "left": {"version":1, "estimate":{"estimated_recall":105, "cost":{"total":1.71}}},
  "right": {"version":2, "estimate":{"estimated_recall":491, "cost":{"total":4.482}}},
  "filter_changes": [
    {
      "kind": "removed",
      "filter_id": "tenant",
      "field": "tenant",
      "before": {"field":"tenant","operator":"eq","values":["acme"]},
      "broadening": true,
      "reasons": ["removing a restriction can enlarge the result set"]
    }
  ],
  "estimate_delta": {
    "recall_delta": 386,
    "recall_percent": 367.62,
    "cost_delta": 2.772,
    "added_scopes": ["tenant:any"],
    "risk_from": "medium",
    "risk_to": "high"
  },
  "broadening": true,
  "new_broad_conditions": []
}
```

## 确认宽松条件

`POST /api/v1/plans/{id}/versions/{n}/confirm`

不传 `fingerprints` 时确认该版本全部宽松条件：

```json
{
  "actor": "alice",
  "note": "已核对召回、成本、跨租户权限影响"
}
```

也可以只确认指定指纹：

```json
{
  "actor": "alice",
  "fingerprints": ["49df693e..."],
  "note": "只批准时间放宽"
}
```

确认记录写入版本 JSON：

```json
{
  "confirmations": [
    {"fingerprint":"49df...","actor":"alice","note":"...","confirmed_at":"..."}
  ]
}
```

以下情况会产生宽松条件：

- 条件显式带 `"broad": true`；
- `contains`、`prefix`、`exists`；
- `in` 含 8 个及以上值；
- `created_at` 只有单边 `gte` / `lte`；
- 相对父版本删除条件；
- 相同条件被弱化（operator 变宽、值集合扩大、范围变成单边）。

## 执行与 mock 召回

`POST /api/v1/plans/{id}/versions/{n}/execute`

`POST /api/v1/plans/{id}/versions/{n}/recall`

```json
{"limit": 1000, "include_records": false, "force_refresh": false}
```

`recall` 强制 `include_records=true`。`limit` 最大 10000。未确认的宽松条件
返回 409；预览接口不受此门禁限制。

响应：

```json
{
  "plan_id": "case-review",
  "version": 2,
  "filter_hash": "...",
  "cache_key": "...",
  "cache_hit": false,
  "dataset_version": "mock-v1-2500",
  "predicted": {"estimated_recall":491, "cost":{"total":4.482}},
  "recall": {
    "total_records": 2500,
    "total_matched": 491,
    "returned": 491,
    "truncated": false,
    "records": [],
    "failures": [
      {"record_id":"doc-00000","field":"created_at","reason":"record field created_at is malformed"}
    ]
  },
  "diff_scope": {
    "against_version": 1,
    "added_count": 426,
    "removed_count": 40,
    "added_sample": ["doc-00014"],
    "removed_sample": ["doc-00004"],
    "sample_limit": 25,
    "truncated": true
  },
  "failure_log_path": "failures.json",
  "verification": {
    "status": "attention",
    "notes": ["1 record-level failure(s); inspect failures.json"]
  }
}
```

`diff_scope` 的 count 基于完整本地 mock 扫描；样本最多 25 条。预计召回与实际
不一致、存在记录级失败、或样本截断时，`verification.status` 为 `attention`。

## 缓存绑定

`GET /api/v1/plans/{id}/versions/{n}/cache`

```json
{
  "version": 2,
  "count": 1,
  "entries": [
    {
      "plan_id": "case-review",
      "plan_version": 2,
      "filter_hash": "...",
      "dataset_version": "mock-v1-2500",
      "request_key": "...",
      "limit": 1000,
      "created_at": "..."
    }
  ]
}
```

缓存文件路径本身包含版本号；读取时还会校验 `plan_version`、`filter_hash`、
`dataset_version`、`request_key` 和 `limit`。任一不匹配都会忽略缓存并重新扫描。
`force_refresh=true` 跳过缓存。

## 选择与实验快照

`POST /api/v1/plans/{id}/versions/{n}/select`

```json
{
  "actor": "alice",
  "rationale": "召回提升 386 条，成本与已确认权限影响可接受",
  "compared_versions": [1, 2],
  "experiment_snapshot": {
    "notes": "离线抽样复核",
    "metrics": {"precision_proxy": 0.82}
  }
}
```

未提供快照字段时，服务自动补 `captured_at`、`dataset_version`、`filter_hash`
和 `metrics.estimated_recall` / `estimated_cost` / `broad_conditions`。选择理由与
快照追加到该版本 JSON，并更新计划的 `selected_version`。

## 回退

`POST /api/v1/plans/{id}/rollback`

```json
{
  "target_version": 1,
  "actor": "alice",
  "rationale": "权限复核未通过"
}
```

回退**不会删除或改写历史版本**，而是创建新版本复制目标过滤条件。新版本包含：

```json
{
  "rollback_point": {
    "target_version": 1,
    "target_file": "versions/v1.json",
    "filter_hash": "...",
    "reason": "权限复核未通过",
    "actor": "alice"
  },
  "selections": [
    {"rationale":"rollback: 权限复核未通过","chosen_version":4}
  ]
}
```

若目标过滤条件本身含固有宽松条件，新版本仍需重新确认，确认记录不会从旧版本
复制。

## mock 与失败记录

- `GET /api/v1/mock/stats`：记录总数、租户/区域/分类数、缺陷数、样本。
- `GET /api/v1/mock/records?limit=10`：查看确定性 mock 记录。
- `GET /api/v1/failures?limit=50`：查看 `failures.json` 中最近执行失败记录。

mock 数据不依赖网络。默认 2500 条记录，其中按固定规则注入 malformed
`amount` / `created_at` / `owner` 字段，用于验证失败记录链路。
