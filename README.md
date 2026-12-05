# 20261206

Repository initialized for 20261206.

## 安全攻击语料管理服务

Go 1.24 标准库实现：按攻击目标 + 模型版本 + 响应指纹去重，本地 mock 产出利用/拒答证据，
拒答样本自动隔离失效、撤回自动更新门禁，变更历史与证据原子持久化到 JSON。

- 设计与接口文档：`docs/USAGE.md`
- 核心领域逻辑：`internal/corpus/`
- HTTP 接口层：`internal/api/`
- 服务入口：`cmd/server/`
- 运行测试：`go test -race ./...`
