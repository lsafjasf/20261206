# 合同义务关系服务（Go 1.24，仅标准库）

合同条款之间存在引用、例外与优先顺序。本服务建立义务关系图并检测循环引用，
所有派生结果都带来源（provenance）；人工解释、版本快照与回退点以 JSON 文件
持久化；合同换版后只重算受影响的义务。

## 能力对照

| 需求 | 实现 |
| --- | --- |
| 义务关系图 + 循环引用检测 | `internal/graph`：引用边与例外边统一建图，Tarjan 强连通分量检测，含自环、确定性排序 |
| 来源与冲突呈现 | 义务视图汇总本条款、引用条款与例外条款的 `Provenance`；同优先级例外出冲突报告 |
| 人工解释持久化 | `POST /api/clauses/{id}/interpretations`，追加历史并写入 `interpretations.json` |
| 版本快照与回退点 | 全量状态写入 `snapshot_<id>.json`，SHA-256 校验；回退前自动保存安全点 |
| 换版只重算受影响义务 | 以变更条款在新旧图上的正/反向可达集合界定受影响节点，其余义务保留原视图与代次 |
| 删除不得留下有效引用 | 删除前校验所有 `refIds`/`exceptIds`，存在入边时返回 409，杜绝悬空引用 |
| 本地 mock 抽取 | `internal/extract`：固定词表识别含糊措辞（中英）与多重例外，无网络调用 |
| 版本更新后重新检测循环 | 每次新增/更新/删除都重新跑 SCC，`newCycleIds` 标注本次新出现的环 |

## 目录结构

```
cmd/server/            HTTP 服务入口
internal/domain/       合同、条款、义务视图、冲突、快照等领域类型
internal/graph/        有向图、Tarjan 循环检测、可达性
internal/extract/      本地 mock 抽取器（含糊义务、多重例外）
internal/store/        JSON 持久化（原子写、互斥、快照校验和）
internal/engine/       增量重算、优先级/冲突、删除保护、快照回退
internal/httpapi/      标准库 net/http JSON 接口
scripts/demo.sh        端到端演示脚本
```

## 运行

```bash
go test ./...
go run ./cmd/server -addr :28091 -data ./data
bash scripts/demo.sh
```

数据目录下的 JSON 文件：

- `state.json`：合同、条款、义务视图、冲突、循环描述、重算代次
- `interpretations.json`：按条款保存的人工解释历史
- `snapshots.json`：回退点元数据（含 SHA-256）
- `snapshot_<id>.json`：每个回退点的全量状态

所有写操作均为“临时文件 + rename”原子落盘，重启后自动加载并全量重建视图。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/contracts` | 建立合同版本容器 |
| POST | `/api/clauses` | 新增条款（版本=1），引用不存在条款返回 400 |
| PUT | `/api/clauses/{id}` | 条款换版（版本+1），返回受影响重算与循环结果 |
| DELETE | `/api/clauses/{id}` | 删除；仍被引用时返回 409 |
| GET | `/api/clauses?contractId=` | 条款列表 |
| GET | `/api/obligations?contractId=` | 义务视图（状态、来源、含糊、冲突、解释） |
| GET | `/api/obligations/{id}` | 单个义务视图 |
| GET | `/api/conflicts` | 全部冲突及来源 |
| GET | `/api/cycles` | 当前循环（节点与边） |
| GET | `/api/extract?contractId=` / `/api/extract/{id}` | mock 抽取报告 |
| POST | `/api/clauses/{id}/interpretations` | 追加人工解释 |
| GET | `/api/interpretations?clauseId=` | 解释历史 |
| POST | `/api/snapshots` | 创建回退点 |
| GET | `/api/snapshots` | 回退点列表 |
| POST | `/api/snapshots/{id}/rollback` | 回退（自动先存安全点） |

变更接口的响应体统一带 `recompute`：`generation`（重算代次）、
`recomputedIds`（本次实际重算的义务）、`cycles`、`newCycleIds`、`conflicts`、
`warnings`，可直接核对“只重算受影响义务”和“换版后重新检测循环”。

## 义务状态与判定

- `active`：无有效更高优先级例外
- `excepted`：存在严格更高优先级的生效例外；更低优先级例外列入 `overriddenExceptionIds`
- `conflicted`：例外与义务同优先级，或多个同优先级生效例外竞争，冲突附双方来源
- `cyclic`：条款处于循环中（SCC），优先级最高，先于其他状态呈现

含糊性来自本地 mock 抽取器的固定词表（如 `reasonable`、`timely`、`合理`、
`及时`、`酌情` 等），`ambiguityReasons` 逐条给出原因，等待人工解释消解。
