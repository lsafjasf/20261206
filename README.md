# 20261206

Repository initialized for 20261206.

## pairreview：成对评审流水线（Go 1.24 标准库）

本地 mock 评审服务：每个配对正序、逆序各评估一次并记录分歧；盲评查询输出隐藏模型身份；
配对记录、偏好理由与一致性状态去重后保存到 `.data/*.json`；结论不一致一律进入人工复核，
平均分不作为稳定偏好；内置位置偏置与冗长诱导样本，并核对资源租约与来源。

```sh
go run . run                          # 执行流水线，写 .data/ 与 artifacts/pair-review-report.json
go run . check                        # 校验 .data/ 一致性（分歧路由、租约、身份封存等）
go run . serve -addr :8080            # 启动盲评 HTTP 服务（GET /api/pairs/{id} 等）
go run . query -pair pair-control-http  # 打印隐藏身份的盲评查询输出（含来源）
go test ./...                         # 单元与端到端测试
```
