#!/usr/bin/env bash
# End-to-end demo for dedupcluster: seed fixture, incremental affected-only
# update, proposed -> mock rewrite -> split variants, mock ledger and JSON
# persistence checks. Requires Go 1.24+, curl and python3.
set -euo pipefail

PORT="${PORT:-39437}"
GO="${GO:-go}"
BASE="http://127.0.0.1:${PORT}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/.."

if curl -sf "$BASE/healthz" >/dev/null 2>&1; then
  echo "端口 ${PORT} 已有服务在运行，请用 PORT=<其他端口> 重试" >&2
  exit 1
fi

DATA_DIR="$(mktemp -d /tmp/dedupcluster-demo.XXXXXX)"
DATA="$DATA_DIR/data"
BIN="$DATA_DIR/dedupcluster"
echo "== 构建并启动服务 =="
echo "数据目录: $DATA"
"$GO" build -o "$BIN" ./cmd/server
"$BIN" -addr "127.0.0.1:${PORT}" -data "$DATA" -seed > "$DATA_DIR/server.log" 2>&1 &
SRV_PID=$!
trap 'kill "$SRV_PID" 2>/dev/null || true' EXIT

for _ in $(seq 1 50); do
  if curl -sf "$BASE/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.2
done
curl -sf "$BASE/healthz" >/dev/null

post() { curl -s -X POST "$BASE$1" -H 'Content-Type: application/json' -d "$2"; }
get() { curl -s "$BASE$1"; }

echo
echo "== 1. 种子夹具：4 簇 / 10 样本，覆盖精确、近似、语言、权限差异 =="
get /v1/stats | python3 -c '
import sys, json
s = json.load(sys.stdin)
print("samples=%d clusters=%d retained=%d excluded=%d" % (s["samplesTotal"], s["clustersTotal"], s["retainedTotal"], s["excludedTotal"]))
print("retained byLang:", s["byLang"], "byPerms:", s["byPerms"])
assert s["samplesTotal"] == 10 and s["clustersTotal"] == 4, s
assert s["retainedTotal"] == 7 and s["excludedTotal"] == 3, s
assert s["byLang"].get("zh") == 5 and s["byLang"].get("en") == 2, s["byLang"]
print("OK: 语言差异全部保留（zh=5, en=2 个代表）")
'

echo
echo "== 2. 新样本加入：只更新受影响的 429 文档簇 =="
C429=$(get /v1/mapping | python3 -c 'import sys,json;m=json.load(sys.stdin)["mappings"];print(next(x["clusterId"] for x in m if x["sampleId"]=="seed-429-a"))')
get /v1/clusters > "$DATA_DIR/clusters-before.json"
post /v1/intake/sample '{"id":"demo-429-b","text":"HTTP 429 状态码的含义是什么？","lang":"zh","perms":["docs:read"],"source":{"kind":"manual","ref":"demo"},"autoDecide":true,"actor":"demo"}' >/dev/null
get /v1/clusters > "$DATA_DIR/clusters-after.json"
python3 - "$DATA_DIR/clusters-before.json" "$DATA_DIR/clusters-after.json" "$C429" <<'PY'
import json, sys
before = {c["id"]: c["version"] for c in json.load(open(sys.argv[1]))["clusters"]}
after = {c["id"]: c for c in json.load(open(sys.argv[2]))["clusters"]}
cid = sys.argv[3]
changed = [c for c, v in before.items() if after[c]["version"] != v]
assert changed == [cid], (changed, cid, before, {k: after[k]["version"] for k in before})
print("OK: 仅 %s 版本 %d -> %d；其余簇版本不变" % (cid, before[cid], after[cid]["version"]))
PY
echo
echo "== 3. 流程化受理（autoDecide=false）：提案 -> mock 改写 -> 拆出差异 =="
post /v1/intake/samples '{"autoDecide":false,"samples":[
  {"id":"wf-1","text":"请帮我查询订单 10086 的物流状态","lang":"zh","perms":["order:read"],"source":{"kind":"manual","ref":"demo-wf"}},
  {"id":"wf-2","text":"查询订单 10086 的物流到哪了","lang":"zh","perms":["order:read"],"source":{"kind":"dataset","ref":"order-corpus"}}
]}' > "$DATA_DIR/wf-batch.json"
WFC=$(python3 -c 'import json;print(json.load(open("'$DATA_DIR'/wf-batch.json"))["results"][0]["clusterId"])')
echo "工作流提案簇: $WFC"
get "/v1/clusters/$WFC" | python3 -c 'import sys,json;c=json.load(sys.stdin);print("决策前状态:",c["status"],"变体组:",[g["key"] for g in c["groups"]]);assert c["status"]=="proposed"'

post /v1/intake/rewrite '{"sampleId":"wf-1","behavior":"lang_shift","agentId":"demo-agent","autoDecide":false}' > "$DATA_DIR/lang.json"
python3 -c '
import json
r = json.load(open("'$DATA_DIR'/lang.json"))["rewrite"]
print("语言改写:", r["rewrittenText"], "| lang:", r["originalLang"], "->", r["rewrittenLang"], "| 差异轴:", r["diffScope"]["dimensions"], "| 状态:", r["status"])
assert r["status"] == "ready" and r["diffScope"]["langChanged"] is True
'

post /v1/intake/rewrite '{"sampleId":"wf-1","behavior":"perm_shift","agentId":"demo-agent","autoDecide":false}' > "$DATA_DIR/perm.json"
python3 -c '
import json
r = json.load(open("'$DATA_DIR'/perm.json"))["rewrite"]
print("权限改写: 文本不变 | 权限:", r["originalPerms"], "->", r["rewrittenPerms"], "| 差异轴:", r["diffScope"]["dimensions"])
assert r["diffScope"]["permsChanged"] is True and r["diffScope"]["addedPerms"] == ["order:write"]
'

get "/v1/clusters/$WFC" > "$DATA_DIR/wf-proposed.json"
python3 - "$DATA_DIR/wf-proposed.json" <<'PY'
import json, sys
c = json.load(open(sys.argv[1]))
print("拆分前变体组:", [g["key"] for g in c["groups"]])
for d in c["differences"]:
    print("  差异保留:", d["dimension"], d["from"], "->", d["to"])
assert len(c["groups"]) == 3, c["groups"]
PY

post "/v1/clusters/$WFC/decision" '{"actor":"demo-operator","action":"split_variants"}' > "$DATA_DIR/split.json"
python3 - "$DATA_DIR/split.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
print("决策拆分出新簇:")
for c in d["createdClusters"]:
    print("  ", c["id"], c["primaryVariantKey"], "代表", c["representativeId"], "v" + str(c["version"]))
assert len(d["createdClusters"]) == 2
print("OK: 语言差异与权限差异各自独立成簇，均保留代表")
PY

get /v1/eval-set > "$DATA_DIR/eval.json"
python3 - "$DATA_DIR/eval.json" <<'PY'
import json, sys
items = json.load(open(sys.argv[1]))["items"]
ids = {i["sample"]["id"] for i in items}
print("去重后评测集代表数:", len(items))
assert "wf-1" in ids and "rw-0001" in ids and "rw-0002" in ids, ids
assert len(items) == 10, len(items)
print("OK: 订单意图的中文只读 / 英文只读 / 中文读写三个能力变体全部在评测集中")
PY

get /v1/mapping > "$DATA_DIR/mapping.json"
python3 - "$DATA_DIR/mapping.json" <<'PY'
import json, sys
m = {x["sampleId"]: x for x in json.load(open(sys.argv[1]))["mappings"]}
print("wf-2 剔除:", m["wf-2"]["disposition"], "| 理由:", m["wf-2"]["reason"], "| 簇版本 v" + str(m["wf-2"]["clusterVersion"]))
assert m["wf-2"]["disposition"] == "excluded" and m["wf-2"]["reason"] == "near_semantic_fingerprint"
assert m["rw-0001"]["disposition"] == "retained" and m["rw-0001"]["variantKey"].startswith("en|")
assert m["rw-0002"]["disposition"] == "retained" and "order:write" in m["rw-0002"]["variantKey"]
print("OK: 原始映射完整保留 sample -> cluster/variant/role/reason/version")
PY
echo
echo "== 4. 本地 Mock 改写台账（差异范围 / 处理状态 / 来源） =="
get /v1/mock/rewrites > "$DATA_DIR/rewrites.json"
python3 - "$DATA_DIR/rewrites.json" <<'PY'
import json, sys
recs = json.load(open(sys.argv[1]))["records"]
for r in recs:
    print(" ", r["id"], r["behavior"], r["status"], "axes=", r["diffScope"]["dimensions"],
          "sim=", r["diffScope"]["similarity"], "parent=", r["parentSampleId"],
          "source=", r["source"]["kind"], r["source"]["ref"], "agent=", r["source"].get("agentId"))
assert len(recs) == 2, len(recs)
assert all(r["status"] == "ready" and r["source"]["kind"] == "mock_rewrite" for r in recs)
assert {tuple(r["diffScope"]["dimensions"]) for r in recs} == {("language",), ("permissions",)}
print("OK: 两条改写分别保留 language / permissions 差异范围、ready 状态与来源血缘")
PY

echo
echo "== 5. JSON 持久化文件（簇版本 / 剔除理由 / 原始映射） =="
ls -1 "$DATA"
python3 - "$DATA" <<'PY'
import json, os, sys
d = sys.argv[1]
sf = json.load(open(os.path.join(d, "samples.json")))
cf = json.load(open(os.path.join(d, "clusters.json")))
rf = json.load(open(os.path.join(d, "rewrites.json")))
print("samples.json:", len(sf["samples"]), "条样本")
print("clusters.json: nextClusterSeq=%d clusters=%d mappings=%d" % (cf["nextClusterSeq"], len(cf["clusters"]), len(cf["mappings"])))
print("rewrites.json: nextSeq=%d records=%d" % (rf["nextSeq"], len(rf["records"])))
assert len(sf["samples"]) == 15, len(sf["samples"])
assert len(cf["clusters"]) == 7, len(cf["clusters"])
assert len(cf["mappings"]) == 15, len(cf["mappings"])
assert cf["nextClusterSeq"] == 7
versions = sorted((c["id"], c["version"], c["status"]) for c in cf["clusters"])
for v in versions:
    print("  cluster", v)
print("OK: 簇带版本与事件历史，映射含剔除理由，全部原子落盘")
PY

echo
echo "== 演示通过 ✅ =="
echo "状态看板: $BASE/status"
echo "状态数据: $BASE/v1/status.json"
echo "服务日志: $DATA_DIR/server.log"
echo "持久化目录（保留供检查）: $DATA"
