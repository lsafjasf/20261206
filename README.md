# 20261206

Repository initialized for 20261206.

## slideqa：幻灯片问答服务（Go 1.24，仅标准库）

基于页面版本的幻灯片证据问答服务。回答同时使用三类通道证据，所有结论都带可核验的回执，并以 JSON 快照落盘。

### 证据通道与回执

- 正文 `body`、演讲备注 `notes`、图表说明 `figure` 三个通道分别建索引，见 `internal/index`。
- 每条证据的 `SourceRef` 都带版本、稳定 `pageId`、页码 `pageNum`；图表证据额外带 `shapeId` 与图形区域 `region`。
- 讲稿缺失（JSON 中 `notes: null`）时不索引讲稿通道，也绝不根据图片臆测；无说明文字的图形不会成为证据。
- 同一页面同一 `subject` 出现不同 `object` 即判定同页多来源冲突，回执与答案均标记 `conflict`。

### 页面版本与模板重排

- `mockdata/q3-review.v1.json` 与 `q3-review.v2.json` 是同一套幻灯片的两个版本，页面与图形保持稳定 `pageId`/`shapeId`，重排后页码和区域发生变化。
- `POST /v1/relocate` 按稳定 id 把旧引用重新定位到新版本，并逐项复核：页码是否移动、讲稿文本是否变更、图形区域是否漂移、引用是否已消失。

### 回答快照与来源映射

- `POST /v1/ask` 的每次回答都会写入 `snapshots/<id>.json`（另有 `index.json` 汇总），内容包含问题、状态、答案、逐页回执、`sourceMapping`（claim → 来源）与告警。
- 回答状态：`answered`、`conflict`（同页来源矛盾）、`insufficient_evidence`（例如问题要求讲稿但讲稿缺失）。

### HTTP 接口

- `GET /healthz`：健康检查。
- `GET /v1/decks`：列出已加载的 deck 与版本。
- `POST /v1/ask`：问答并持久化快照，请求体 `{"deckId","version","question","maxPages?"}`。
- `GET /v1/snapshots` / `GET /v1/snapshots/{id}`：列出 / 读取回答快照 JSON。
- `POST /v1/relocate`：模板重排后的引用重定位与复核。

### 运行与测试

```bash
go run ./cmd/slideqa -addr=:8080 -decks=mockdata -snapshots=snapshots
go test ./...
```

### 目录结构

- `internal/deck`：版本化幻灯片模型与加载器。
- `internal/index`：三通道证据索引、分词检索、同页冲突检测。
- `internal/qa`：问答引擎、回执组装、缺讲稿阻断与答案文本生成。
- `internal/store`：JSON 快照持久化（原子写 + 索引文件）。
- `internal/relocate`：跨版本引用重定位与讲稿/图形复核。
- `internal/httpapi`：纯标准库 HTTP 层。
- `mockdata`：含冲突、缺讲稿、无说明图形、重排漂移的本地 mock。
