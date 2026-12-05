# 20261206

Repository initialized for 20261206.

## 术语映射版本服务（Go 1.24 标准库）

按语言对与领域维护术语映射版本，支持低置信隔离、带审计的首选译法锁定、
冲突污染标记、影响段落与回退点 JSON 留档、增量查询重跑、本地区域差异
mock 以及回滚后的召回重标记。

- 设计与接口说明：`docs/API.md`
- 服务入口：`cmd/server/main.go`
- 运行：`go run ./cmd/server -addr :8080 -data ./data`
- 测试：`go test -race ./...`
