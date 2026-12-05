# 地区政策版本隔离检索服务（Go 1.24，仅标准库）

同一住房公积金制度在上海、北京、深圳、广州使用不同年度版本。服务按
`地区 → 查询日期生效区间 → 替代关系 → 条款处理状态` 过滤证据，保证一次回答只
使用同一地区、同一适用版本链中的条款；跨区问题强制输出“不可直接比较”，旧版本被
替代后，历史查询快照会被复核为失效并归档原因。

## 需求对照

| 题目要求 | 实现位置与行为 |
| --- | --- |
| 不同地区不同版本，检索不能混用条款 | `internal/retrieve/scope.go`：地区规范化、日期区间、双向替代链；证据只来自查询日 `applicable=true` 的版本 |
| Go 1.24 标准库服务 | `go.mod` 声明 `go 1.24`；仅使用标准库 `net/http`、`encoding/json`、`os`、`sync`、`crypto/rand` 等 |
| 按地区、生效期和替代关系过滤证据 | `ResolveScopes` 输出 `current/expired/upcoming/superseded`；`Search` 再过滤 `retracted/rejected/quarantined` 条款 |
| 按版本的服务接口并列显示适用范围 | `engine.PolicyService` 显式接口；`GET /api/v1/policies/{id}/scopes` 返回全部版本的 `ScopeView`，含状态、日期、替代引用、条款数、处理状态计数和冲突 ID |
| 查询快照归档 JSON | 每次检索/比较生成完整快照到 `archive/snapshots/snap-*.json`，并维护 `index.json` |
| 冲突来源归档 JSON | `internal/conflict` 检测重叠版本与同键取值分歧；`archive/conflicts/<id>.json` 和 `index.json` 保存双侧来源、证据 ID、处理状态与解决说明 |
| 跨区问题标出不可直接比较 | `POST /api/v1/compare` 返回 `comparison.crossRegion=true`、`comparable=false`、固定标记和逐维度并列值；数值相同也提示仍不可混用 |
| 旧版本被替换后相关答案失效 | `AddVersion` 建立双向替代链，重算受影响快照；`Recheck` 生成 `invalidated`、`invalidatedBy` 和原因，写入 `archive/invalidations.json` |
| 本地 mock 供给政策差异 | `mockdata/policies.json` 提供 4 地区、10 个种子版本、替代链、广州无链接重叠版本、待复核和已撤回条款；`mockdata/sz-hpf-2026-adjust.json` 是换版样例 |
| 保留来源、处理状态与版本 | 每条证据带 `source`、`processingStatus`、`versionId/version/versionTitle/effectiveFrom`；冲突和快照也保留完整来源 |

## 目录结构

```text
cmd/server/main.go              HTTP 服务入口与 flag 装配
internal/domain/                政策、版本、条款、证据、快照、冲突等领域类型
internal/retrieve/               日期/替代范围解析、中文评分、证据扁平化、答案与跨区比较
internal/conflict/               重叠版本与同键取值冲突检测、解决状态
internal/archive/                JSON 原子写、快照/冲突/失效/政策状态索引与读取
internal/mock/                   本地 mock JSON 加载、规范化和引用完整性校验
internal/engine/                 PolicyService 编排、查询归档、换版失效、冲突合并
internal/httpapi/                net/http 版本化路由、JSON 错误映射和访问日志
mockdata/policies.json           离线政策种子（10 个版本）
mockdata/sz-hpf-2026-adjust.json 演示用深圳 2026.2 换版载荷
scripts/demo.sh                  一键构建、启动、端到端断言
scripts/demo_check.py            演示检查器（Python 标准库）
```

## 运行与测试

```bash
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...

# 一键端到端演示（使用临时数据目录和 127.0.0.1:28097）
bash scripts/demo.sh

# 手动启动
go run ./cmd/server \
  -addr 127.0.0.1:28097 \
  -data ./data \
  -mock ./mockdata/policies.json
```

使用 Go 1.24.4 验证过；系统默认 Go 1.27 也可运行全部测试。演示脚本若检测到
`/home/hj/go124/go/bin/go` 会优先使用 Go 1.24，否则使用 PATH 中的 `go`。

服务启动后：

```bash
curl -s http://127.0.0.1:28097/healthz
curl -s 'http://127.0.0.1:28097/api/v1/policies/housing-fund-base/scopes?date=2026-12-06'
```

## HTTP 接口

所有业务接口位于 `/api/v1`，请求和响应均为 JSON。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz` | 健康检查与服务版本 |
| `GET` | `/api/v1/policies` | 返回本地 mock 制度及其全部版本 |
| `GET` | `/api/v1/policies/{policyId}` | 返回单个制度聚合 |
| `GET` | `/api/v1/policies/{policyId}/scopes?date=YYYY-MM-DD&region=CN-SH` | 并列显示所有版本的适用范围；`region` 可选 |
| `POST` | `/api/v1/retrieve` | 单区或多区检索；单区返回答案、证据、维度和过滤轨迹 |
| `POST` | `/api/v1/compare` | 跨区比较；至少两个地区，强制返回不可直接比较标记 |
| `POST` | `/api/v1/policies/{policyId}/versions` | 登记新版本，自动建立替代链、重算冲突并失效旧快照 |
| `GET` | `/api/v1/snapshots` | 快照索引及实时复核状态 |
| `GET` | `/api/v1/snapshots/{snapshotId}` | 完整查询快照，读取时重新复核替代关系 |
| `GET` | `/api/v1/conflicts` | 冲突索引（含处理状态和来源） |
| `GET` | `/api/v1/conflicts/{conflictId}` | 单个冲突完整来源与细节 |
| `POST` | `/api/v1/conflicts/{conflictId}/resolve` | 提交处理说明，将冲突置为 `resolved` 并归档 |

检索请求示例：

```bash
curl -s -X POST http://127.0.0.1:28097/api/v1/retrieve \
  -H 'Content-Type: application/json' \
  -d '{
    "policyId": "housing-fund-base",
    "date": "2026-12-06",
    "regions": ["CN-SH"],
    "question": "上海 2026 住房公积金 缴存基数 下限 上限 缴存比例"
  }'
```

跨区请求示例：

```bash
curl -s -X POST http://127.0.0.1:28097/api/v1/compare \
  -H 'Content-Type: application/json' \
  -d '{
    "date": "2026-12-06",
    "regions": ["CN-SH", "CN-SZ"],
    "question": "上海和深圳 住房公积金 缴存基数 比例 差异"
  }'
```

换版请求可直接使用仓库中的样例：

```bash
curl -s -X POST \
  http://127.0.0.1:28097/api/v1/policies/housing-fund-base/versions \
  -H 'Content-Type: application/json' \
  --data @mockdata/sz-hpf-2026-adjust.json
```

## 判定规则

- 日期按 UTC `YYYY-MM-DD` 解析，生效区间包含 `effectiveFrom` 和 `effectiveTo` 当日。
- 版本状态：`upcoming`（未到生效日）、`expired`（超过失效日）、`superseded`（链接的新版本已在查询日生效）、`current`（查询日可用且无生效中的替代）。
- `supersedes` 与 `supersededBy` 任一边都会被规范化为双向替代索引；替代必须发生在同一地区、同一制度内。
- 广州 `gz-hpf-2026-a` 与 `gz-hpf-2026-b` 日期重叠且没有替代链接，因此两版同时适用，并产生 `overlapping_versions`；同键指标 `base.lower`、`base.upper` 取值不同，再产生两条 `clause_value_mismatch`。
- 条款 `processingStatus=retracted/rejected/quarantined/withdrawn` 不作为证据；`pending_review` 保留在证据中并返回警告；`conflicted` 条款随冲突并列展示，不擅自选择一方。
- 历史时点快照在其查询日仍适用旧版本时保持 `valid`，但答案会提示该旧版本“如今已被替代”，不能当作当前依据。
- 当前日期快照引用的旧版本若已被新版本替代且新版本生效日不晚于快照日期，复核为 `invalidated`，并写入失效事件。
- 跨区比较即使某维度数值相同（例如上海和深圳最低比例均为 5%），仍返回 `comparable=false`，因为版本、生效期、来源和地区政策均不同。

## JSON 归档

`-data` 目录结构：

```text
<data>/
  policy.state.json                         换版后的制度聚合状态
  invalidations.json                        快照失效事件列表
  archive/
    snapshots/index.json                    快照元数据索引
    snapshots/snap-<timestamp>-<rand>.json  完整查询/比较响应
    conflicts/index.json                    冲突索引
    conflicts/CF-*.json                     单个冲突及双侧来源
```

所有 JSON 写入均使用“同目录临时文件 + `rename`”原子替换；归档 ID 拒绝路径分隔符和
`..`，避免目录穿越。冲突解决和换版失效会同步更新索引、完整文件与
`invalidations.json`；重启时优先加载 `policy.state.json`，并从冲突索引恢复
`resolved` 处理状态。

## 已验证内容

- `go test -count=1 ./...`：全部包通过。
- `go test -race -count=1 ./...`：全部包通过。
- `go vet ./...` 与 `gofmt -l .`：无告警、无格式差异。
- `bash scripts/demo.sh`：一键端到端演示通过，覆盖 10 个范围视图、上海/深圳检索、
  上海与深圳跨区不可比较、2024 历史时点、广州 3 个冲突归档、深圳换版、2 个快照失效、
  冲突解决 JSON 落盘和换版后新参数检索。

本服务不访问外部网络；所有政策、来源和 URL 均为本地模拟数据，不构成真实政策建议。
