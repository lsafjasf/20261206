# 20261206 — 模型榜单可比性服务

Go 1.24、仅标准库。核心原则：榜单分数只有在**样本重合、评测版本、
拒答口径**一致时才可比较。

## 结构

- `internal/board` — 可比性判定、共同样本/缺失类别、可信排名区间、
  样本撤回后的局部重算、JSON 快照与人工例外
- `internal/mock` — 本地 mock 回放服务：候选分数与争议项回放，
  调用方鉴权 + 权限校验 + 回执落盘
- `cmd/lbserver` — HTTP 服务入口
- `data/` — 示例数据（samples/scores/auth）

## 运行

```sh
go test ./...
go run ./cmd/lbserver -addr 127.0.0.1:8080 -data data
```

## API

- `GET /compare?a=&b=&eval=&policy=` — 可比性检查，返回共同样本、
  缺失样本/类别与失败详情；未知模型绝不按默认分补齐
- `GET /rank?eval=&policy=` — 排名，含 `[rank_low, rank_high]` 可信区间
- `POST /withdraw {"sample_id"}` — 撤回样本，只重算引用该样本的
  (eval_version, refusal_policy) 排名，快照写入 `data/snapshots.json`
- `POST /exceptions` — 记录人工例外到 `data/exceptions.json`
- `POST /replay/scores`、`POST /replay/disputes` — mock 回放，
  需 `X-Caller`/`X-Token` 头及对应权限，回执追加到 `data/receipts.jsonl`
- `GET /receipts` — 查看回执（需 `receipts:read` 权限）
