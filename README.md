# 20261206

Repository initialized for 20261206.

## 置信度校准服务 (calibrsvc)

Go 1.24 标准库实现的置信度校准网关：当模型置信度与真实正确率不一致时，
用按任务和版本建立的校准区间替代固定通过门槛。

### 运行

```sh
go run . -addr :8080 -snapshot-dir snapshots
go test ./...
```

### 工作流程

1. `POST /v1/samples` 录入反馈样本（task/version/confidence/correct/source），
   高分错误、低分正确、校准漂移等异常项自动进入人工复核队列。
2. `POST /v1/thresholds` 创建不可变阈值快照（pass_threshold、min_samples、
   insufficient_mode=refuse|escalate）；历史决定保留原快照 ID，不追溯改写。
3. `POST /v1/query` 评估查询结果；未给置信度时由本地 mock
   （`GET /v1/mock`）按 task+version+query 给出确定且多样的置信度输出。
   样本不足时只能拒答（refuse）或转人工（escalate），绝不猜测放行。
4. `POST /v1/snapshot` 校验样本数与阈值快照后，原子写入 JSON 快照文件。

### 决策规则

按 (task, version) 将样本分入 10 个置信度桶，计算 Wilson 95% 校准区间：

- 区间下界 ≥ pass_threshold → `pass`
- 区间上界 < pass_threshold → `reject`
- 区间跨越门槛 → `review`（转人工）
- 样本不足或所在桶为空 → `refuse` / `escalate`

### 其他端点

- `GET /v1/calibration?task=&version=` 查看校准曲线
- `GET /v1/decisions?task=&version=` 查看决定历史
- `GET /v1/review` 查看人工复核队列
