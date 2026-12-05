# 术语映射版本服务

仅依赖 Go 1.24 标准库（`net/http`、`encoding/json`）的跨语言领域词典服务，
按「语言对 + 领域」维护术语映射版本，所有状态以 JSON 文件原子写入留档。

## 构建与运行

```bash
go build ./...
go test -race ./...
go run ./cmd/server -addr :8080 -data ./data
```

首次启动会自动写入种子数据：一个 `zh-en/finance` 映射、三条段落以及
`data/regional/regional.json` 区域差异 mock。

## 数据布局

```
data/
  mappings/<lp>__<domain>.json        # 当前映射状态（含活动术语、隔离区、冲突）
  archives/<lp>__<domain>/vN.json     # 每个版本的归档
  audits.json                         # 不可变审计流水
  queries.json                        # 登记查询与最近一次召回记录
  paragraphs.json                     # 用于影响面分析的段落
  regional/regional.json              # 本地区域差异 mock（无网络调用）
```

版本归档 `vN.json` 同时记录：术语快照、冲突列表、受影响段落 ID、
回退点（目标版本号 + 归档文件路径）、触发动作和审计 ID。

## 核心规则

- **低置信隔离**：`confidence < 0.6` 的提交进入 `quarantined`，不能直接
  合并或锁定；必须经审批入口 `promote` 后才能进入待锁定队列。
- **审批锁定**：`lock` 动作把候选译法之一锁定为首选译法，仅锁定术语参与
  召回扩展；每次审批写入审计并产生新版本归档。
- **冲突检测**：缩写碰撞、共享表面（同义词/多译法）、同译法多源术语会被
  检测并随版本留档；未解决冲突的命中在召回结果中标记 `contaminated`。
- **增量重跑**：译法变更后，只重新执行文本命中变更表面的登记查询，
  无关查询的运行次数不变。
- **区域差异**：召回时按 `region` 从本地 mock 读取覆盖译法（如香港
  `贷款 -> facility`），并记录 `regionApplied`。
- **版本回滚**：回滚生成新版本而非删除历史；回退后该映射下所有查询重新
  执行，命中标记 `retaggedFrom`（旧版本号）与 `retaggedAt`。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/mappings` | 初始化映射 |
| GET  | `/api/mappings` | 列出映射 |
| GET  | `/api/mappings/{lp}/{domain}` | 查看当前状态 |
| POST | `/api/mappings/{lp}/{domain}/submit` | 提交候选映射 |
| POST | `/api/mappings/{lp}/{domain}/approve` | 审批：`promote`/`lock`/`reject` |
| GET  | `/api/mappings/{lp}/{domain}/conflicts` | 当前冲突 |
| POST | `/api/mappings/{lp}/{domain}/conflicts/{id}/resolve` | 解决冲突 |
| GET  | `/api/mappings/{lp}/{domain}/versions` | 版本号列表 |
| GET  | `/api/mappings/{lp}/{domain}/versions/{version}` | 读取版本归档 |
| POST | `/api/mappings/{lp}/{domain}/rollback/{version}` | 回滚并重标记 |
| POST | `/api/queries` | 登记查询并立即召回 |
| GET  | `/api/queries` / `/api/queries/{id}` | 查询记录 |
| POST | `/api/recall` | 一次性召回（带版本与污染标记） |
| GET  | `/api/audits` | 审计流水 |
| GET/POST | `/api/paragraphs` | 段落语料 |
| GET  | `/api/regional` | 区域 mock 内容 |

## 快速验证

```bash
curl -sX POST localhost:8080/api/mappings/zh-en/finance/approve \
  -H 'Content-Type: application/json' \
  -d '{"termId":"t-zh-en-finance-1","action":"lock","actor":"alice","preferredTranslation":"loan"}'

curl -sX POST localhost:8080/api/recall \
  -H 'Content-Type: application/json' \
  -d '{"languagePair":"zh-en","domain":"finance","region":"hk","text":"贷款投放"}'
```
