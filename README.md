# 废弃接口调用点迁移服务（Go 1.24，仅标准库）

本服务把多语言调用方快照中的废弃符号引用，按 **语言、包版本、发布批次** 分组。
符号引用先与本地仓库版本目录中的稳定 `symbolId` 关联，再生成可迁移建议和提醒。
人工确认按事务提交，经过 SHA-256 校验的旧调用快照与确认结果一起形成 JSON 文件快照。

## 能力对照

| 需求 | 实现 |
| --- | --- |
| 调用点按语言、包版本、批次分组 | `internal/scan`：确定性 group id，包含语言、包、`packageVersion`、`releaseBatch` |
| 符号引用关联仓库版本 | `internal/catalog`：按 `package@version` 精确解析，再按稳定 `symbolId` 取定义 |
| 事务化逐组标记迁移状态 | `POST /api/v1/migrations/confirm`：先校验全部更新，任一失败则整批回滚 |
| 人工确认 + 旧调用快照校验后落盘 | `POST /api/v1/snapshots`：要求组已确认、旧快照 SHA-256 已验证，写独立 JSON 文件 |
| 调用方升级只撤销对应提醒 | `POST /api/v1/callers/{id}/upgrade`：按稳定调用点 id 做版本差异，只撤销该调用方消失的提醒 |
| 未知参数禁止自动替换 | `internal/scan.Suggest`：仅接受同名参数或目录中的显式 `mapsTo`，其余标记人工处理 |
| 本地多语言旧版调用样例 | `mockdata`：Go、Python、Java、TypeScript 调用及两个调用方版本 |
| 符号移动后重定位旧定义入口 | 扫描结果带 `snapshotDefinition` / `resolvedDefinition` / `definitionRelocated`；`POST /api/v1/symbols/relocate` 按稳定 id 重定位 |

## 处理流程

1. `callsnapshot.Load` 读取 `mockdata/callers.json` 和每个旧调用快照，比较清单声明
   的 SHA-256；任一文件被篡改或缺失都会拒绝启动。
2. 对每条调用记录，用 `package` + `packageVersion` 找到精确仓库版本，再按
   `symbolId` 找到符号定义。只有 `deprecated` 符号会生成提醒。
3. 调用点写入分组；分组键由 `language`、`package`、`packageVersion`、
   `releaseBatch` 共同确定，避免同名包或跨批次数据混组。
4. 替换建议检查旧签名与替换签名。未知参数、缺失必需参数都令
   `automatic=false`，不会推测改名或替换值。
5. 人工确认接口校验全部组和状态后，在同一事务中更新每个组的状态历史。
6. 生成迁移快照前再次校验：所选组必须已人工确认，且指定旧调用快照已完成
   SHA-256 校验。快照内容另有 `contentSha256`，以临时文件 + rename 原子落盘。
7. 调用方升级时，重扫新版本快照，仅对同一调用方且新版本中已消失的稳定调用点
   撤销提醒。其他调用方、其他语言、同符号但不同调用点均保持不变。

## HTTP 接口

所有接口前缀为 `/api/v1`，响应均为 JSON。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查及当前计数 |
| GET | `/repositories` | 仓库、版本、符号和定义目录 |
| GET | `/symbols?repoVersion=` | 单个仓库版本的符号；也支持 `package` + `version` |
| GET | `/callers` | 调用方当前版本及所有已校验旧调用快照 |
| GET | `/call-snapshots` | 旧调用快照的 SHA-256 校验结果 |
| GET | `/call-sites` | 调用点；可按 `callerId`、`groupId`、`language`、`packageVersion`、`releaseBatch` 过滤 |
| GET | `/reminders` | 提醒；可按 `state=active`、`callerId`、`groupId` 过滤。`/alerts` 为同义入口 |
| GET | `/groups` / `/migration-groups` | 分组及迁移状态；可按 `migrationStatus`、`language`、`packageVersion`、`releaseBatch` 过滤 |
| GET | `/groups/{id}` | 单组、其调用点与提醒 |
| POST | `/groups/confirm` / `/migrations/confirm` | 事务化逐组更新迁移状态 |
| POST | `/groups/{id}/status` | 单组更新迁移状态（内部仍走同一事务校验） |
| POST | `/snapshots` | 人工确认和旧调用快照校验通过后生成迁移快照 |
| GET | `/snapshots` | 已生成快照索引 |
| GET | `/snapshots/{id}` | 读取单个 JSON 快照文件 |
| POST | `/callers/{id}/upgrade` | 切换调用方版本并精确撤销对应提醒 |
| POST | `/symbols/relocate` | 按稳定符号 id 或旧定义入口重定位到目标仓库版本 |

### 事务确认

```bash
curl -s -X POST localhost:8080/api/v1/migrations/confirm \
  -H 'Content-Type: application/json' \
  -d '{
    "actor": "alice",
    "note": "manual review completed",
    "updates": [
      {"groupId": "grp-...", "status": "confirmed"},
      {"groupId": "grp-...", "status": "in_progress"}
    ]
  }'
```

任一 `groupId` 不存在、状态非法、组重复或确认缺少备注时，整批更新不落盘。
状态值：`pending`、`in_progress`、`confirmed`、`blocked`、`dismissed`。

### 生成 JSON 快照

```bash
curl -s -X POST localhost:8080/api/v1/snapshots \
  -H 'Content-Type: application/json' \
  -d '{
    "callSnapshotId": "cs-payments-1.0.0",
    "groupIds": ["grp-..."],
    "confirmedBy": "alice",
    "note": "old call snapshot verified"
  }'
```

输出文件为 `<data>/snapshots/<snapshot-id>.json`，索引为
`<data>/snapshots/index.json`。快照内保留调用点旧定义、当前定义、迁移状态、
提醒状态及旧调用快照的校验和。

### 调用方升级

```bash
curl -s -X POST localhost:8080/api/v1/callers/payments-service/upgrade \
  -H 'Content-Type: application/json' \
  -d '{"toVersion": "1.1.0", "actor": "release-bot"}'
```

响应分别列出 `revokedReminderIds`、`retainedReminderIds` 和
`unaffectedReminderIds`。撤销记录写入 `revokedAt`、`revokedReason=caller_upgraded`
与操作人，不删除其他调用方的提醒。

### 旧定义入口重定位

```bash
curl -s -X POST localhost:8080/api/v1/symbols/relocate \
  -H 'Content-Type: application/json' \
  -d '{
    "symbolId": "go-legacy-lookup",
    "fromRepoVersion": "go-sdk-v1.4.0",
    "toRepoVersion": "go-sdk-v1.5.0"
  }'
```

也可传入旧定义入口，服务会在源版本内找到稳定符号后重定位：

```json
{
  "fromRepoVersion": "go-sdk-v1.4.0",
  "toRepoVersion": "go-sdk-v1.5.0",
  "fromDefinition": {"file": "legacy/lookup.go", "line": 31, "column": 6}
}
```

## 运行

```bash
go run ./cmd/server -addr=:8080 -data=./data
```

可选参数：

- `-catalog`：仓库版本目录，默认 `./mockdata/repositories.json`。
- `-callers`：调用方已校验快照清单，默认 `./mockdata/callers.json`。
- `-call-snapshot-root`：快照文件根目录，默认 `./mockdata`。
- `-data`：运行期状态与迁移快照目录，默认 `./data`。

首次启动会把所有调用方在当前 mock 版本上的调用扫描入 `state.json`；后续启动
复用持久化状态。删除数据目录可重新从本地 mock 初始化。

## 本地 mock 场景

- `payments-service@1.0.0` 同时包含 Go、Python、Java、TypeScript 旧调用。
- Go 调用指向 `v1.5.0`，但旧快照保存的是 `v1.4.0` 定义
  `legacy/lookup.go:31`；扫描会重定位到 `lookup/legacy.go:74`。
- Go 的 `timeout_ms`、Python 的 `legacy_hook`、Java 的 `pageToken`
  在替换签名中不存在，因此必须人工映射。
- TypeScript 的 `url`、`options` 与替换签名同名，可以有建议地自动映射。
- `payments-service@1.1.0` 移除了 Go 调用，但保留 Python、Java、TypeScript 调用；
  升级只撤销 Go 提醒。
- `analytics-service@1.0.0` 使用相同 Go/Python 废弃符号，升级 Payments 不影响它。
- 仓库目录还包含多版本符号移动、已移除符号及不同发布批次的数据。

## 目录结构

```
cmd/server/              服务入口、标志解析与优雅停机
internal/model/          仓库、符号、调用点、分组、提醒、快照领域类型
internal/catalog/        仓库版本解析、稳定符号 ID 与定义重定位
internal/callsnapshot/   调用方清单、旧调用快照加载与 SHA-256 校验
internal/scan/           分组、定义关联、参数安全建议
internal/store/          原子 JSON 状态与快照文件持久化
internal/service/        扫描编排、事务确认、快照生成、升级与重定位
internal/httpapi/        标准库 HTTP 路由、过滤与错误映射
mockdata/                多语言仓库目录、调用方清单与旧调用快照
```

## 测试

```bash
go test ./...
go test -race ./...
go vet ./...
```

覆盖点：分组键确定性、事务整体回滚、未知参数不得自动替换、旧快照篡改拒绝、
人工确认前置校验、JSON 快照校验和、升级只撤销对应提醒、稳定符号 id 重定位。
