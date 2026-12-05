# 事故知识检索服务（incidentkb）

仅依赖 Go 标准库（`net/http`、`encoding/json` 等）实现的事故知识检索服务。
核心原则：**历史事故的根因不能直接套用到新事件**。系统只输出匹配证据、
相似点与反例，根因永远需要人工确认。

## 设计约束

- 按 **症状、服务版本、时间窗** 三个维度对本地 mock 案例打分匹配。
- 按 **服务接口分组、按版本并列** 展示相似点（`similar_points`）与反例（`counter_points`）。
- 跨大版本、同症不同根因、租约过期、跨接口案例自动进入反例集合。
- **证据门控**：缺少任一关键日志时置信度为 `low`，只推荐排查步骤，
  `root_cause_confirmed` 恒为 `false`；日志齐全时为 `medium`，仍不自动确认根因。
- 每次检索的分析备注、来源快照、误匹配标记随 **回执 JSON** 落盘（原子写）。
- 核对案例的 **资源租约与失败记录**，租约在案例发生时过期会显式提示。
- 误匹配标记会让该案例降权但保留可见，并在后续结果中带 `mismatch_flagged`。

## 目录结构

```
cmd/server/main.go          服务入口（flag 配置、启动恢复误匹配标记）
internal/incident/          领域模型、版本解析、匹配引擎、证据门控、服务编排
internal/store/             JSON 文件存储（回执、误匹配标记，原子写）
internal/httpapi/           net/http 处理器与路由
data/mock_cases.json        本地 mock 案例库（同症不同根因 + 跨版本反例）
```

## 运行

```bash
go run ./cmd/server -addr :8080 -data-dir data -cases data/mock_cases.json
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 |
| POST | `/api/v1/incidents/search` | 检索相似案例，生成回执 |
| GET | `/api/v1/receipts` | 列出全部回执 ID |
| GET | `/api/v1/receipts/{id}` | 读取单条回执（含备注与来源快照） |
| POST | `/api/v1/mismatches` | 标记误匹配案例（后续降权） |
| GET | `/api/v1/cases` | 查看本地 mock 案例库 |

### 检索请求示例

```json
{
  "event_id": "EVT-1",
  "service": "payments-api",
  "service_version": "1.8.2",
  "interface": "POST /v1/charge",
  "occurred_at": "2026-11-25T10:00:00Z",
  "time_window_days": 90,
  "symptoms": [{"code": "SVC_TIMEOUT"}, {"code": "DB_POOL_EXHAUSTED"}],
  "required_logs": ["db.slow.log", "lease.audit.log"],
  "available_logs": ["db.slow.log"],
  "resource_id": "res-db-pay-01",
  "analysis_notes": "线上 P1，等待补日志"
}
```

## 匹配与评分

- 症状分：请求与案例症状码集合的 Jaccard 相似度。
- 版本分（轻量 semver，无第三方依赖）：同版本 1.0 / 同 minor 0.8 /
  同 major 跨 minor 0.5 / 不同 major 0.15。
- 时间分：案例发生时间在 `time_window_days` 内为 1，否则 0；
  窗口关闭（<=0）时取中性分 0.5。
- 综合分 = 0.5×症状 + 0.3×版本 + 0.2×时间，阈值 0.35；被误匹配标记再乘 0.5。

反例来源：

- 同接口下根因不同于该接口最高分案例（同症不同根因）。
- 主版本不兼容（接口可能存在破坏性变更）。
- 案例发生时资源租约已过期，或请求/案例接口不同。

## 落盘文件

```
<data-dir>/receipts/<receipt-id>.json   单次检索完整回执
<data-dir>/mismatch_flags.json           误匹配标记（追加、整体原子重写）
```

回执内含请求、分组结果、反例、证据门控、排查步骤、分析备注，以及每条匹配的
来源快照（URI、hash、摘录），保证结论可回溯。写入采用临时文件 + `rename`，
避免进程中断产生半文件。

## 测试

```bash
go test ./...            # 单元 + HTTP 端到端测试
go test -race ./...      # 竞态检测
go vet ./...
```

覆盖点：semver 解析与关系判定、三维评分与接口分组、同症不同根因反例、
跨接口隔离、租约过期识别、缺日志只给排查步骤且永不确认根因、
误匹配降权保留可见、回执 JSON 往返持久化。
