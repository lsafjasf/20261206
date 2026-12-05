# 20261206

## 主张与时间线聚类服务

Go 1.24 标准库实现，不依赖第三方模块。服务把多份资料按“主体 + 事件类型 + 地点 + 规范化主张”聚类，并在每个主张内保留独立事件时间版本。

### 核心规则

- 同一份主张下的冲突证据不会被折叠，`rawText`、来源、主体、时间、结论均逐条保留。
- 不同 `eventTime` 进入不同 `timelineVersions`；时间错位只记录冲突，不强行合并时间线。
- 同名主体通过稳定 `subject.id` 区分；展示名相同但 ID 不同会形成不同主张。
- 同名不同 ID 会写入顶层 `crossClaimDiagnostics`，并在相关主张的 `diagnostics` 中保留诊断信息。
- 人工确认保存在主张的 `review` 和顶层 `reviews` 中；后续新证据进入受影响主张时，主张变为 `reopened`，旧人工结论保留并标记 `supersededAt`。
- 合并、拆分、确认和重开均写入 `operations`，`before` 保存完整旧值，`after` 保存新值。
- 每次变更原子写入 JSON 文件，避免半写入状态。

### 运行

```bash
go run ./cmd/server -addr :8080 -data data/claims.json
```

加载内置本地 mock：

```bash
curl -X POST -H 'X-Action-Reason: load local mock' \
  http://127.0.0.1:8080/api/mock/load
```

### HTTP API

- `GET /health`：健康检查。
- `GET /api/claims`：查看完整 JSON 状态，包括证据、冲突、诊断和操作历史。
- `POST /api/claims`：摄入一条资料。
- `GET /api/claims/{id}`：查看单个主张。
- `POST /api/claims/confirm`：人工确认主张。
- `POST /api/claims/merge`：人工迁移指定证据；跨事件时间版本返回 `422`，不支持无证据范围的整体强合并。
- `POST /api/claims/split`：按证据 ID 拆分主张，旧对象进入操作审计。
- `GET /api/operations`：查看合并、拆分、确认、摄入和重开审计。

### 资料摄入示例

```json
{
  "recordId": "rec-001",
  "source": "Alpha Daily",
  "subject": {
    "id": "subj-alpha-corp",
    "displayName": "华新公司"
  },
  "eventType": "service_outage",
  "location": "华东一区",
  "eventTime": "2026-12-01T01:00:00Z",
  "publishedAt": "2026-12-01T03:00:00Z",
  "claimText": "华新公司华东一区服务中断",
  "conclusion": "中断开始于 09:00 本地时间",
  "rawText": "保留资料中的完整原文，包括与其他资料冲突的表述。"
}
```

### 本地 Mock 覆盖的场景

- `mock-alpha-early` 与 `mock-beta-later`：同一主张的不同事件时间版本，并模拟采集时钟错位。
- `mock-gamma-contradiction`：相同事件时间但结论不同，保留冲突原文。
- `mock-delta-same-name`：展示名同为“华新公司”，但主体 ID 不同，不能串并。

### 测试

```bash
go test ./...
go build ./...
```
