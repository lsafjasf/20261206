# abquality — 固定样本质量实验服务

面向多指标质量实验的 Go 1.24 服务，仅依赖标准库。它解决的核心问题是：**同时比较多个指标时，短期波动不能作为上线依据**。服务通过固定样本量门槛、Bonferroni 多指标修正、置信区间与守护指标回归判定，避免提前判胜；并把实验分组、停止原因与处理回执持久化为可复核的 JSON 文件。

## 设计约束如何落地

- **固定样本 / 模型 / 配置版本**：`ExperimentSpec` 强制要求 `sampleVersion`、`modelVersion`、`configVersion`，并随每份回执 (`Receipt`) 一起输出，保证结果可按相同输入复核。
- **未达样本量不能判胜**：每个指标在创建时按 `n=(z_{1-α/2}+z_{1-β})²(σ₁²+σ₂²)/MDE²` 计算固定的每组样本量；评估时任一指标未达标，实验保持 `running`，回执明确说明 `no winner declared`。
- **多指标防误判**：同时比较 k 个指标时使用 Bonferroni 修正 (`α/k`)；主指标 (`primary`) 显著达标且其余守护指标无显著恶化才允许判胜。
- **可复核回执**：回执包含每个指标的点估计、置信区间上下界、调整后 α、样本是否充足、判定结论，以及受影响场景 (`AffectedScenarios`) 与异常率。
- **分组与停止原因落 JSON**：
  - `data/assignments/<id>-epoch<n>.json`：每个 epoch 的确定性分桶，回滚后旧文档标记 `retiredAt/retiredReason`。
  - `data/stops/<id>-epoch<n>.json`：每次停止/回滚的原因与时间。
  - `data/experiments/<id>.json`：完整快照；`<id>-journal.ndjson`：高吞吐摄入的追加日志，评估检查点后合并进快照。
- **回滚后旧分桶不可复用**：回滚使 epoch 递增并启用新哈希盐；`LookupAssignment` 对任何属于已退役 epoch 的 subject 直接返回 `ErrRetiredBucket`。
- **本地 mock 保留调用方与失败记录**：`internal/mock` 用固定种子生成延迟与异常波动（无网络）；失败调用不会被丢弃，而是写入 `FailureRecord`（含 caller、stage、reason、时间），成功观测保留 `caller` 与处理 `status`。

## 目录结构

```
cmd/abquality/            服务入口（HTTP 服务 + -demo 端到端演示）
internal/stats/           Acklam 逆正态 CDF、样本量、Welch 差值置信区间、Bonferroni
internal/mock/            确定性本地 mock（Box-Muller 正态、异常尖峰、失败注入）
internal/store/           互斥 + 原子写 JSON 存储，日志回放与检查点
internal/experiment/      分桶、摄入、评估、回执、生命周期（停止/回滚）
internal/httpapi/         标准库 net/http，Go 1.22+ 方法路由
```

## 运行

```bash
# 一键端到端演示（早期评估 -> 摄入到固定样本 -> 判胜/守护 -> 回滚 -> 旧桶拒绝）
go run ./cmd/abquality -demo -data ./data

# HTTP 服务
go run ./cmd/abquality -addr :8080 -data ./data
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/v1/experiments` | 创建版本化实验，计算固定样本量 |
| GET  | `/v1/experiments` / `/v1/experiments/{id}` | 列表 / 详情 |
| POST | `/v1/experiments/{id}/ingest` | 通过本地 mock 处理一次调用并记录观测或失败 |
| POST | `/v1/experiments/{id}/evaluate` | 计算置信区间并生成回执（样本不足则不判胜） |
| POST | `/v1/experiments/{id}/stop` | 手动停止（记录原因） |
| POST | `/v1/experiments/{id}/rollback` | 回滚：退役旧分桶、epoch 递增 |
| GET  | `/v1/experiments/{id}/receipts` | 历史回执 |
| GET  | `/v1/experiments/{id}/failures` | 失败记录 |

创建示例：

```json
{
  "id": "exp-1",
  "modelVersion": "model-2026.12.01",
  "configVersion": "config-7",
  "sampleVersion": "sample-snapshot-42",
  "scenarios": ["homepage", "search", "checkout"],
  "anomalyRateLimit": 0.08,
  "metrics": [
    {"name": "latency_ms", "type": "latency", "primary": true,
     "alpha": 0.05, "beta": 0.2, "mde": 8, "sigmaSd": 30},
    {"name": "error_rate", "type": "error_rate",
     "alpha": 0.05, "beta": 0.2, "mde": 0.03}
  ]
}
```

## 测试

```bash
go test ./...
go test -run=^$ -bench=BenchmarkIngest -benchtime=1000x ./internal/experiment/
```

覆盖：统计公式与已知 z 值、确定性分桶、样本不足拒绝判胜、守护指标回归拦截、回滚旧桶失效、mock 确定性、失败记录保留、JSON 持久化与崩溃回放、HTTP 端到端。
