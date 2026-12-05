# 20261206

Repository initialized for 20261206.

## docindex

Go 1.24 标准库实现的文档索引服务。导入顺序与章节依赖冲突时，索引拒绝
错误位置：章节进入暂留区并记录待修正链路，绝不回滚已解析内容。

### 运行

```sh
go run ./cmd/docserver -addr :8080 -data data
```

### 接口（响应均含 `source` 字段）

- `POST /api/import` 从 mock 源导入乱序目录；部分文件失败不影响已解析章节
- `POST /api/import/resume` 断点恢复，只补缺失章节，已有内容跳过
- `GET /api/index` 当前索引（位置、目录版本、处理状态）
- `GET /api/issues` 暂留章节及待修正链路（含传递依赖展开）
- `POST /api/order` 人工排序（校验引用方向，记录到 `data/manual_order.json`）
- `POST /api/snapshots` / `GET /api/snapshots` 索引快照（`data/snapshots/`）
- `POST /api/chapters/{id}/rechunk` 重切；失败时保留原分块与坐标

### 校验规则

- 目录版本：旧版本目录的章节不得进入索引
- 引用方向：只允许向后引用，禁止自引用与向前引用
- 缺失章节：依赖未就绪时暂留，依赖到达后自动重试

### 测试

```sh
go test ./...
```
