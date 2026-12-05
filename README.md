# 20261206

Repository initialized for 20261206.

## 引用失效修复流水线（citation-repair）

当旧答案中的引用链接失效时，本流水线通过本地 mock 提供镜像与重定向样本，
用多重独立证据寻找等价来源，并把修复结果投递到 `artifacts/citation-repair.json`。

### 运行

```bash
# 一键启动本地 mock、执行修复批次并写出 JSON（默认端口 46241）
go run ./cmd/repair -port 46241 -out artifacts/citation-repair.json

# 仅启动本地 mock，便于人工回读
go run ./cmd/mock -port 46241

# 单元与端到端测试
go test ./...
```

### 本地 mock 样本

- `GET /citations/<id>-old`：失效引用，返回 404/410；`healthy-current` 返回 200。
- `GET /mirror/<id>`：镜像样本，保留同一 DOI、ArticleID、发布时间与关键事实。
- `GET /redirect/<id>`：302 跳转到 `/canonical/<id>`，重定向链可完整追踪。
- `GET /sources/go124-title-similar`：标题相似诱饵，实际是 Go 1.25 预览。
- `GET /sources/partial-flaky`：稳定返回 500，验证部分失败隔离。
- `GET /query/candidates?citation_id=<id>`：可回读查询接口，并列返回候选，不做选择。
- `GET /query/sources`：返回全部候选来源。

### 证据与决策规则

- 标题相似度只用于召回，不能单独触发替换。
- 接受等价来源需要同时满足：身份标识（DOI/ArticleID/镜像键/重定向）一致、
  发布时间同日、关键事实至少吻合 2 条，且候选页面回读返回 200。
- 证据不足或候选回读失败时保留原引用并标记 `unverified`，绝不留下空链接。
- 单条候选失败只记录到 `failures`，同批次已验证的成功项不会被清除。
- 投递前按规范化 URL 对引用与替换理由去重，重复项保留审计痕迹。
