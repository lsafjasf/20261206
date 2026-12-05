# 20261206

Repository initialized for 20261206.

## reviewd

Go 1.24 标准库实现的评审规则冲突服务（仅 `net/http`、`encoding/json` 等标准库）。

- 规则按版本注册；同一片段上的重复、矛盾、不可观测等级会被识别为冲突，冲突中的评审**不做平均**，直接进入人工裁决。
- 人工裁决与规则更新前的旧阈值按批次写入 `data/adjudications/`、`data/thresholds/` 下的 `batch-NNNN.json`。
- 规则更新后 `/v1/rules/{id}/rerun` 只重跑依赖该规则的样本，历史判定只追加不改写。
- `POST /v1/mock/run` 本地产生分歧评审、缺失引用，并核对资源租约状态（active/expired/released）。

```sh
go run ./cmd/reviewd -addr :8080 -data data
```

主要接口（全部挂在 `/v1` 下）：

- `GET/POST /v1/rules`，`POST /v1/rules/{id}/update`，`POST /v1/rules/{id}/rerun`
- `GET /v1/conflicts?ruleId=...&version=...`，`GET /v1/conflicts/{id}`（证据与受影响样本并列返回）
- `POST /v1/adjudications`，`GET /v1/thresholds`
- `GET/POST /v1/samples`，`POST /v1/samples/{id}/evaluate`
- `GET/POST /v1/leases`，`POST /v1/leases/{id}/release`，`POST /v1/mock/run`
