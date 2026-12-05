# datasentinel

Go 1.24 标准库实现的评测样本来源治理服务。它为可能来自**训练集、线上问答或同一内容改写/翻译副本**的样本建立来源指纹与近似重复簇，在带版本信息的服务响应中标出训练数据泄露路径，并把隔离记录、证据树和旧模型版本按当前权限投递到 JSON 文件。

仅依赖 Go 标准库（`net/http`、`crypto/sha256`、`hash/fnv`、`encoding/json` 等），无第三方模块。

## 能力映射

| 需求 | 实现位置 |
| --- | --- |
| 来源指纹（精确 + 近似） | `internal/fingerprint`：SHA-256 精确哈希 + 64 位 SimHash（unigram/bigram/trigram 多粒度 shingle） |
| 近似重复簇 | `internal/cluster`：并查集按 SimHash 位距、词集 Jaccard、来源派生关系连通 |
| 泄露路径 | 簇同时含 `training_set` 与 `online_qa` 来源时标记 `contaminated`，`LeakPath` 给出训练样本、线上样本和逐跳路径 |
| 带版本信息的响应 | `internal/httpapi/envelope.go`：每个响应信封携带 `api_version` 与当前服务模型版本 |
| 隔离记录 + 证据树 | 撤回走整簇 `quarantine -> withdrawn` 两阶段；证据树每条边带 LCS 差异范围（hunk、增删 rune） |
| 旧模型版本 | `internal/model`：发布新版本不删除旧版本，支持回滚，导出时一并投递 |
| 按权限投递 JSON | `internal/export` + `internal/auth`：四角色 RBAC，viewer 内容脱敏且无泄露/证据/审计 |
| 替换单副本不解除污染 | `Service.ReplaceOneCopy` 仅升样本版本并重算指纹，污染标记保持，直到整簇撤回 |
| 撤回通知受影响基准 | `Store.MarkBenchmarkAffected`：引用簇内样本的基准被标记 affected 并生成通知 |
| 本地 mock 改写/翻译 | `internal/mock`：确定性改写器与玩具翻译器，任务保留处理状态、token 统计与来源 |

## 快速开始

```bash
go run ./cmd/datasentinel -addr :8080 -data ./data
```

启动时会种子化 5 个样本（1 条训练记录、线上问答、mock 改写副本、mock 翻译副本）和 2 个簇，JSON 导出写入 `./data/exports/`（文件权限 `0600`）。

## 角色与权限

所有业务接口通过 `X-Role` 请求头识别角色，缺失返回 `401`，越权返回 `403`。

- `auditor`：可见证据树、泄露路径、审计日志，可导出敏感字段
- `operator`：摄入、撤回、mock 生成、模型发布/回滚
- `reviewer`：可见证据树与基准，不可见泄露路径、不可写
- `viewer`：仅簇元数据与模型版本，样本内容脱敏

## 接口与示例

```bash
# 查看簇（auditor 能看到 leak_path 与 evidence_tree，viewer 看不到）
curl -s -H 'X-Role: auditor' localhost:8080/api/v1/clusters

# 摄入样本
curl -s -X POST -H 'X-Role: operator' -H 'Content-Type: application/json' \
  -d '{"id":"s-1","content":"...","origin":"online_qa","source_ref":"qa#9","language":"en"}' \
  localhost:8080/api/v1/samples

# 本地生成翻译副本（自动作为派生样本入簇，provenance 指向父样本）
curl -s -X POST -H 'X-Role: operator' -H 'Content-Type: application/json' \
  -d '{"parent_id":"s-1","new_id":"s-1-fr","kind":"translation"}' \
  localhost:8080/api/v1/mock/copies

# 替换单个副本（只升版本，污染不解除）
curl -s -X POST -H 'X-Role: operator' -H 'Content-Type: application/json' \
  -d '{"content":"...改写后...","actor":"lee"}' \
  localhost:8080/api/v1/samples/s-1/replace

# 整簇撤回：两阶段隔离并通知所有受影响基准
curl -s -X POST -H 'X-Role: operator' -H 'Content-Type: application/json' \
  -d '{"reason":"confirmed training leak","actor":"lee"}' \
  localhost:8080/api/v1/clusters/cluster-s-1/withdraw

# 按当前角色导出 JSON 文件
curl -s -X POST -H 'X-Role: auditor' localhost:8080/api/v1/exports

# 模型版本发布 / 回滚（旧版本保留）
curl -s -X POST -H 'X-Role: operator' -H 'Content-Type: application/json' \
  -d '{"name":"sentinel-v3","description":"multilingual"}' localhost:8080/api/v1/models/release
curl -s -X POST -H 'X-Role: operator' -H 'Content-Type: application/json' \
  -d '{"name":"sentinel-v1"}' localhost:8080/api/v1/models/rollback
```

路由全集见 `internal/httpapi/server.go`，样本、簇、撤回、mock、基准、通知、模型、导出、审计均有对应端点。

## 目录结构

```
cmd/datasentinel/      程序入口与演示种子数据
internal/domain/       核心领域模型与差异范围类型
internal/fingerprint/  SHA-256、SimHash、Jaccard 指纹
internal/diff/         rune 级 LCS 差异与 hunk
internal/cluster/      并查集聚类、证据树、泄露检测
internal/store/        线程安全内存存储、版本历史、审计、快照
internal/model/        模型版本注册表（发布/回滚/保留）
internal/mock/         本地改写/翻译 mock 与任务状态
internal/auth/         角色与权限矩阵
internal/export/       权限过滤的 JSON 文件导出
internal/service/      应用编排门面
internal/httpapi/      版本化信封、路由与处理器
```

## 测试

```bash
go test ./...
```

覆盖指纹近重复判定、LCS 差异、聚类与泄露路径、整簇撤回与基准通知、单副本替换不解除污染、RBAC 导出差异、mock 任务状态、模型版本保留与 HTTP 权限/信封。
