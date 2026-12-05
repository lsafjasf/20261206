# 可审计表格问答服务

一个只使用 Go 1.24 标准库的表格问答/汇总服务。公式、单元格、汇总口径、行号和来源都绑定在同一个不可变数据版本上；每次查询生成可回放的 JSON 归档。

## 核心不变量

- **同一版本**：查询先固定 `versionId`，再解析依赖、计算路径、快照、来源和租约。归档中的 `snapshotHash` 可用 JSON 快照重新计算。
- **依赖可解析**：公式按 A1 引用、区域引用和函数调用解析，生成正/反向依赖图；有环或超大区域会在写入前拒绝。
- **可回放**：查询记录包含原始公式、展开后的公式引用、计算路径、步骤、回答、行号和完整快照。
- **增量重算**：源表更新只沿反向依赖闭包计算；只有实际值发生变化的结果才继续向下游传播。
- **覆盖优先**：`override` 值始终优先于公式自动结果。源表更新不会清掉覆盖值，被影响的覆盖单元格会出现在 `protectedOverrides`。
- **归档差异**：查询记录保存当前版本相对父版本的单元格差异和公式差异。
- **来源与租约**：查询执行时校验 `source.id/uri/revision/checksum`、单元格来源绑定和资源租约；回放再次核对。

## 目录

- `cmd/queryd`：HTTP 服务入口。
- `cmd/mockreplay`：本地 mock/归档回放命令。
- `internal/formula`：词法、语法、求值、公式展开。
- `internal/engine`：依赖图、拓扑路径、增量重算、覆盖保护和查询追踪。
- `internal/model`：单元格、值、版本、差异和来源模型。
- `internal/archive`：JSON 归档、回放、租约/来源校验。
- `internal/service`：版本化工作簿 API 和 HTTP 路由。
- `artifacts/mock`：示例查询归档及回放结果。

## 启动

```bash
go run ./cmd/queryd
# ADDR=127.0.0.1:8080
# ARCHIVE_DIR=artifacts/queries
```

健康检查：

```bash
curl -s http://127.0.0.1:8080/healthz
```

## 创建工作簿

```bash
curl -s -X POST http://127.0.0.1:8080/api/workbooks \
  -H 'Content-Type: application/json' -d '{
  "name": "orders",
  "sheets": [{
    "name": "Data",
    "cells": [
      {"ref":"A1","value":1,"source":{"sourceId":"orders","locator":"orders.csv#row=1"}},
      {"ref":"A2","value":2,"source":{"sourceId":"orders","locator":"orders.csv#row=2"}},
      {"ref":"A3","value":3,"source":{"sourceId":"orders","locator":"orders.csv#row=3"}},
      {"ref":"B1","formula":"=SUM(Data!A1:A3)"}
    ]
  }],
  "aggregations": [
    {"id":"total","label":"Total","formula":"=SUM(Data!A1:A3)+Data!B1"}
  ],
  "sources": [
    {"id":"orders","uri":"file:///orders.csv","revision":"rev-1","checksum":"sha256:abc"}
  ]
}'
```

单元格引用必须是规范地址（如 `Data!A1`）；`sheets[].cells[].ref` 可省略表名，由 `sheet.name` 补齐。纯值单元格是源数据，`formula` 单元格自动计算。

## 更新源表

```bash
curl -s -X POST http://127.0.0.1:8080/api/workbooks/<id>/updates \
  -H 'Content-Type: application/json' -d '{
  "reason":"source refresh",
  "changes":[
    {"ref":"Data!A2","value":5},
    {"ref":"Data!A1","value":10,"source":{"sourceId":"orders","locator":"orders.csv#row=1"}}
  ],
  "sources":[
    {"id":"orders","uri":"file:///orders.csv","revision":"rev-2","checksum":"sha256:def"}
  ]
}'
```

响应中的 `recalculated` 只列本次实际参与计算的公式单元格，`protectedOverrides` 列出因手工覆盖而被保留的单元格，`diff` 和 `formulaDiff` 可直接归档。

## 手工覆盖与解除

```bash
curl -s -X POST http://127.0.0.1:8080/api/workbooks/<id>/overrides \
  -H 'Content-Type: application/json' \
  -d '{"ref":"Data!B1","value":100,"actor":"reviewer"}'
```

解除覆盖时传 `"clear": true`（不能同时传 `value`）。覆盖值会向依赖它的公式传播；后续自动重算不会覆盖该值。

## 提问/汇总

```bash
curl -s -X POST http://127.0.0.1:8080/api/workbooks/<id>/queries \
  -H 'Content-Type: application/json' \
  -d '{"question":"total?","target":"total"}'
```

`target` 可以是规范单元格地址或聚合 `id`；可附加 `"versionId":"v2"` 查历史版本，或附加 `"leaseId":"lease-..."` 使用预先创建的租约。未提供租约时服务自动签发短租约。

查询响应/归档包含：

- `answer`、`rows`：回答及参与行号。
- `formula`、`expanded`：原公式和展开引用（如 `Data!B1=6`）。
- `formulaRefs`：每个引用单元格的展开公式、值、来源和版本。
- `calcPath`、`steps`：拓扑计算路径和每步细节。
- `snapshot`、`snapshotHash`、`sources`、`provenance`：同版本数据快照和来源证据。
- `diff`、`formulaDiff`：相对父版本的差异，用于审计。
- `lease`、`leaseCheck`：查询时的资源租约及校验结果。
- `archivePath`、`replayUrl`：JSON 归档位置和回放入口。

租约 API：

```bash
curl -s -X POST http://127.0.0.1:8080/api/leases \
  -H 'Content-Type: application/json' \
  -d '{"workbookId":"<id>","versionId":"v1","owner":"tester","ttlSeconds":60}'
```

## 归档与回放

归档位于 `<ARCHIVE_DIR>/<queryId>.json`。查询、重放：

```bash
curl -s http://127.0.0.1:8080/api/archive
curl -s http://127.0.0.1:8080/api/archive/<queryId>
curl -s -X POST http://127.0.0.1:8080/api/replay \
  -H 'Content-Type: application/json' -d '{"queryId":"<queryId>"}'
```

本地 mock 会创建带公式差异、来源和租约的工作簿，生成查询归档并立即回放：

```bash
go run ./cmd/mockreplay -demo \
  -demo-dir artifacts/mock \
  -out artifacts/mock/replay-result.json

go run ./cmd/mockreplay -query <queryId> -archive artifacts/mock
go run ./cmd/mockreplay -record artifacts/mock/<queryId>.json
```

回放逐项检查 `snapshot-hash`、`provenance`、`resource-lease`、`revision-diff`、`formula-diff`、缓存公式重算、回答、行号、展开公式、公式引用、计算路径和步骤。任一项失败时命令退出码为 `2`。

## 公式能力

支持 `+ - * / ^ % &`、比较运算、括号、数字/文本/布尔、A1 与 `$A$1`、`Sheet!A1`、`'Sheet Name'!A1`、区域 `A1:B3`，以及：

`SUM`、`AVERAGE`/`AVG`、`MIN`、`MAX`、`PRODUCT`、`COUNT`、`COUNTA`、`IF`、`IFERROR`、`AND`、`OR`、`NOT`、`ABS`、`INT`、`ROUND`、`LEN`、`CONCAT`/`CONCATENATE`、`LOWER`、`UPPER`、`TRIM`、`SUMIF`、`COUNTIF`、`AVERAGEIF`。

依赖来自每个引用和区域内的每个地址；新增区域内空白单元格也会被纳入反向依赖，因此补录源值可以触发相关汇总重算。

## 测试

```bash
go test ./...
go vet ./...
```

测试覆盖公式解析/求值、依赖环、只重算受影响单元格、覆盖保护、版本查询、JSON 归档、回放篡改检测、租约过期和 HTTP 端到端流程。

## 边界

工作簿版本元数据保存在进程内存中；查询归档是持久 JSON，可脱离进程按快照回放。生产部署可将版本元数据持久化到同一归档体系，但核心版本、依赖和回放语义不需要改动。

