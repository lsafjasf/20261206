# PDF 批注重定位服务

多人对同一份 PDF 添加批注后，文档改版会导致段落编号与引用错位。本服务基于
**页面 + 文本哈希 + 批注版本** 对旧批注重新定位，按版本并排展示「旧批注 ↔ 当前段落」，
并把每一批次的冲突、处理人和历史位置以 JSON 文件落盘。无法唯一匹配的批注一律保留
原文并标记为待人工确认。仅使用 Go 1.24 标准库，数据由本地确定性 mock 提供。

## 匹配规则

对每条批注，取其原始段落的归一化 SHA-256 文本哈希，在目标版本中按以下优先级匹配：

1. **同页唯一哈希命中** — 页面提示仍有效，直接重定位；
2. **跨页唯一哈希命中** — 段落编号因插入/删除而移动，重定位到新页；
3. **多个哈希命中或仅有模糊命中（相似度 ≥ 0.85）** — 不自动移动，保留原文并给出候选，
   状态置为 `pending_confirmation`；
4. **完全无命中（段落已删除）** — 保留原文、无候选、待确认。

同一批次中若多条批注落到同一目标段落，全部标记为冲突（`conflict: true`）并保持待确认。
扫描版（OCR）页面的文本哈希不可信，任何条目都不会在扫描版上自动重定位，只产生带
`scanned` 标记的模糊候选。

## 权限模型

身份通过 `X-User-ID` 请求头提供，角色来自 mock 用户目录：

| 角色 | 用户 | 能力 |
| --- | --- | --- |
| 协调人 coordinator | `carol` | 查看所有版本（含扫描版）、执行重定位、人工确认、查看批次 |
| 评论人 reviewer | `alice` `bob` `dave` | 查看数字版/重排版与批注，不能执行重定位/确认，不能访问扫描版 |

缺少 `X-User-ID` 返回 `401`；已认证但越权返回 `403`。

## HTTP 接口

所有接口以 `/api` 为前缀，写操作要求协调人角色。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/health` | 健康检查（无需身份） |
| GET | `/documents/current` | 当前文档与版本序列 |
| GET | `/versions` | 可见版本列表（自动过滤无权访问的扫描版） |
| GET | `/versions/{id}` | 单个版本的页面与段落 |
| GET | `/annotations` | 全部批注（含状态、候选、历史位置） |
| GET | `/annotations/{id}` | 单条批注 |
| GET | `/compare/{versionID}` | 按版本并排显示旧批注与当前段落 |
| POST | `/relocations` | 提交重定位批次，请求体 `{"fromVersion","toVersion"}` |
| GET | `/batches` | 批次列表 |
| GET | `/batches/{id}` | 单个批次（冲突、处理人、历史位置） |
| POST | `/confirmations` | 人工确认待处理批注，请求体 `{"annotationId","versionId","paragraphId"}` |

## 目录结构

```
cmd/annotator/          程序入口
internal/model/         领域模型
internal/textutil/      文本归一化、SHA-256 哈希、rune 级相似度
internal/mock/          确定性 mock：数字版 v1、重排版 v2、扫描版 v3 与批注
internal/relocate/      重定位引擎（同页/跨页哈希、模糊候选、冲突检测）
internal/store/         内存索引 + 每批次一个 JSON 文件
internal/auth/          角色与版本/操作级权限
internal/server/        net/http 路由与处理器
data/samples/           重排版、扫描版页面样本（JSON）
data/examples/          批次 JSON 示例
data/batches/           运行期批次落盘目录
```

## 运行与测试

```bash
go test ./...
go run ./cmd/annotator -addr :8080 -batch-dir data/batches
```

调用示例：

```bash
# 协调人执行 v1 -> v2 重定位
curl -s -X POST localhost:8080/api/relocations \
  -H 'X-User-ID: carol' -H 'Content-Type: application/json' \
  -d '{"fromVersion":"doc-1-v1","toVersion":"doc-1-v2"}'

# 评论人查看并排视图（扫描版 v3 会被拒绝）
curl -s -H 'X-User-ID: alice' localhost:8080/api/compare/doc-1-v2

# 协调人确认一条待处理批注
curl -s -X POST localhost:8080/api/confirmations \
  -H 'X-User-ID: carol' -H 'Content-Type: application/json' \
  -d '{"annotationId":"ann-2","versionId":"doc-1-v2","paragraphId":"v2-p6"}'
```

## Mock 场景覆盖

- `ann-1` 付款条款：插入新条款后编号 2 → 3，同页哈希唯一命中，自动重定位；
- `ann-2` 争议条款：文本被编辑，哈希失效，模糊候选待确认；
- `ann-3` 附录条款：v2 中段落重复，出现两个哈希命中，歧义待确认；
- `ann-5`/`ann-6`：两条批注同指生效条款，目标段落冲突；
- `ann-8` 旧数据条款：v2 已删除该段，无候选、保留原文；
- v3 扫描版：OCR 噪声（如「义务→义力」）导致哈希全部失效，仅模糊候选且权限受限。
