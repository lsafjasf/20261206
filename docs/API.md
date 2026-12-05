# Data Card API

服务仅依赖 Go 标准库。所有请求和响应均为 JSON；错误响应格式为
`{"error":{"code":"...","message":"..."}}`。

## 1. 健康检查

```bash
curl -s http://127.0.0.1:8080/healthz
```

## 2. 查看版本对照

```bash
curl -s 'http://127.0.0.1:8080/api/v1/schema-diff/orders?from=v1&to=v2' | jq
```

种子场景返回：

- `removed_fields`: `["legacy_channel"]`
- `unit_changes`: `order_amount fen -> yuan`、`delivery_duration ms -> s`
- `breaking_changes`: 字段删除和两个单位变化

## 3. 读取数据卡

```bash
curl -s http://127.0.0.1:8080/api/v1/cards/orders/versions/v1 | jq '.fields[] | select(.name=="order_amount")'
```

每个字段包含：

- `meaning`：有效字段含义；人工修订后 `manual=true` 并带修订来源。
- `sensitivity`：`public | internal | pii | financial | restricted`。
- `owner`：责任人。
- `manual_note`：人工说明，自动重算不会覆盖。
- `missing_stats`：`total/present/missing/missing_rate/computed_at/source`。
- `anomaly_distribution`：异常码、标题、严重度、数量、比率和占比。
- `quality_issues`：缺失、异常、单位变化、废弃、责任人缺失等问题。
- `sources`：schema、mock 和人工控制来源。

## 4. 逐段修订

可修订段：`meaning`、`sensitivity`、`owner`、`manual_note`。

```bash
curl -X PATCH \
  http://127.0.0.1:8080/api/v1/cards/orders/versions/v1/fields/order_amount/segments/manual_note \
  -H 'Content-Type: application/json' \
  -d '{
    "actor": "data-steward-lin",
    "value": "金额为分口径；跨系统对账前必须保留原始单位。",
    "reason": "补充人工口径",
    "source": {
      "type": "manual_review",
      "id": "REVIEW-001",
      "uri": "internal://governance/reviews/REVIEW-001"
    }
  }' | jq
```

修订成功后返回 `card` 与 `revision`。服务会：

1. 校验段名、操作人和敏感等级枚举。
2. 保存当前值、旧值、原因、操作人和来源。
3. 递增卡片 `generation` 并立即重算。
4. 原子写入 JSON 归档和控制事件。

修订敏感等级示例：

```bash
curl -X PATCH \
  http://127.0.0.1:8080/api/v1/cards/orders/versions/v1/fields/user_id/segments/sensitivity \
  -H 'Content-Type: application/json' \
  -d '{"actor":"security-wu","value":"restricted","reason":"导出链路提级"}'
```

## 5. 激活与回滚

激活 v2（字段删除/单位变更版本）：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/schemas/orders/activate \
  -H 'Content-Type: application/json' \
  -d '{"version":"v2","actor":"governance-chen","reason":"应用治理评审结果"}'
```

回滚到 v1 并强制重算旧卡：

```bash
curl -X POST http://127.0.0.1:8080/api/v1/schemas/orders/rollback \
  -H 'Content-Type: application/json' \
  -d '{"version":"v1","actor":"governance-chen","reason":"下游兼容性问题"}'
```

回滚响应中的 `card.recompute_reason` 为 `schema_rollback:v2->v1`，
`card.generation` 递增；`legacy_channel` 恢复，之前的 `manual_note` 仍在。

## 6. 手动重算

```bash
curl -X POST \
  http://127.0.0.1:8080/api/v1/cards/orders/versions/v1/rebuild \
  -H 'Content-Type: application/json' \
  -d '{"actor":"reviewer-zhao"}'
```

该接口只重算自动派生内容并追加 `card_rebuild` 事件；人工段按归档覆盖值合并。

## 7. 本地 mock 异常分布

```bash
curl -s 'http://127.0.0.1:8080/api/v1/mock-distribution/orders?version=v1' | jq '.anomaly_distribution'
```

Mock 文件：`data/mock_quality.json`。v1 共 300 个样本、283 个缺失值和
91 个异常计数；最高频异常为 `DEPRECATED_VALUE`（26 次）。v2 使用独立统计，
包含单位换算量级错误 `UNIT_SCALE_ERROR`。

## 8. 发布新结构版本

```bash
curl -X POST http://127.0.0.1:8080/api/v1/schemas/orders/versions \
  -H 'Content-Type: application/json' \
  -d @- <<'JSON'
{
  "version": "v3",
  "parent_version": "v2",
  "change_summary": "删除 coupon_code；耗时单位改为分钟",
  "change_source": {"type":"schema_change","id":"DEC-V3","recorded_at":"2026-12-06T04:00:00+08:00"},
  "actor": "governance-chen",
  "fields": [
    {"name":"order_id","meaning":"订单 ID","data_type":"string","sensitivity":"internal","owner":"林岚","required":true},
    {"name":"delivery_duration","meaning":"配送耗时，单位为分钟","data_type":"integer","unit":"min","sensitivity":"internal","owner":"赵一","required":false}
  ]
}
JSON
```

发布后立即生成 v3 数据卡；随后可调用 `/activate` 切换。

## 9. 审计历史

```bash
curl -s 'http://127.0.0.1:8080/api/v1/revisions?dataset=orders' | jq '.revisions'
curl -s http://127.0.0.1:8080/api/v1/events/orders | jq '.events'
```

## 归档文件

JSON 归档顶层结构：

```json
{
  "archive_version": 1,
  "datasets": {},
  "cards": {"orders/v1": {}},
  "overrides": {"orders/v1/order_amount/manual_note": {}},
  "segment_revisions": [],
  "control_events": [],
  "card_generations": {},
  "counter": 0
}
```

写入采用同目录临时文件、`Sync` 和 `rename`，避免进程中断留下半份 JSON。
