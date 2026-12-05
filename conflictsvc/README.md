# conflictsvc — 多代理参数冲突协调服务

Go 1.24 纯标准库实现。多个代理对同一工具参数给出不同取值时，本服务按计划版本、
权限和数据来源生成冲突集，由人工逐项对照决策，多数票不能自动覆盖安全限制。

## 运行

```sh
go build -o conflictsvc .
./conflictsvc -addr 127.0.0.1:8080 -data data -mock   # -mock 写入本地冲突样例
```

## 概念

- **冲突集**：按 `计划版本 | 权限 | 数据来源 | 工具.参数` 聚合提案，取值不一致即成冲突集。
- **纪元（epoch）**：每次人工合并递增。合并后旧代理基于落后纪元的迟到回写被标记 `stale`，
  不计入票数，仅作证据保留。
- **安全限制**：`safety.go` 中按权限声明上限与禁止值；违规取值在对照页禁选，
  决策接口返回 409，与票数无关。
- **回退点**：每次合并前快照全部决策到 `rollback.json`，可按合并 ID 回退。

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/proposals` | 代理提交参数取值（含 `base_epoch`） |
| GET | `/batches` | 批次（计划版本）列表与当前纪元 |
| GET | `/batches/{batch}` | 对照页（HTML）；`Accept: application/json` 返回 JSON |
| POST | `/decisions` | 逐项决策，`chosen` + 必填 `rationale` |
| POST | `/merge` | 人工合并，递增纪元并留存回退点 |
| POST | `/rollback/{mergeID}` | 回退到指定合并点之前的决策快照 |
| GET | `/state` | 全量状态（调试用） |

## 数据文件

全部写入 `-data` 目录：`proposals.json`、`decisions.json`、`evidence.json`、
`rollback.json`、`merges.json`（原子替换写入）。

## 测试

```sh
go test ./...
```
