# 20261206

Repository initialized for 20261206.

## 工具结果溯源服务（Go 1.24 标准库，零第三方依赖）

工具结果经过缓存、代理或降级链后，来源仍然可追踪。每份结果都记录工具版本、
调用参数摘要和缓存路径；查询输出默认折叠证据，可按需展开。

### 设计要点

- **完整证据链**：`origin -> proxy -> cache/fallback` 每一跳都记录 `sourceId`
  与 `version`，代理只追加跳、不覆盖来源。见 `internal/tool`。
- **缓存命中不丢来源**：缓存以信封（`Envelope`）落盘，命中时原样回放，
  保留最初的来源、版本、链与缓存路径。见 `internal/cache`、`internal/service/query.go`。
- **降级标注版本**：主工具失败或强制降级时，结果标记 `degraded`，
  同时记录降级来源实际版本（`toolVersion`）和被替换的原版本（`originalVersion`）。
- **去重 JSON 溯源**：溯源关系按 `(resultId, sourceId)` 去重、淘汰按
  `cachePath` 去重，原子写入 `lineage.json`；历史关系在淘汰后仍保留。
  见 `internal/provenance`。
- **同内容不同来源冲突样本**：本地两个 mock 来源对同一查询返回完全相同内容，
  内容 digest 相同但 `sourceId` 不同，由独立核对器验证。见 `internal/demo`。
- **可展开输出**：HTTP `POST /query` 默认返回折叠视图，
  `POST /query?expand=1` 返回完整证据。

### 目录结构

- `internal/digest`：基于 JSON 规范化的内容 SHA-256。
- `internal/tool`：工具接口、本地 mock、代理与降级工具。
- `internal/cache`：磁盘信封缓存 + 调用键索引 + LRU 淘汰。
- `internal/provenance`：去重的关系/淘汰存储与 JSON 快照。
- `internal/service`：缓存命中、降级、溯源编排。
- `internal/httpapi`：折叠/展开查询、lineage、手动淘汰端点。
- `internal/demo`：端到端场景与独立状态核对器。
- `cmd/provtrace`：`demo` / `check` / `serve` 子命令。

### 运行

```bash
go test ./...                          # 单元测试
go run ./cmd/provtrace demo .data      # 跑完整场景并独立核对当前状态
go run ./cmd/provtrace check .data     # 仅重新读取磁盘文件核对
ADDR=127.0.0.1:8080 go run ./cmd/provtrace serve .data
```

HTTP 示例：

```bash
curl -X POST localhost:8080/query -d '{"toolName":"search","params":{"q":"widget"}}'
curl -X POST 'localhost:8080/query?expand=1' -d '{"toolName":"search","params":{"q":"widget"}}'
curl localhost:8080/lineage
curl -X POST localhost:8080/cache/evict -d '{"resultId":"...","reason":"manual"}'
```

`demo` 场景覆盖：首次查询、缓存命中保源、同内容不同来源冲突、主工具失败降级、
LRU 容量淘汰；`check` 不依赖运行内存态，重新解析 `lineage.json` 与缓存目录，
校验去重、命中计数、淘汰落盘、活动缓存与存活关系一致性。
