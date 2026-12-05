# 20261206

Repository initialized for 20261206.

## 多维评测覆盖矩阵服务（Go 1.24，仅标准库）

评测集在「语言 × 任务 × 风险等级」三维矩阵（4×4×4=64 个单元格）上
长期存在局部缺口。本服务按覆盖矩阵逐格统计样本配额、有效样本数与
置信度，输出带校验记录的查询结果，并把覆盖快照、来源报告与下一轮
采样计划按当前调用方权限投递为受限权限的 JSON 文件。

### 设计不变量

- 总量不掩盖局部缺口：`MatrixTotals` 与每个 `CellMetrics` 并列返回；
  即使总样本数逐轮增长，空缺口（`empty`）、欠额（`underfill`）、
  低置信（`low_conf`）与长期缺口（`chronic`）仍逐格标记。
- 有效样本口径唯一：只有 `processingStatus=accepted` 且
  `state=included` 的候选才计入覆盖；`rejected/quarantined` 与
  `excluded/held` 单独计数，不能填补配额。
- 两类状态分离：候选样本同时保留业务状态 `state`
  （included/excluded/held）与处理状态 `processingStatus`
  （proposed/accepted/rejected/quarantined），并带运行编号 `runId`。
- 校验记录随格保留：每个单元格输出 quota、confidence、lifecycle、
  reconcile 四条 `CheckResult`（pass/warn/fail），查询接口不过滤掉它们。
- 旧版本不可直接比较：快照带 `schemaVersion`（当前 `covergrid/v2`）；
  版本不同或缺失时对照接口返回 409 与 `ErrIncompatibleVersions`，
  绝不静默计算。
- 长期缺口沿历史链判定：同一单元格连续 3 轮（含本轮）存在缺口即升级
  为 `chronic`；任一补齐轮次会把连续计数清零。
- 按权限投递：`reader` 只读，`reviewer/owner` 可投递；拒绝与失败都写
  一条 `DeliveryRecord`。文件以 0600 权限、临时文件 + rename 原子落盘，
  写入经 Go 1.24 `os.Root` 限制在投递目录内，读取路径拒绝任何目录穿越。

### 目录结构

- `internal/domain`：矩阵维度、候选样本、单元格指标、快照、计划、来源
  报告与投递记录等领域模型。
- `internal/coverage`：缺口分析、每格校验记录、矩阵查询过滤、快照对照
  （含版本守卫）与下一轮采样计划。
- `internal/mock`：本地确定性分层候选源，固定随机种子并刻意保留
  阿拉伯语 critical 长期空缺口、日语翻译长期欠额、分类高风险低置信区域。
- `internal/store`：内存索引 + `sync.RWMutex` + `state.json` 原子持久化，
  重启后恢复运行、快照、计划、来源报告与投递记录。
- `internal/delivery`：基于 `os.Root` 的受限目录 JSON 投递与角色鉴权。
- `internal/service`：编排采样、分析、计划、对照、投递与查询。
- `internal/httpapi`：`net/http` 方法化路由的 JSON 接口，角色经
  `X-Role` 头传递（缺省按最小权限 reader）。
- `cmd/covergrid`：`serve`（默认）与 `demo`（本地三轮端到端演示）入口。

### 主要接口

- `POST /api/runs`：生成下一轮分层候选并构建覆盖快照。
- `GET /api/runs/{id}/coverage`：按 language/task/risk、gapOnly、
  lowConfOnly、chronicOnly 过滤的查询，含每格配额与校验记录。
- `GET /api/coverage/latest`：最新一轮的同样查询。
- `GET /api/comparison?base=run-0001&target=run-0002`：同版本快照对照，
  旧版本返回 409。
- `POST /api/runs/{id}/plan`、`GET /api/runs/{id}/plan`：下一轮采样计划。
- `POST /api/runs/{id}/deliveries`：按 `X-Role` 投递
  `coverage_snapshot`、`source_report` 或 `sampling_plan` JSON 文件。
- `GET /api/deliveries`：全部投递审计记录（含 permission_denied）。
- `GET /api/artifacts/{name}`：回读已投递产物，越界路径返回 400。

### 运行与测试

```bash
go test ./...          # 全量单元与 HTTP 端到端测试
go test -race ./...    # 含竞态检测
go run ./cmd/covergrid demo                    # 本地三轮演示与权限投递
go run ./cmd/covergrid -addr=:8080             # 启动 HTTP 服务
```

数据目录默认 `data/covergrid`（可用 `COVERGRID_DATA_DIR` 覆盖），
其中 `state/state.json` 为持久化状态，`artifacts/` 为投递的 JSON 产物。
