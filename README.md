# localesvc

Go 1.24 纯标准库实现的多语言区域格式服务。针对多语言界面中数字、日期、金额因
区域格式产生的歧义，按语言与地区检查生成内容，并以版本化方式并列保留原值与
本地化结果。

## 能力

- 按 BCP 47 风格标签（`zh-CN`、`de-DE`、`en` 等）选择规则，支持
  精确标签 → 仅语言 → 默认标签三级回退。
- 支持 `number`、`percent`、`currency`、`date`、`datetime` 五类字段。
- 数字与金额基于十进制字符串定点四舍五入，不引入浮点误差。
- 日期时间按规则中的 IANA 时区转换后渲染，回放结果确定性可复现。
- 规则全部声明在 JSON 中，新增区域无需改代码。
- 仅依赖 Go 标准库（`encoding/json`、`net/http`、`time` 等），无第三方模块。

## 运行与测试

```bash
go test ./...
go run ./cmd/localesvc \
  -rules testdata/rules/rules.json \
  -replay testdata/replay/samples.json \
  -store data/entries.json \
  -addr :8080
```

> 若环境 `/tmp` 空间不足，可指定 `TMPDIR=$PWD/.tmp` 后再运行。

## HTTP 接口

| 方法与路径 | 作用 |
| --- | --- |
| `POST /v1/check` | 批量按语言/地区检查字段，并列返回 `raw` 与 `localized` |
| `POST /v1/entries/{id}/revise` | 人工修订，旧值保留为历史版本，新版本标记 `manual` |
| `POST /v1/recompute` | 规则变化后按 `locales`/`kinds` 选择性重算 |
| `GET /v1/entries/{id}/history` | 查看条目完整版本链 |
| `POST /v1/replay` | 本地 mock 回放，先核对调用方 ID 与运行编号 |

检查请求示例：

```json
{"fields":[{"id":"amt","locale":"de-DE","kind":"currency","raw":"1234.5"}]}
```

回放请求示例（`callerId`、`runNumber` 与样本集不一致时返回 `409`）：

```json
{"callerId":"billing-ui","runNumber":"RUN-20261206-001"}
```

## 关键设计

- 版本化保存：每次自动格式化或人工修订都追加一条 `Version`，`current` 指针
  指向最新版本，历史永不覆盖；仓库经临时文件 + rename 原子写盘。
- 人工修订例外：当前版本 `manual=true` 的条目在重算时进入 `skippedManual`，
  禁止被全局格式批量覆盖。
- 选择性重算：`RecomputeScope` 按标签与字段类型缩小影响面，仅命中且输出真正
  变化的条目才产生新版本，输出不变记为 `unchanged`。
- 回放核对：样本同时断言本地化文本、时区（`expectZone`）与货币代码
  （`expectCurrency`），并强制校验调用方与运行编号。

## 目录结构

```
cmd/localesvc/        HTTP 入口与 handler
internal/locale/      标签解析、规则模型、数字/日期/货币格式化引擎
internal/store/       版本化条目仓库与 JSON 原子落盘
internal/service/     检查、人工修订、选择性重算编排
internal/replay/      本地 mock 回放与调用方/运行编号核对
testdata/rules/       区域规则 JSON（zh-CN/en-US/de-DE/ja-JP）
testdata/replay/      时区与货币回放样本
```
