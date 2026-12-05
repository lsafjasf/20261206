# reviewgate — 评审提示词版本变更服务（Go 1.24，仅标准库）

提示词版本变化可能改变分数，但评分标准（rubric）不应随之漂移。本服务把每次
候选提示词限制为**影子运行**：逐样本对比旧版本与候选版本，生成可追溯回执，
只把无法解释的分数翻转送入人工复核，并按调用方权限把版本、校准阈值与回退点
归档为 JSON。

仅依赖 Go 1.24 标准库（`net/http`、`encoding/json`、`crypto/sha256` 等），无第三方模块。

## 能力映射

- **三段差异对比**：`internal/diff` 按稳定 ID 对比指令与样例，并递归对比输出
  JSON Schema，产生 `instruction:*`、`example:*`、`output:$...` 锚点。
- **受影响样本**：每个样本声明依赖的锚点；差异锚点与样本依赖的交集即
  `affected_reasons`，无交集样本明确列入 `unaffected_sample_ids`。
- **可追溯回执**：每个样本一份不可变回执，并列保留 baseline / candidate 的
  总分、各 rubric 分项、评分理由与证据；回执带 SHA-256 指纹。
- **阈值分类**：`delta` 超过 `score_delta_threshold` 时，只有引用了变更锚点
  且长度达到 `explanation_min_chars` 的解释才算 `explained_flip`，否则进入
  `unexplained_flip` 复核队列。
- **影子优先**：候选版本必须为 `shadow`；`Activate` 对 shadow 提示词直接拒绝，
  历史回执只追加不改写。每次运行额外生成 pre-activation 回退点（双版本哈希）。
- **权限归档**：`owner/admin` → `0600`，`reviewer/auditor` → `0640`，
  `viewer` → `0644`；已存在的更严格模式会保留，更宽松模式会被收紧，
  实际模式写入归档的 `access.file_mode`。
- **本地 mock**：`internal/mock` 离线、确定性地生成两版评价；`internal/seed`
  提供 5 个样本与双方评分依据，便于演示和回归。

## 目录结构

```text
cmd/reviewgate/        CLI：demo / serve
internal/model/        领域类型、JSON 结构、稳定哈希
internal/diff/         指令/样例/Schema 差异与样本影响映射
internal/mock/         确定性本地 mock 评审器
internal/seed/         演示用的两版提示词、样本与评分表
internal/gate/         影子运行、回执分类、复核队列、激活拒绝
internal/store/        原子 JSON/JSONL 写入与权限模式
internal/httpapi/      net/http JSON API
internal/demo/         一键生成 artifacts
```

## 运行

```bash
go test ./...
go run ./cmd/reviewgate demo -out artifacts
go run ./cmd/reviewgate serve -addr 127.0.0.1:8080 -data data
go run ./cmd/server -addr 127.0.0.1:8080 -data data
```

`demo` 写出：

- `artifacts/demo-shadow-run.json` — 完整影子运行（diff、受影响样本、回执、汇总）
- `artifacts/demo-receipts.jsonl` — 每样本一行回执
- `artifacts/demo-review-queue.json` — 无法解释的翻转
- `artifacts/demo-events.jsonl` — 追加式审计事件
- `artifacts/demo-archive.json` — 版本、校准阈值、回退点、运行与复核归档

可用 `-at 2026-12-05T19:12:34Z` 固定时钟，`-role auditor` 等改变归档权限。

## HTTP API

所有响应均为 JSON。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 |
| GET | `/api/rubric` | 当前评分标准 |
| GET | `/api/calibration` | 分数阈值与解释长度阈值 |
| GET | `/api/versions` | 已登记提示词版本 |
| POST | `/api/versions` | 登记新提示词；强制以 `shadow` 状态进入 |
| GET | `/api/samples` | 样本与依赖锚点 |
| POST | `/api/shadow-runs` | `{base_version_id,candidate_version_id,actor}` 执行影子对比 |
| GET | `/api/shadow-runs/{id}` | 单次影子运行 |
| GET | `/api/receipts?run_id=` | 回执（带双方评分依据与指纹） |
| GET | `/api/reviews` | 未解释翻转的复核队列 |
| GET | `/api/events` | 审计事件 |
| GET | `/api/rollback-points` | pre-activation 回退点 |
| POST | `/api/versions/{id}/activate` | shadow 候选返回 `409`，绝不直接替换历史评审 |
| POST | `/api/archive` | `{actor,role}` 按权限写入 `data/archive.json` |

影子运行不修改基线版本、不删除历史回执；同一服务内的重复运行只追加新的运行记录。
