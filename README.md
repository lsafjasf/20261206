# 20261206

Repository initialized for 20261206.

## 回归子集选择服务（Go 1.24，仅标准库）

提示词或模型变更后，不再重跑全部回归样本，而是基于**变更字段、近期历史失败、组件依赖图**
三因子选择子集，并强制全量执行关键安全类别。每条入选样本都带「入选原因 + 运行证据」回传；
测试快照、排除项与置信度仅在硬性校验通过后由 JSON 文件记录。

### 设计约束如何落地

- **子集选择**：`internal/selector` 取三因子并集。字段命中给 `changed_field_match`，
  依赖图沿反向边 BFS 传播给 `dependency_graph_impact`（含传播路径证据），
  30 天内历史失败给 `history_failure_recent`。
- **安全全量**：`security`/`security_authnz` 类别无条件入选；对安全样本的跳过请求会被
  拒绝并写入 `rejectedSecurityExclusions`，排除清单中永不出现安全样本。
- **跳过不等于通过**：跳过样本状态固定为 `excluded`、`ran=false`，校验门
  `skipped_samples_not_marked_passed` 防止误报通过。
- **本地 mock + 权限**：`internal/mock` 纯内存提供变更前后两份响应与差异路径；
  每次调用先校验令牌（缺失 401 / 吊销或越权 403），无权限不返回业务响应，证据写入快照。
- **校验后落盘**：`internal/artifacts` 仅在校验全部门控通过后，以「临时文件 + 原子重命名」
  写出 5 个 JSON；任一硬门失败则拒绝落盘，置信度记为 `0/invalid`。
- **置信度**：安全覆盖率 40% + 运行覆盖率 25% + 通过率 20% + 历史失败覆盖 15%。

### 目录结构

- `internal/domain`：领域类型与状态常量
- `internal/catalog`：内嵌依赖图、12 条样本（4 条安全）、历史失败、令牌
- `internal/selector`：依赖图影响传播与三因子选择
- `internal/mock`：权限校验、前后响应、JSON 路径差异
- `internal/runner`：执行入选样本并生成回传记录与快照
- `internal/validator`：硬性校验门与置信度
- `internal/artifacts`：校验通过后的原子 JSON 落盘
- `internal/httpapi`：`net/http` 服务（`GET /healthz`、`GET /samples`、`POST /select`、`POST /runs`）
- `cmd/regressionselector`：`demo` 与 `serve` 两个子命令

### 运行

```bash
go test ./...           # 单元 + 端到端测试
go run ./cmd/regressionselector demo   # 四个内置场景
go run ./cmd/regressionselector serve :8080
```

`demo` 场景：1) 合法令牌正常子集回归并落盘；2) 只读令牌权限被拒、安全项不跳过；
3) 注入稳定路径意外漂移导致校验失败、拒绝落盘；4) 安全样本跳过请求被拒绝的证据。

### 产物文件（成功运行后）

- `out/<run>/selection.json`：入选/跳过清单与逐条入选原因证据
- `out/<run>/exclusions.json`：排除项与被拒绝的安全排除请求
- `out/<run>/snapshots.json`：前后响应快照、全部差异路径、未授权差异、权限证据
- `out/<run>/run_records.json`：带状态与证据的回传记录
- `out/<run>/confidence.json`：校验门明细与置信度评分
