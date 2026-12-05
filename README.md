# batchsvc — 幂等批量工具调用服务（Go 标准库）

批量工具调用出现部分成功、部分超时、部分拒绝时，本服务按幂等键拆分每种结果，
带检查点的受理入口支持只重试失败项；成功证据、错误原始响应与批次版本以 JSON
文件按当前进程权限留存。仅依赖 Go 1.24+ 标准库。

## 运行

```sh
go run ./cmd/batchsvc -addr 127.0.0.1:8080 -mock-addr 127.0.0.1:8081 -data data
```

## 受理入口

- `POST /batches` 受理批次（`batch_id`/`caller_id`/`run_id`/`items[{key,tool,args}]`），
  相同 `batch_id` 重复受理返回 409
- `GET /batches/{id}` 读取检查点（每项状态、尝试次数、版本、运行编号列表）
- `POST /batches/{id}/retry` 只重试失败项（rejected/timeout/canceled），
  未知项先对账再决定；成功项直接沿用留存证据，绝不重复调用
- `POST /batches/{id}/cancel` 只停止尚未开始的调用，进行中的调用照常完成

## 结果分类（按幂等键）

- `success` 证据留存于 `data/batches/<id>/success/<key>.json`
- `rejected` 错误原始响应留存于 `data/batches/<id>/errors/<key>.json`
- `timeout` 已确认未到达对端
- `unknown` 客户端超时但可能已到达，先向 `/records` 对账
  （按 caller_id + 批次全部 run_id 核对），命中则恢复为 `success`
- `canceled` 未开始即被取消
- 检查点 `data/batches/<id>/checkpoint.json` 记录 `version` 与全部 `run_ids`，
  每次重试版本 +1 并派生新运行编号 `<run_id>/v<N>`

## 本地 mock（复现重复、乱序、延迟回包）

mock 按幂等键前缀模拟：`ok-*` 成功、`reject-*` 422 拒绝、`slow-*` 延迟超过
客户端超时、`dup-*` 同一键重复处理、`flake-*` 首次瞬时失败重试成功。
`GET /records[?key=]` 按到达顺序返回全部调用记录（含调用方与运行编号），
供对账与核对乱序/延迟/重复回包。

## 测试

```sh
go test -race ./...
```

覆盖：混合结果按键拆分、重试不重复成功项、取消只停未开始项、未知对账恢复、
mock 重复/乱序/延迟记录与受理入口端到端。
