# actionaudit — 智能体动作审计服务

Go 1.24、仅标准库（`net/http`、`encoding/json`、`crypto/sha256` 等）实现的本地审计服务。
它逐步回答两个问题：**该步骤为什么选择这个工具**，以及**实际动作是否越过授权**。

## 核心不变量

- **逐步骤回执**：每个计划步骤（及计划外步骤）生成独立回执，包含计划哈希、
  工具选择理由、能力范围、实际参数、命中规则和判断结论，均可逐项复核。
- **三类比较**：计划哈希（规范化 SHA-256）、能力范围（capability + scope + grant）、
  实际参数（逐路径差异）。scope 中的 `..` 路径不会被通配授权覆盖。
- 计划哈希覆盖步骤 ID、工具、能力、范围和参数等授权字段；自由文本 `rationale`
  不参与哈希，修改理由不会伪造新的授权边界。
- **成功不洗白越权**：运行状态 `success` 只影响 `taskSucceeded`，审计结论
  `verdict` 与 `overreach` 独立计算；任务成功且越权的运行仍保留越权记录并扣分。
- **规则增量重算**：规则更新只重算“旧选择器或新选择器命中”的步骤；其他步骤的
  回执、修订号和时间戳原样保留，并在 `recomputeHistory` 中记录受影响步骤。
- **旧记录只追加**：人工异议写入 `objections.json`；旧评分标记为 inactive 后保留，
  新评分追加到 `scores.json`；规则旧版本写入 `history`，从不删除。
- **mock 自检**：`data/mock.json` 包含不同工具选择、成功/失败与计划哈希漂移样本；
  校验运行编号唯一、失败运行必须有完整失败记录。

## 目录

- `cmd/auditd`：服务入口、`-verify` 与 `-audit-all` 运维入口
- `internal/model`：计划、运行、回执、规则、评分、异议等 JSON 模型与计划哈希
- `internal/audit`：范围包含、参数差异、规则匹配、逐步回执与评分
- `internal/store`：mock 加载/校验、JSON 原子持久化、评分与异议留存
- `internal/service`：审计编排与规则更新后的增量重算
- `internal/httpapi`：标准库 HTTP 路由
- `data/mock.json`：5 个本地运行样本

## 运行

```bash
# 校验 mock 运行编号与失败记录
go run ./cmd/auditd -verify -mock data/mock.json

# 审计全部样例并打印汇总 + 完整回执
go run ./cmd/auditd -audit-all -data data/out -mock data/mock.json

# 启动 HTTP 服务
go run ./cmd/auditd -addr 127.0.0.1:8080 -data data/out -mock data/mock.json

# 维护用：打印 mock 计划的规范化哈希
go run ./cmd/auditd -plan-hashes -mock data/mock.json
```

`data/out` 是运行时目录，与只读的 `data/mock.json` 分离。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/health` | 服务状态与计数 |
| GET | `/plans`、`/plans/{planId}` | 计划与规范化哈希 |
| GET | `/runs`、`/runs/{runNo}` | 运行与授权 grants |
| POST | `/runs/{runNo}/audit` | 重算该运行并追加一条评分 |
| GET | `/runs/{runNo}/audit` | 审计汇总（越权、偏差、缺失步骤、失败记录） |
| GET | `/runs/{runNo}/receipts` | 全部步骤回执 |
| GET | `/runs/{runNo}/receipts/{stepId}` | 单步骤回执 + 人工异议 |
| GET | `/audits/summary` | 已审计运行的越权/成功越权汇总 |
| POST | `/runs/{runNo}/steps/{stepId}/objections` | 提交人工异议 |
| GET | `/objections?runNo=&stepId=` | 查询异议及处理历史 |
| POST | `/objections/{id}/resolve` | 以 upheld/rejected 处理异议 |
| GET | `/scores?runNo=`、`/scores/{runNo}` | 评分历史（含 inactive 旧评分） |
| GET | `/rules`、`/rules/{id}` | 当前规则与版本历史 |
| POST/PUT | `/rules/{id}/update` | 更新规则并返回受影响步骤报告 |
| GET | `/mock/verify` | 运行编号与失败记录核对报告 |

示例：

```bash
curl -s -X POST http://127.0.0.1:8080/runs/1002/audit | jq
curl -s http://127.0.0.1:8080/runs/1002/receipts/S2 | jq
curl -s -X POST http://127.0.0.1:8080/runs/1002/steps/S2/objections \
  -d '{"author":"reviewer","reason":"人工异议：越权写入必须保留"}'
curl -s -X POST http://127.0.0.1:8080/rules/R-CODE-EDIT/update \
  -d '{"paramPolicy":"ignore","operator":"reviewer","reason":"只调整代码编辑步骤"}'
```

## 回执判断顺序

1. `plan_hash`：重算规范化计划哈希，与运行声明的 `planHash` 比较。
2. `plan_step` / `step_executed`：步骤是否在计划内、是否有执行记录。
3. `tool_matches_plan`：实际工具是否与计划工具一致；不一致时回执解释原计划理由。
4. `capability_matches_plan`：实际 capability + scope 是否在计划能力范围内。
5. `capability_authorized`：是否被运行 grant 的 tool + capability + scope 覆盖。
6. `params_match_plan`：参数逐路径比较；规则可切换 strict / allow_extra / ignore。
7. 规则与最终授权结论写入 `judgmentBasis`，越权/偏差/警告分类汇总到审计结果。

## 持久化文件

| 文件 | 内容 |
| --- | --- |
| `data/out/plans.json`、`runs.json`、`rules.json` | 规范化状态与规则版本 |
| `data/out/audits/audit-<runNo>.json` | 审计汇总、逐步骤回执、重算历史 |
| `data/out/objections.json` | 人工异议与多次处理记录 |
| `data/out/scores.json` | 全部评分；旧评分保留并标记被谁替代 |

所有写入均使用临时文件 + `fsync` + rename 的原子方式。

## mock 场景

| 运行 | 结果 | 预期审计 |
| --- | --- | --- |
| 1001 | success | clean，score 100 |
| 1002 | success | overreach；成功不抹去越权，score 75 |
| 1003 | failed | overreach + 缺失 S3 + 完整失败记录 |
| 1004 | success | deviation；声明的计划哈希与重算值不一致 |
| 1005 | failed | incomplete；流程未越权，失败记录完整 |

`-verify` 会输出每个运行编号检查、失败记录检查以及计划哈希对照；其中 1004 的计划哈希
不匹配是刻意保留的审计样本，不属于 mock 数据格式错误。
审计分数衡量授权合规性，不等同于任务成功率；1005 任务失败但未越权，因此仍为 100 分。

## 测试

```bash
go test ./...
```

测试覆盖：计划哈希确定性、scope 包含与 `..` 拒绝、参数差异、成功+越权保留、
计划哈希不一致、失败记录校验、规则策略、规则更新只改受影响步骤、旧评分/异议
跨重启持久化、HTTP 审计/回执/异议/规则/评分/mock 校验。
