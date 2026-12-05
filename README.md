# 设计规范检索服务（Go 1.24 · 标准库）

按「组件规则 / 版本 / 适用范围」三个维度检索设计规范证据。服务使用 Go 1.24 与
仅标准库实现 `net/http` 服务、可追溯检索管线、设计稿引用与版本快照校验，并在
校验完成后写出 JSON 文件快照；本地 mock 覆盖移动端与桌面端差异、组件改版旧说明
失效、相似组件隔离、版本切换后适用页面重新核对等场景。

## 需求与实现对照

| 需求要点 | 实现位置 | 可验证产物 |
| --- | --- | --- |
| 区分组件规则、版本、适用范围 | `internal/domain/model.go`（`Component/Evidence/VersionSnapshot/Page`，证据带 `version`、`platforms`、`pages`） | `internal/dataset/data/*.json` |
| Go 1.24 标准库服务 | `go.mod`（`go 1.24`，无第三方依赖）、`cmd/server/main.go`、`internal/api/api.go`（`net/http` + 方法路由） | `scripts/demo.sh` 实跑 HTTP |
| 按组件标识 + 发布日期过滤证据 | `internal/retrieve/retrieve.go` 阶段 1/2：精确 `component_id` + `released_at <= as_of` | `artifacts/retrieval/retrieval-report.json` 六个场景 |
| 可追溯输出规范摘录与失效项 | 每条结果携带 `evidence_id/version/released_at/source(path,section,sha256)` 与分级 `current/expired`；`internal/trace` 记录六阶段 | `artifacts/trace.jsonl`、报告内 `trace` |
| 设计稿引用 + 版本快照校验后形成 JSON 快照 | `internal/validate/validate.go`（组件/版本/资源存在性/SHA-256/摘要封印）、`internal/snapshotbuild/builder.go` | `artifacts/snapshots/design-spec-snapshot.json` + `.sha256`、`artifacts/validation/validation-report.json` |
| 组件改版后旧说明过期 | button `1.0.0→1.4.0→2.0.0`、icon-button `1.1.0→1.2.0` 等发布/失效链，`expires_at/superseded_by` | 检索报告 `expired_items` |
| 相似组件不能自动共用规则 | 检索只认精确 id；`similar_to` 仅作元数据，相似证据进入 `filtered_out: similar_component_not_shared`；有专项测试 | `retrieve-icon-button-isolation` 场景、`internal/retrieve/retrieve_test.go` |
| 本地 mock 给出移动端/桌面端差异 | `internal/mockgen/evidence*.go`：同规则键在 `mobile/desktop` 的不同取值；`PlatformDiff` | `artifacts/http/platform-diff-button.json`、mobile/desktop 检索响应 |
| 版本切换后适用页面重新核对 | `internal/recheck/recheck.go`：按页面精确绑定比对版本差异，生成逐项核对清单 | `artifacts/recheck/version-switch-recheck.json` |

## 目录结构

```
cmd/genmock/      生成本地 mock 语料（JSON + SVG 设计稿资源 + 规范源文档）
cmd/snapshot/     一次性管线：检索场景 → 校验 → 重核 → 写 JSON 快照
cmd/server/       Go 标准库 HTTP 服务（默认 :8080，可用 -addr 调整）
internal/domain/   领域模型与日期语义
internal/dataset/  内嵌 data/ 的加载器与资源读取
internal/mockgen/  mock 语料唯一事实源（版本时间线/页面/设计稿/快照）
internal/retrieve/ 精确过滤、日期分级、平台对比、版本规则 diff
internal/validate/  设计稿引用与版本快照校验
internal/recheck/  版本切换后的页面重核清单
internal/snapshotbuild/ JSON 报告/快照写入与 SHA-256 封印
internal/pipeline/  CLI 与 HTTP 共用的编排与不变量校验
internal/api/       HTTP 路由与处理器
internal/trace/    结构化处理轨迹（内存 + JSONL）
internal/versionx/  极简语义版本比较
scripts/demo.sh    一键：格式/vet/测试/生成/快照/起服务/curl 断言
artifacts/         管线产物（报告、快照、trace、HTTP 响应样例）
```

## 本地 Mock 时间线（as-of = 2026-12-06）

| 组件 | 版本链（发布 → 失效） | 关键差异 |
| --- | --- | --- |
| `button` | `1.0.0`(2024-03-01 → 2025-09-01)；`1.4.0`(2025-09-01 → 2026-01-15)；`2.0.0`(2026-01-15，当前)；`2.1.0` 预览(2027-06-01) | 移动触控 40→44→**48dp**、圆角 8→**12dp**；桌面高 32→**36px**、圆角 6→**8px**；结算移动页吸底通栏 56dp |
| `icon-button` | `1.1.0`(2025-05-10 → 2025-11-20)；`1.2.0`(2025-11-20，当前) | 移动命中 40→**48dp**/图标 24dp；桌面盒子 28→**32px**/图标 16px；强制无障碍名称 |
| `switch` | `3.0.0`(2025-08-01 → 2026-03-01)；`3.1.0`(2026-03-01，当前) | 移动轨道 52→**56dp**；桌面 40×22→**44×24px**；150ms 动画 + 键盘 |
| `tabs` | `2.3.0`(2026-02-10，当前) | 移动最小宽 72dp/高 44dp 可滚动；桌面内边距 16px/高 40px；tablist 语义 |
| `segmented-control` | `1.0.0`(2025-11-01 → 2026-04-01)；`1.0.4`(2026-04-01，当前) | 与 `tabs` 相似但独立标识；移动分段高 36→40dp、圆角 6→8dp |

设计稿 fixtures 刻意包含三类坏引用，用于演示校验闭环：`REF-011` 引用不存在的
`switch@9.9.9`（`unknown_version`）、`REF-020` 资源校验和不符（`checksum_mismatch`）、
`REF-030` 资源缺失（`asset_missing`）；`REF-010` 引用已过期的 `button@1.4.0`
产生 `referenced_version_expired` 警告；快照 `SNAP-tabs-2.3.0-tampered` 摘要被篡改。

## 快速开始

前置：Go 1.24+（开发机实测 Go 1.27 可直接构建 `go 1.24` 模块），仅用标准库，无需联网依赖。

```bash
# 1) 重新生成 mock 语料到 internal/dataset/data（已随仓库生成，可跳过）
go run ./cmd/genmock

# 2) 运行测试与静态检查
gofmt -l main.go cmd internal
go vet ./...
go test ./... -count=1

# 3) 运行检索/校验/重核管线，写出 artifacts/ 下全部 JSON 快照与 trace
go run ./cmd/snapshot --as-of=2026-12-06 --out artifacts

# 4) 启动 HTTP 服务
go run ./cmd/server -addr :8080 -artifacts artifacts

# 5) 一键全流程（含动态端口起服务与状态码断言，响应样例落 artifacts/http/）
./scripts/demo.sh
```

## HTTP API（`net/http`，JSON）

| 方法与路径 | 说明 | 关键参数 |
| --- | --- | --- |
| `GET /healthz` | 健康检查与版本/语料计数 | — |
| `GET /api/v1/components` | 组件清单及各自版本 | — |
| `GET /api/v1/components/{id}` | 单组件与版本列表 | 路径 `id` 为精确组件标识 |
| `GET /api/v1/retrieve` | 核心检索：摘录 + 失效项 + 过滤说明 + 轨迹 | `component_id`（必填，精确）、`as_of=YYYY-MM-DD`（默认今天）、`platform=mobile|desktop`、`version`（可选精确钉版） |
| `GET /api/v1/platform-diff` | 同版本移动端/桌面端规则差异 | `component_id`、`version`（默认当前版本） |
| `GET /api/v1/pages/recheck` | 版本切换后适用页面重核清单 | `component_id`、`from`、`to`（均必填）、`as_of` |
| `GET /api/v1/validate/drafts` | 设计稿引用校验报告 | `as_of` |
| `GET /api/v1/validate/snapshots` | 版本快照摘要/封印校验报告 | `as_of` |
| `GET /api/v1/snapshot` | 内存构建完整 JSON 快照文档（不落盘） | `as_of` |
| `POST /api/v1/snapshots/build` | 跑完整管线并写 `artifacts/snapshots/design-spec-snapshot.json` + `.sha256` | `as_of`、`artifact_dir`（默认启动参数） |

示例：

```bash
curl 'http://127.0.0.1:8080/api/v1/retrieve?component_id=button&as_of=2026-12-06&platform=mobile'
curl 'http://127.0.0.1:8080/api/v1/retrieve?component_id=icon-button&as_of=2026-12-06'
curl 'http://127.0.0.1:8080/api/v1/pages/recheck?component_id=button&from=1.4.0&to=2.0.0'
```

未知组件返回 `404` 且错误体列出已知标识；缺 `component_id` 或日期/平台非法返回 `400`。

## 产物说明

- `artifacts/snapshots/design-spec-snapshot.json`：校验完成后的 consolidated JSON 快照，含组件注册表、六个检索场景（完整结果与轨迹）、平台差异、校验报告、版本切换重核报告、伴随产物清单与自摘要 `digest`；`design-spec-snapshot.json.sha256` 为文件级校验和（`cd artifacts/snapshots && sha256sum -c design-spec-snapshot.json.sha256`）。
- `artifacts/retrieval/retrieval-report.json`：六场景检索报告（当前摘录、失效项、被过滤记录及原因、阶段轨迹、计数）。
- `artifacts/validation/validation-report.json`：7 条设计稿引用与 6 个版本快照的逐项校验（checks/issues/期望与实际摘要）。
- `artifacts/recheck/version-switch-recheck.json`：button `1.4.0→2.0.0` 影响的 3 个绑定页面（2 个需重核、1 个已在目标版本）与 7 条可执行核对项。
- `artifacts/trace.jsonl`：管线与各检索阶段的结构化轨迹（每行一个 Step，含 `trace_id/seq/stage/action/count/detail`）。
- `artifacts/http/*.json` 与 `*.status`：`scripts/demo.sh` 对真实 HTTP 服务的响应样例与状态码。

## 关键语义（不变量）

1. **精确标识**：检索仅匹配 `evidence.component_id == query.component_id`；名称相似或 `similar_to` 关系绝不产生规则继承，相似组件证据以 `similar_component_not_shared` 记入 `filtered_out`。
2. **发布日期过滤**：仅 `released_at <= as_of` 的证据进入后续分级；未发布版本（如 `button@2.1.0` 计划 2027-06-01）在 2026-12-06 被排除，在 2027-07-01 可见。
3. **失效分级**：`expires_at <= as_of`（或被 `superseded_by` 链取代）的证据进入 `expired_items` 并附失效原因；回溯历史时点可复现当时的当前/失效状态。
4. **范围显式**：平台按证据 `platforms` 精确过滤；页面级规则通过 `pages` 标注（如结算移动 CTA 仅作用于 `page-checkout-mobile`）。
5. **校验先于快照**：只有完成引用与快照校验后才生成 JSON 快照；负向 fixture 的错误是报告内容而非管线崩溃，管线内置不变量会断言这些故障被正确识别。
6. **切换重核**：重核只遍历与切换组件**精确绑定**的页面；仅绑定相似组件（如 `page-profile` 只绑 `icon-button`）的页面不会被 button 切换波及；已在目标版本的页面标记 `already_on_target`。

## 测试覆盖

- `internal/retrieve/retrieve_test.go`：相似隔离、日期/失效时间线、平台取值差异、错误码与来源溯源。
- `internal/validate/validate_test.go`：三类坏引用 + 过期警告、5 个有效快照摘要/封印重算、篡改快照检出。
- `internal/recheck/recheck_test.go`：button 切换的页面范围与 7 条核对项、icon-button 切换不波及桌面结算页。
- `internal/pipeline/pipeline_test.go`：临时目录完整落盘、sidecar 校验、6 场景与不变量。
- `internal/api/api_test.go`：`httptest` 覆盖健康/组件/检索 404/400/重核/校验/POST 落盘。

> 说明：`artifacts/result.json`、`artifacts/workspace.json` 为任务运行环境维护的元数据，不属于本服务产物。
