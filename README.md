# Cache Warm-up Planner

一个仅使用 Go 1.24 标准库的缓存预热服务。它从本地 mock 读取查询访问频次和平均延迟，同时结合模型版本与预算生成预热优先级；执行批次、淘汰记录和人工/自动审计分别落盘为 JSON。

## 运行

```bash
go run ./cmd/warmd
```

默认配置：

- HTTP 监听：`:8080`
- 本地访问 mock：`mock/access.json`
- JSON 制品目录：`data/`

也可显式指定：

```bash
go run ./cmd/warmd \
  -addr 127.0.0.1:8080 \
  -mock mock/access.json \
  -data data
```

## 优先级与预算

每条 mock 查询按以下口径计算：

```text
requests_per_hour = request_count / window_hours
estimated_benefit = requests_per_hour * cacheable_ratio * avg_latency_ms / 1000
estimated_cost    = 0.1 + avg_latency_ms / 1000
value_per_cost    = estimated_benefit / estimated_cost
```

`estimated_benefit` 的单位是每小时节省的请求延迟秒数；`estimated_cost` 是归一化的预热计算秒数。候选按价值密度降序获得 `priority`。

当预算不足以覆盖全部未缓存查询时进入低预算模式，只保留价值密度处于前 25% 的高价值查询，再在预算内按优先级选择。预算充足时选择全部未缓存查询。每个查询输出都包含 `source`、`estimated_benefit`、`estimated_cost`、`value_per_cost`、`selected` 和具体 `decision`。

## 模型版本

缓存状态中的每个条目都绑定 `model_version`。执行新版本批次前，服务先使其他版本的条目失效，并写入淘汰记录；失效条目不会作为新版本的缓存命中，也不会占用新批次预算。

mock 可提供默认 `model_version`，请求中的 `model_version` 优先：

```json
{
  "window_hours": 24,
  "model_version": "model-v2",
  "records": [
    {
      "query": "go_generics_error",
      "request_count": 4800,
      "avg_latency_ms": 850,
      "cacheable_ratio": 0.95,
      "source": "search-api"
    }
  ]
}
```

读取器也兼容顶层数组、`records`/`queries`/`data`，以及 `hits`、`access_count`、`latency_ms`、`latency` 等字段别名。

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/plan?model_version=model-v2&budget=2` | 只读计划，返回排序、收益、费用和选择原因 |
| `POST` | `/api/warmup` | 执行批次并持久化 |
| `GET` | `/api/batches` | 读取执行批次 |
| `GET` | `/api/evictions` | 读取淘汰结果 |
| `GET` | `/api/cache` | 读取当前有效缓存状态 |
| `POST` | `/api/manual-decisions` | 单独记录人工决定 |
| `GET` | `/api/manual-decisions` | 读取人工决定 |
| `GET` | `/api/automatic-results` | 读取自动结果 |
| `GET` | `/api/reconcile?run_id=run-1` | 按运行编号核对人工与自动结果 |

执行请求示例：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/warmup \
  -H 'Content-Type: application/json' \
  -d '{"run_id":"run-1","model_version":"model-v2","budget":2}'
```

记录人工决定示例：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/manual-decisions \
  -H 'Content-Type: application/json' \
  -d '{
    "run_id":"run-1",
    "model_version":"model-v2",
    "budget":2,
    "selected":["go_generics_error","postgres_deadlock"],
    "note":"operator would warm the two largest queries"
  }'
```

核对示例：

```bash
curl -sS 'http://127.0.0.1:8080/api/reconcile?run_id=run-1'
```

核对结果包含 `run_id`、`status`、`matched`、`common`、`only_manual`、`only_automatic`、`difference_count`、`range_start`、`range_end` 和 `budget_delta`。`range_start`/`range_end` 是人工与自动选择并集按名称排序后，差异查询所在的首尾零基下标；`budget_delta` 为人工预算减自动预算。状态包括 `matched`、`selection_mismatch`、`budget_mismatch`、`version_mismatch`、`missing_manual`、`missing_automatic` 和 `not_found`。

## JSON 留存

服务在数据目录创建以下文件，写入使用临时文件加原子重命名：

| 文件 | 内容 |
| --- | --- |
| `batches.json` | 每次执行的批次、选中/跳过查询、预计收益与费用 |
| `evictions.json` | 模型版本变化时被淘汰的缓存条目 |
| `cache-state.json` | 当前模型版本及有效缓存条目 |
| `automatic-results.json` | 系统执行产生的自动决定 |
| `manual-decisions.json` | 人工决定，和自动结果分开存放 |
| `reconciliations.json` | 每次核对结果 |

## 验证

```bash
gofmt -w ./cmd ./internal
go vet ./...
go test ./...
```
