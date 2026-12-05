# 20261206

Repository initialized for 20261206.

## CSV 导入审批服务

Go 1.24 标准库实现的 CSV 导入前处理服务：自动识别字符编码与分隔符，带检查点的
审批入口可切换解析预览，识别依据与人工确认归档为 JSON；表头映射变化后旧预览失效，
坏行单独隔离。运行时零第三方依赖（GBK 解码表在构建期由系统 charmap 生成并内嵌）。

### 能力

- 编码识别：BOM 检测（UTF-8/UTF-16LE/UTF-16BE）、严格 UTF-8 校验、GBK 字节对
  合法性启发式，输出评分与可读理由（`internal/sniff`）。
- 分隔符识别：对 `, ; \t | :` 在样例行上统计字段数分布，以一致性为主、多字段
  为辅评分；CSV 引号感知，嵌套引号和引号内分隔符不会造成列错位。
- 检查点预览：每次自动检测或人工切换编码/分隔符都生成不可变检查点，旧检查点标记
  `stale`，预览版本号递增。
- 表头映射：每列独立保留 `version`、`processStatus`（处理状态）与 `state`（状态）；
  表头识别变化只让对应列失效，未变化列的映射与确认状态保留。
- 坏行隔离：字段数不一致、引号无法恢复、解码出现 `U+FFFD` 的行进入独立 JSON
  隔离文件，不影响其他行预览。
- 归档：会话（证据、检查点、确认记录、列状态）与坏行分别原子写入 JSON 文件。

### 目录

- `cmd/gencharmap`：构建期从 `/usr/share/i18n/charmaps/GBK.gz` 生成 GBK 解码表。
- `cmd/genmock`：构建期用 `iconv` 生成本地混合编码/嵌套引号夹具。
- `cmd/server`：`net/http` 服务入口。
- `internal/charmap`：纯标准库 GBK 解码与非法字节统计。
- `internal/sniff`：编码与分隔符识别。
- `internal/csvio`：带坏行隔离的 CSV 解析。
- `internal/session`：检查点、列版本、审批工作流。
- `internal/store`：JSON 归档（写临时文件后重命名）。
- `internal/mockapi`：本地 mock 夹具读取。
- `internal/httpapi`：HTTP 路由与错误映射。

### 构建与运行

```sh
make generate   # 重新生成 GBK 表与 testdata/mock 夹具（仅构建期需要 iconv）
make test
make run        # 默认 :8080，mock=testdata/mock，archive=data/archive
```

### HTTP 接口

- `GET  /api/mocks` 列出本地 mock 文件
- `POST /api/sessions` `{"file":"orders_gbk.csv"}` 建会话并自动识别
- `GET  /api/sessions/{id}` 查看会话、证据、列、当前预览
- `POST /api/sessions/{id}/reparse` `{"encoding":"gbk","delimiter":","}` 切换解析并生成检查点
- `GET  /api/sessions/{id}/checkpoints` 检查点历史
- `PUT  /api/sessions/{id}/columns/{index}` `{"mappedField":"name"}` 列映射（仅该列版本/状态变化）
- `POST /api/sessions/{id}/columns/{index}/confirm` 确认单列
- `GET  /api/sessions/{id}/badrows` 隔离坏行
- `POST /api/sessions/{id}/approve|reject` 审批
- `GET  /api/archives/{id}` 归档路径与审计信息
