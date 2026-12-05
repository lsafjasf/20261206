# 20261206 · 智能体附件去重与清理服务

仅使用 Go 1.24 标准库实现的附件上传、重试对账、重复副本展示、引用安全删除与清理服务。
智能体重试可能让同一附件产生多份副本；服务用 `(内容哈希, 任务版本, 上传者)` 生成稳定逻辑标识，
把每次重试保留为独立副本和运行证据，并在清理时保护仍被运行中任务使用的来源。

## 核心不变量

- **稳定标识收敛**：`StableKey = sha256:<content>|<taskVersion>|<uploader>`，
  `AttachmentID = att_ + sha256("attachsvc:attachment-v1\x00"+StableKey)[:24]`。
  同一三元组的任意次重试都返回同一个 `attachment_id`；任一维度变化都会得到不同 ID。
- **副本与逻辑附件分离**：每次上传登记一条 `Copy`（`cpy-000001` 风格），多个副本共享一个
  `Attachment` 和同一个内容寻址 blob；副本记录保留尝试序号、状态、回执、来源和证据事件。
- **延迟 mock 不丢来源**：本地 HTTP mock 可注入延迟；客户端超时后 mock 仍可完成并保存迟到回执，
  `ReconcileLateReceipt` 用 `request_id=copy_id` 找回回执，补全版本、`processing` 状态和来源。
- **删除不破坏其他引用**：删除副本只移除该副本记录并减少 blob 引用计数；内容文件按 SHA-256
  存放，只要还有其他副本引用就不会删除。删除规范副本时会自动提升最早确认成功的其他副本。
- **运行中任务保护**：清理时若副本所属任务或任务引用仍为 `running`，非规范副本标记为
  `skipped` 并记录 `protected_by`；任务完成后再次清理才删除冗余副本。
- **证据落盘**：上传记录、回传记录、清理结果、任务和状态均原子写入 JSON；demo 还导出到
  `artifacts/`，并生成带逐项 `pass` 断言的 `demo-report.json`。

## 目录结构

```text
cmd/attachsvc/main.go          # demo / serve / mock / check CLI
internal/attach/identity.go    # 内容哈希与稳定 ID
internal/attach/types.go       # 领域模型和 JSON 契约
internal/attach/store.go       # JSON 快照、原子写、blob 存储
internal/attach/repository.go  # 记录读写与引用计数
internal/attach/mock.go        # 延迟上传 mock gateway 与 HTTP uploader
internal/attach/upload.go      # 重试上传、超时、迟到回执对账
internal/attach/canonical.go   # 规范副本选择和重复关系
internal/attach/callback.go    # 带运行证据的重复项/保留来源回传
internal/attach/cleanup.go    # 单副本删除与批量去重清理
internal/attach/http.go        # HTTP 路由、错误码和查询
internal/attach/http_upload.go # JSON/base64 与 multipart 上传、下载
internal/attach/demo.go        # 端到端场景和 21 项核对
internal/attach/check.go       # 重启后的独立磁盘不变量核对
```

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz` | 健康检查 |
| `GET` | `/v1/state` | 任务、附件、副本、回调、清理和 blob 引用计数 |
| `POST` | `/v1/tasks` | 创建运行中任务 |
| `GET` | `/v1/tasks` | 列出任务 |
| `GET` | `/v1/tasks/{id}` | 读取任务 |
| `POST` | `/v1/tasks/{id}/status` | 更新为 `running`/`completed`/`canceled` |
| `POST` | `/v1/tasks/{id}/refs` | 显式建立任务到附件/副本的引用 |
| `POST` | `/v1/attachments` | JSON `content_base64` 或 `multipart/form-data` 上传 |
| `GET` | `/v1/attachments` | 列出稳定附件 |
| `GET` | `/v1/attachments/{id}` | 附件、全部副本和相关回传 |
| `GET` | `/v1/attachments/{id}/content` | 读取规范副本内容，带哈希响应头 |
| `GET` | `/v1/copies/{id}/content` | 读取指定副本；已删除返回 `409` |
| `DELETE` | `/v1/copies/{id}?reason=...` | 删除单个副本并生成清理记录 |
| `POST` | `/v1/copies/{id}/reconcile` | 等待并应用 mock 迟到回执 |
| `POST` | `/v1/cleanups` | 按运行保护策略清理重复副本；支持 `dry_run` |
| `GET` | `/v1/callbacks` | 读取带证据的回传记录 |
| `GET` | `/v1/cleanups` | 读取清理结果 |

错误码映射：`invalid_request`→400，`not_found`→404，`conflict`/`copy_deleted`→409，
`timeout`→504，其余→500。上传遇到客户端超时时仍会返回已登记副本和超时错误，便于重试后对账。

## JSON 证据

`demo -data data` 生成：

- `data/state.json`：任务、稳定附件、副本、序列号和全局 blob 引用计数。
- `data/uploads.json`：每次上传/重试记录，包含稳定 ID、三元组、状态、回执和来源。
- `data/callbacks.json`：回传记录，`duplicates` 展示重复副本，`retained_source` 指明保留来源及原因，`evidence` 保存开始、超时、mock 响应、迟到回执和清理事件。
- `data/cleanups.json`：每次删除/清理的逐项动作、原因、保护任务、删除前后引用数和证据。
- `data/tasks.json`：任务状态、来源、引用和状态变更证据。
- `data/blobs/<sha256>.bin`：内容寻址的实际附件字节。
- `data/demo-report.json`：场景结果、稳定 ID 对照、21 项断言和产物路径。

`demo -artifact-dir artifacts` 还会导出 `artifacts/upload-records.json`、
`artifacts/callback-records.json`、`artifacts/cleanup-results.json`、
`artifacts/task-records.json`、`artifacts/attachment-state.json` 和 `artifacts/demo-report.json`。
当前仓库中的 `data/` 与 `artifacts/` 是一次真实运行生成的证据快照。

## 运行与验证

```bash
# 一键验收：格式化、vet、普通测试、race、构建、重新生成 demo 证据并核对磁盘
make accept

# 仅运行端到端场景（默认重置 data/，导出到 artifacts/）
go run ./cmd/attachsvc demo -data data -artifact-dir artifacts

# 独立重新读取 JSON 和 blob，校验稳定 ID、哈希与引用计数
go run ./cmd/attachsvc check -data data

# 启动 HTTP 服务；会在本机随机端口启动延迟 mock 上传网关
go run ./cmd/attachsvc serve -addr 127.0.0.1:8080 -data data -mock-delay 200ms

# 单独启动本地 mock 上传网关
go run ./cmd/attachsvc mock -addr 127.0.0.1:18080 -delay 300ms

go test -race -count=1 ./...
```

使用本机 Go 1.24.4 离线验证：

```bash
GOPROXY=off GOTOOLCHAIN=local /home/hj/go124/go/bin/go test -race -count=1 ./...
GOPROXY=off GOTOOLCHAIN=local /home/hj/go124/go/bin/go vet ./...
```

## Demo 场景

1. 创建仍在运行的 `task-run-001`，任务版本为 `task-v2026.12.06-0011`，上传者为 `agent-feedback-4-0011`。
2. 第 1 次上传让 mock 延迟 220ms，客户端 60ms 超时；`cpy-000001` 先登记为 `timeout`。
3. 第 2、3 次重试快速成功，分别产生 `cpy-000002`、`cpy-000003`，三者稳定 ID 相同。
4. 等待第 1 次请求的迟到回执并对账，`cpy-000001` 补全 `receipt_id`、`processing` 状态、版本和 mock 来源。
5. 回传报告列出 3 个重复项，并保留最早确认成功且证据完整的 `cpy-000002`。
6. 手动删除 `cpy-000003`，规范副本 `cpy-000002` 与已对账的 `cpy-000001` 仍可读取同一 SHA-256 内容。
7. 任务运行期间执行清理：`cpy-000001` 因 `task-run-001` 受保护而跳过，`cpy-000002` 保留。
8. 任务完成后再次清理：删除冗余 `cpy-000001`，保留规范来源 `cpy-000002`；blob 引用计数降为 1，内容仍可读。

测试覆盖稳定标识四维度、重试收敛、并发同三元组上传、超时/迟到回执 demo、删除与规范副本提升、
运行中保护、完成后清理、JSON 重启恢复、HTTP JSON/base64/multipart、下载响应头和错误码。
