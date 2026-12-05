# Paraphrase Guard

一个纯 Go 1.24 标准库实现的同义改写服务。它把模型答案视为不可变基线，成组生成
改写，并在落盘前逐项校验受保护片段：实体、数字与承诺不得变化。

```bash
go run ./cmd/server
# open http://localhost:8080
```

数据默认写入 `./data/`，也可以指定隔离目录：

```bash
go run ./cmd/server -addr :9090 -data /tmp/paraphrase-data
go test ./...
```

## 核心行为

- **基线只读**：原始答案、输入变体、模型版本和故障定义组成 `baseline`，重跑不会替换它。
- **成组改写**：每个输入变体对应一个独立分支，各自生成、校验和记录状态。
- **受保护片段**：自动识别带数字的数值/日期、引号与 URL、英文专名，以及中英文承诺词；
  支持额外自定义保护词。校验同时检查缺失与新增的受保护片段。
- **分支重跑**：v2 通过 `branchId` 只追加目标分支的新 attempt；组级重跑默认也只选失败分支。
- **追加式历史**：每次尝试生成一个 snapshot，保留输出、校验结果、处理状态与失败原因。
- **权限化留档**：创建和重跑都会把输入变体、模型版本、故障定义和当前权限写入
  `data/archive.json`；读取时按角色可见性过滤。
- **本地 mock**：`mock-1.2` 支持同义替换、代词替换与受控语序变化，不依赖网络或第三方包。

## Web 界面

内置界面有三个并列视图：

1. **改写组**：建立组、查看不可变基线、保护片段、分支输出、校验明细和快照时间线。
2. **接口版本**：v1 与 v2 接口、响应字段、保证以及差异的并列对照。
3. **JSON 留档**：按当前角色展示变体、模型、故障定义，并可下载权限范围内的 JSON。

右上角可切换 `Admin`、`Editor`、`Viewer`。点击 `↗` 可载入一个包含故意失败分支的示例，
随后用“绕过 1 条故障”按钮验证单分支重跑。

## 权限

请求通过以下请求头确定操作者：

```http
X-Actor-Name: editor
X-Actor-Role: editor
```

| Role | 读取改写组 | 创建/重跑 | 读取留档 |
| --- | --- | --- | --- |
| `admin` | 是 | 是 | admin 可见的所有记录（含 editor 写入） |
| `editor` | 是 | 是 | 仅 editor 写入的记录 |
| `viewer` | 是 | 否 | 否 |

未知角色按 `viewer` 处理。每条留档记录保存写入时的 `permissions` 与 `visibleTo`，
因此 API 返回和下载内容都反映“当前权限”，而不是永久公开全部输入。

## JSON 文件

服务使用原子替换写入两个文件：

- `data/state.json`：运行时 schema、所有改写组、分支 attempts 和 snapshots。
- `data/archive.json`：权限化审计记录数组，包含 `inputVariants`、`modelVersion`、
  `failureDefinitions`、`ignoredFailures`、`actor`、`permissions` 与 `visibleTo`。

同一个目录可以跨重启恢复。默认单进程内存协调写入，适合本地演示与小规模内部使用；
如果要横向扩展，应把 `Store` 替换为带条件的持久化事务。

## API

两个版本都使用 JSON。v1 是稳定的组级接口，v2 增加分支寻址、attempt 历史与留档下载。

| Method | v1 | v2 |
| --- | --- | --- |
| `POST` | `/api/v1/runs` | `/api/v2/runs` |
| `GET` | `/api/v1/runs` | `/api/v2/runs` |
| `GET` | `/api/v1/runs/{runId}` | `/api/v2/runs/{runId}` |
| `POST` | `/api/v1/runs/{runId}/retry` | `/api/v2/runs/{runId}/retry` |
| `POST` | — | `/api/v2/runs/{runId}/branches/{branchId}/retry` |
| `GET` | — | `/api/v2/runs/{runId}/snapshots` |
| `GET` | `/api/v1/archive` | `/api/v2/archive` |
| `GET` | — | `/api/v2/archive/download` |

其他辅助端点：

- `GET /api/health`
- `GET /api/interfaces`：供界面并列展示的版本、端点、字段与 diff 元数据
- `GET /api/models`：本地 mock 版本
- `GET /api/permissions`：当前操作者和角色权限
- `POST /api/demo`：载入包含一个失败分支的示例

### 创建一组改写

```bash
curl -sS -X POST http://localhost:8080/api/v2/runs \
  -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: editor' \
  -d '{
    "answer": "本团队保证在 30 天内向 Acme 交付 2 个 API 模块。",
    "variants": ["正式", "简洁", "自然"],
    "modelVersion": "mock-1.2",
    "protected": ["Acme"],
    "failureDefinitions": [
      {"variant": "自然", "reason": "mock provider timeout"}
    ]
  }'
```

响应中的关键字段：

```json
{
  "status": "partial",
  "baseline": {
    "id": "base_...",
    "answer": "...",
    "protected": [{"text": "30 天", "kind": "number", "count": 1}],
    "failureDefinitions": [...]
  },
  "branches": [{
    "id": "br_...",
    "variant": "自然",
    "status": "failed",
    "currentAttemptId": "att_..."
  }],
  "snapshots": [...]
}
```

### 只重试一个失败分支

```bash
curl -sS -X POST \
  http://localhost:8080/api/v2/runs/RUN_ID/branches/BRANCH_ID/retry \
  -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: editor' \
  -d '{"ignoreFailures":["FAIL_ID"]}'
```

只会在该 branch 上追加 attempt 与 snapshot。成功兄弟分支的 attempt 数量、输出和
`baseline.id` 都不会改变。`ignoreFailures` 用于演示“故障修复后重跑”，被忽略的定义
也会进入留档。

## 代码结构

| Path | Responsibility |
| --- | --- |
| `internal/app/protected.go` | 受保护片段提取与缺失/新增校验 |
| `internal/app/generator.go` | 本地 mock、占位保护、代词/同义/语序变换 |
| `internal/app/model.go` | 基线、分支、attempt、snapshot、权限类型 |
| `internal/app/store.go` | JSON 原子持久化、权限过滤与克隆读取 |
| `internal/app/service.go` | 创建组、分支选择、重跑与留档写入 |
| `internal/app/api.go` | `net/http` 1.24 路由、v1/v2 端点与静态文件 |
| `internal/app/web/` | 嵌入式界面（HTML、CSS、原生 JS） |
| `cmd/server/main.go` | 启动、配置与优雅关闭 |

测试覆盖了受保护片段提取、改写校验、日期完整保留、代词与语序变化、基线不可变、
单分支重跑、权限化留档以及版本化 HTTP 流程：

```bash
go test ./...
go vet ./...
```
