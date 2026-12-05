# 多来源矛盾事实核查服务（Go 1.24 标准库）

纯标准库实现的 HTTP 服务，用于在事实核查遇到多来源矛盾时，按受影响句重算证据链，
并列保留支持与反驳来源，并将人工裁决与模型候选分开持久化到本地 JSON 文件。

## 设计原则

- 证据按句重算：每个句子独立重建证据链，不沿用整段结论。
- 矛盾并列保留：`supporting` 与 `refuting` 分栏输出，冲突时不自动选边。
- 时间/版本/适用条件：每条证据携带来源版本、发布时间、采集时间，并按 `asOf` 与
  `region` 评估适用性；撤回证据保留可见但标记为不适用。
- 旧结论只留档：历史裁决和 mock 中的旧结论持续可见，不掩盖新证据。
- 模型只给候选：模型重答写入独立的候选文件，状态恒为 `candidate`，必须人工复核。
- 人工裁决落 JSON：原子写入 `adjudications.json`，同句新裁决只把旧记录置为
  `archived`，从不删除。

## 目录结构

- `cmd/factcheckd`：服务入口
- `internal/domain`：来源、撤回、声明、证据、留档结论等领域模型
- `internal/engine`：按句重算引擎（撤回、时间窗口、地区适用、冲突检测）
- `internal/store`：本地 mock 加载与 JSON 原子持久化
- `internal/httpapi`：HTTP 路由与请求校验
- `data/mock.json`：本地冲突来源与撤回记录

## 运行

```bash
go run ./cmd/factcheckd -addr :8080 -data data -out data/out
```

## 接口

- `GET /health`
- `GET /claims`
- `GET /claims/{claimId}/check?asOf=RFC3339&region=CN`：按查询条件重算证据链
- `POST /adjudications`：提交人工裁决，旧裁决自动留档
- `GET /adjudications`：查看全部裁决（含留档）
- `POST /claims/{claimId}/sentences/{sentenceId}/model-answer`：生成模型候选
- `GET /model-candidates`：查看候选（与裁决物理隔离）

示例：

```bash
curl 'http://127.0.0.1:8080/claims/CL-001/check?region=CN&asOf=2026-12-06T00:00:00Z'
```

## 输出文件

- `data/out/adjudications.json`：人工裁决，含 `active` 与 `archived` 状态
- `data/out/model_candidates.json`：模型候选，`kind=model_candidate`

## 测试

```bash
go test ./...
```
