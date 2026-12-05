# 20261206

Repository initialized for 20261206.

## ocrsvc — OCR 不确定性传播服务

纯 Go 1.24 标准库实现。OCR 置信度不等于事实可信度：服务按字符、
版面块和引用段落传播不确定性，批次结果快照高亮低置信区域；人工校正
携带原图坐标与识别版本，校验通过后投递为 JSON 文件。

### 运行

```sh
go run ./cmd/ocrsvc -addr :8080 -outbox outbox
```

### 流程

1. `POST /api/batches` — 识别一批本地 mock 样本（`ambiguous` 模糊字符、
   `serial` 序列号），返回每份文档的快照并高亮低置信区域
   （`?threshold=` 可调，默认 0.8）。
2. `GET /api/documents/{id}/snapshot` — 查看单份文档快照；引用段落会
   继承被引用段落的不确定性。
3. `POST /api/documents/{id}/corrections` — 人工校正（reviewer/admin）。
   校验：识别版本须与当前一致、原图坐标须与字符框相交；通过后字符
   标记为已确认（confidence=1）。
4. `POST /api/documents/{id}/rerecognize` — 用升级版引擎（mock-v2）
   重识别，只更新受影响文字，已确认值不被覆盖。
5. `POST /api/documents/{id}/deliver` — 校验完成后投递 JSON 文件到
   outbox，含文档、校正记录与版本元数据。

### 权限（mock 头）

请求头 `X-User-Name` / `X-User-Role`（viewer、operator、reviewer、admin）：

- viewer：只读
- operator：批次识别、重识别
- reviewer：校正、投递
- admin：全部

### 版本

每次变更（识别、校正、重识别）递增 `version` 并归档快照，
`GET /api/documents/{id}/history` 可查看全部历史版本。

### 测试

```sh
go test ./...
```
