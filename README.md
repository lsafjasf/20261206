# 评审模型校准服务 (reviewcal)

Go 1.24 标准库实现的评审模型升级校准服务：对新旧模型评分做分桶校准，
标出漂移分桶与争议样本（含来源），并按版本用 JSON 文件记录模型、阈值、
人工标注与冻结判定。

## 运行

```sh
go run ./cmd/server -addr :8080 -data data
```

首次启动会在 `data/` 下生成 mock 数据（120 条含高/低置信与新旧顺序差异
的成对评分）以及模型版本、阈值、人工标注记录。

## 接口

- `GET /api/models` — 模型版本记录
- `GET /api/thresholds` — 各版本当前阈值与变更历史
- `POST /api/thresholds` — 变更阈值 `{"version":"review-v2","threshold":0.6}`；
  变更前把旧阈值下的判定冻结进 `judgments.json`；样本量不足 30 时返回
  409 且保持观察模式，不写入历史
- `GET /api/calibration/report?old=review-v1&new=review-v2` — 校准报告：
  分桶均值/漂移（|drift|>0.15 标记）、争议样本（decision-flip /
  low-confidence，带来源）、样本量、observe_only 与适用区间
- `GET /api/samples?disputed=true&old=...&new=...` — 仅争议样本
- `GET /api/judgments` — 冻结判定日志
- `POST /api/mock/reseed` — 重新生成 mock 样本

## 测试

```sh
go test ./...
```
