# dedupcluster — 评测集近似重复样本去重簇受理服务（Go 1.24，仅标准库）

评测集中大量近似重复样本会让同一能力被反复计分，夸大模型表现。本服务按
**语义指纹 + 来源关系**把样本聚成重复簇，通过**流程化受理入口**推进：
每簇保留代表样本，并把**语言、权限等能力差异拆成独立变体组 / 独立簇**；
簇版本、剔除理由与原始映射在差异保留后以 JSON 原子持久化。新样本加入时
只更新受影响簇；内置本地 mock 承载近义改写，并完整保留差异范围、处理
状态与来源。

## 需求 → 实现对照

| 任务要求 | 落地位置与机制 |
| --- | --- |
| Go 1.24 标准库服务 | `go.mod` 声明 `go 1.24`，零第三方依赖；仅用 `net/http`（Go 1.22+ 方法路由）、`embed`、`crypto/sha256`、`hash/fnv`、`encoding/json` 等 |
| 语义指纹形成重复簇 | `internal/fingerprint`：文本规范化（小写/去标点/空白折叠）、Latin 词特征 + 汉字 unigram/bigram、SHA-256 精确哈希、64 位加权 SimHash、Dice 重合度与混合评分；`internal/cluster/ingest.go` 逐簇比对 |
| 来源关系形成重复簇 | `model.Source`（`kind/ref/batch/agentId/requestId/parentId`）；改写血缘 `parentId` 是强候选信号，同来源 `ref` 配合文本下限为弱信号；每个成员记录 `linkedBy` 信号 |
| 流程推进的受理入口 | `POST /v1/intake/samples`、`POST /v1/intake/sample`：阶段 `received → fingerprinted → clustered → finalized`，返回 `stageTrace`；`autoDecide:false` 停在 `proposed`，再由决策接口推进 |
| 保留代表样本 | 每个变体组按「来源权重 → 最早受理 → 文本信息量 → ID」选代表；`POST /v1/clusters/{id}/representative` 可人工改选，旧代表记 `superseded_by_representative` |
| 拆出差异 | 以 `VariantKey = 语言 \| 排序后权限集` 划分变体组；决策 `split_variants` 把差异组拆成新簇并改写映射；`Differences` 报告 language/permissions 两个轴 |
| 不隐藏语言/权限差异 | **硬不变量**：不同 `VariantKey` 的样本永远不会作为同组重复被剔除，而是 `retained_variant`；去重后评测集每个变体组恰好一个代表；`/v1/stats` 给出 `byLang`、`byPerms` 覆盖。见 `internal/cluster/service_test.go` 两个专项测试 |
| 簇版本 / 剔除理由 / 原始映射持久化 | `data/clusters.json`（`nextClusterSeq` + 簇 `version`/`events` 历史 + `mappings` 原始映射）、`data/samples.json`、`data/rewrites.json`；临时文件 + `fsync` + `rename` 原子写 |
| 新样本只更新受影响簇 | 受理结果返回 `affectedClusterIds`；只有命中簇自增 `version` 并追加事件；测试断言未命中簇的版本、`UpdatedAt`、事件数、成员数完全不变 |
| 本地 mock 承载近义改写 | `internal/rewrite`：确定性同义词替换 + 中英短语表，行为 `paraphrase/exact/lang_shift/perm_shift/fail`；每条 `RewriteRecord` 含 `diffScope`（差异维度、token/权限增删、相似度）、`status`（ready/failed）、`source` 血缘，并持久化到 `rewrites.json` |

## 目录结构

```
cmd/server/main.go            服务入口：-addr / -data / -seed，优雅停机
internal/model                 领域类型、变体签名、状态/理由枚举
internal/fingerprint           规范化、特征、SHA-256、SimHash、Dice 评分
internal/store                 JSON 原子持久化（temp + fsync + rename）
internal/rewrite               本地近义改写 mock、差异范围计算与台账
internal/cluster               受理流水线、候选匹配、聚类/拆分、版本与映射
internal/api                   HTTP 路由、JSON 契约、/status 看板（embed）
internal/seed                  内置 10 样本夹具（4 簇，覆盖全部差异轴）
scripts/demo.sh                端到端演示 + 断言
```

## 快速运行

```sh
go run ./cmd/server -addr 127.0.0.1:8080 -data data -seed
# 状态看板：http://127.0.0.1:8080/status
# 状态数据：http://127.0.0.1:8080/v1/status.json
```

`-seed` 会载入内置夹具（重复提交相同 ID 与内容是幂等的）。不使用 `-seed`
时从空状态启动，可直接用下面的接口受理自己的评测样本。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz` | 健康检查 |
| `GET` | `/status` | 中文状态看板（5 秒轮询 `/v1/status.json`） |
| `POST` | `/v1/intake/sample` | 受理单条样本（body 为样本对象，`autoDecide` 默认 `true`） |
| `POST` | `/v1/intake/samples` | 批量受理 `{"samples":[...],"autoDecide":...}`，返回每条结果与 `affectedClusterIds` |
| `POST` | `/v1/intake/rewrite` | 取已受理样本 → 调本地 mock 改写 → 把改写结果作为带来源血缘的子样本入簇；mock 失败返回 422 |
| `POST` | `/v1/mock/rewrite` | 只调用 mock（可传 `text/lang/perms/behavior`，或传 `sampleId` 由服务补全） |
| `GET` | `/v1/mock/rewrites` | mock 改写台账（差异范围/状态/来源） |
| `GET` | `/v1/clusters` | 全部簇摘要（含版本、成员、变体组、差异、事件历史） |
| `GET` | `/v1/clusters/{id}` | 单个簇详情 |
| `POST` | `/v1/clusters/{id}/decision` | 受理决策：`{"action":"confirm"}` 确认保留/剔除；`{"action":"split_variants","variantKeys":[...]}` 拆出差异组（默认拆所有非主变体组） |
| `POST` | `/v1/clusters/{id}/representative` | 人工改选代表 `{"sampleId":"...","actor":"..."}` |
| `GET` | `/v1/mapping` | 原始映射：每个原始样本 ID → 簇/变体签名/角色/处置/剔除理由/簇版本 |
| `GET` | `/v1/eval-set` | 去重后评测集：每个变体组恰好一个保留代表 |
| `GET` | `/v1/stats` | 样本/簇/变体/剔除统计、语言与权限覆盖、mock 状态计数 |
| `GET` | `/v1/status.json` | 看板聚合数据 |
| `GET` | `/v1/samples/{id}` | 单样本及其映射 |

错误码：400 参数/动作错误；404 样本或簇不存在；409 同 ID 不同内容、
对已拆组再次拆分；422 mock 改写失败；500 持久化等内部错误。

### 受理请求示例

```bash
curl -s -X POST localhost:8080/v1/intake/samples -H 'Content-Type: application/json' -d '{
  "autoDecide": false,
  "samples": [
    {"id":"q1","text":"如何重置账户密码？","lang":"zh","perms":["account:read"],
     "source":{"kind":"dataset","ref":"zh-support"}},
    {"id":"q2","text":"How do I reset my account password?","lang":"en","perms":["account:read"],
     "source":{"kind":"mock_rewrite","ref":"local-rewrite-mock/v1","parentId":"q1"}}
  ]
}'

# 查看簇：语义相近 + 来源血缘聚为一簇，但 zh/en 两个变体组各自保留代表
curl -s localhost:8080/v1/clusters | python3 -m json.tool

# 决策：把语言差异拆成独立簇（也可 confirm 保留在同簇的多个变体组）
curl -s -X POST localhost:8080/v1/clusters/clu-0001/decision \
  -H 'Content-Type: application/json' -d '{"actor":"operator","action":"split_variants"}'
```

## 状态与判定模型

- 样本阶段：`received → fingerprinted → clustered → finalized`（`autoDecide:false`
  时停在 `clustered`，决策后 `finalized`）。
- 簇状态：`proposed`（聚类提案，推荐代表与理由已生成）→ `finalized`（受理
  决策完成；拆分产生的新簇直接为 `finalized`）。
- 成员角色 / 处置：
  - `representative` / `retained`：主变体组代表，进入评测集；
  - `variant_representative` / `retained_variant`：语言或权限差异组代表，
    同样进入评测集；
  - `duplicate` / `excluded`：同变体组内被剔除的近似重复，必带理由。
- 剔除理由：`exact_normalized_text`、`near_semantic_fingerprint`、
  `source_rewrite_lineage`、`source_same_document`、
  `superseded_by_representative`、`manual_exclusion`。

### 指纹与聚类阈值

- 文本规范化后：Latin/数字按词取特征；汉字取单字 + 邻接二元组；特征集计算
  Dice 系数，特征多重集做加权 64 位 SimHash。
- 混合 `Score = 0.7*Dice + 0.3*SimHashSimilarity`；`Score ≥ 0.60` 或精确哈希
  一致判定为文本近重复（夹具中标定：轻度改写 0.66–0.88，无关样本 ≤ 0.35）。
- 候选簇资格（满足其一）：精确哈希；文本近重复；新样本 `source.parentId`
  指向该簇成员（改写血缘，跨语言重写由此入簇）；同 `source.ref` 且文本分
  ≥ `0.45`。候选按强度排序选最佳簇。
- **变体轴优先于合并**：入簇后先算 `VariantKey`；同键才参与「选一代表、
  其余剔除」，异键只新增变体组并保留代表。因此指纹再相似，语言/权限不同
  也不会产生剔除记录。

## 持久化文件（`-data` 目录）

- `samples.json`：全部受理样本（含指纹、阶段、来源、时间戳）。
- `clusters.json`：`{nextClusterSeq, clusters[], mappings[]}`。每个簇含
  `version`（每次成员加入/改选/决策/拆分自增）、append-only `events`
  （含产生该版本的动作、操作人、明细、受影响样本）、成员、变体组、差异报告；
  `mappings` 是原始样本 ID → 当前簇/变体/角色/处置/理由/簇版本的索引。
- `rewrites.json`：mock 改写台账 `{nextSeq, records[]}`，记录差异范围、
  处理状态与来源。
- 所有写入为同目录临时文件 → `Write` → `Sync` → `Rename`（并 fsync 目录），
  崩溃不会产生半写 JSON；启动时从文件重建索引并按簇成员对账映射。

## 测试与演示

```sh
go test ./...                 # 全部单元 + HTTP 端到端测试
go test -race ./...           # 含竞态检测
go vet ./...
bash scripts/demo.sh          # 一键端到端演示（默认端口 39437，可用 PORT= 覆盖）
```

`scripts/demo.sh` 会构建并启动 `-seed` 服务，然后用 python3 断言：种子统计
（10 样本/4 簇/7 保留/3 剔除，语言覆盖 zh=5、en=2）、增量仅 `clu-0004`
版本变化、提案簇经 mock 语言/权限改写后出现 3 个变体组、`split_variants`
拆出 2 个新簇、评测集恰好 10 个代表且包含三个订单能力变体、映射理由完整、
mock 台账两条记录分别为 `language`/`permissions` 差异、落盘 JSON 为
7 簇 / 15 映射。演示数据保留在打印的 `mktemp -d` 目录中可供检查。

## 设计边界

- 仅使用 Go 1.24 标准库，不访问网络；mock 改写是确定性的规则引擎，可复现。
- 服务内互斥锁保护状态；HTTP 处理器返回深拷贝快照，测试可 `go test -race`。
- 相同样本 ID + 相同内容重复提交幂等返回既有映射且不增版本；同 ID 不同内容
  返回 409，避免静默覆盖原始映射。
- 聚类面向评测集规模（千级样本）采用全簇/成员扫描 + 指纹比对，逻辑简单
  可解释；`affectedClusterIds` 表达的是逻辑更新范围，JSON 文件整体原子替换。
