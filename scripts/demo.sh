#!/usr/bin/env bash
# End-to-end demo: timeout reconciliation, frozen-unknown, fencing and
# compensation. Requires Go 1.24+ and curl.
set -euo pipefail

PORT="${PORT:-39477}"
STATE_DIR="${STATE_DIR:-/tmp/idemprecon-demo}"
BASE="http://127.0.0.1:${PORT}"

mkdir -p "${STATE_DIR}"
go build -o "${STATE_DIR}/server" ./cmd/server
"${STATE_DIR}/server" -addr ":${PORT}" -state "${STATE_DIR}/state.json" &
SERVER_PID=$!
trap 'kill "${SERVER_PID}" 2>/dev/null || true' EXIT
sleep 0.5

post() { curl -s -X POST "${BASE}$1" -H 'Content-Type: application/json' -d "$2"; }
token_of() { python3 -c "import sys,json;print(json.load(sys.stdin)['lease']['fencingToken'])"; }

echo "== 1. 模拟超时但副作用实际落地 -> 对账确认成功 =="
post /v1/mock/behavior '{"key":"demo-timeout","behavior":"timeout"}' >/dev/null
T1=$(post /v1/leases '{"key":"demo-timeout","agentId":"agent-1","requestId":"r-1"}' | token_of)
post /v1/effects "{\"key\":\"demo-timeout\",\"action\":\"charge\",\"params\":{\"amount\":42},\"fencingToken\":${T1},\"agentId\":\"agent-1\"}" \
  | python3 -c "import sys,json;r=json.load(sys.stdin)['record'];print('提交后状态:',r['status'],'失败记录:',len(r['failures']))"
post /v1/reconcile "{\"key\":\"demo-timeout\",\"fencingToken\":${T1},\"agentId\":\"agent-1\"}" \
  | python3 -c "import sys,json;print('对账后状态:',json.load(sys.stdin)['record']['status'])"

echo "== 2. 下游歧义 -> 未知态冻结，后续写入全部 423 =="
post /v1/mock/behavior '{"key":"demo-ambiguous","behavior":"ambiguous"}' >/dev/null
T2=$(post /v1/leases '{"key":"demo-ambiguous","agentId":"agent-1"}' | token_of)
post /v1/effects "{\"key\":\"demo-ambiguous\",\"action\":\"charge\",\"fencingToken\":${T2},\"agentId\":\"agent-1\"}" >/dev/null
echo "对账 HTTP 状态: $(curl -s -o /dev/null -w '%{http_code}' -X POST ${BASE}/v1/reconcile -d "{\"key\":\"demo-ambiguous\",\"fencingToken\":${T2},\"agentId\":\"agent-1\"}")"
echo "冻结后再租约 HTTP 状态: $(curl -s -o /dev/null -w '%{http_code}' -X POST ${BASE}/v1/leases -d '{"key":"demo-ambiguous","agentId":"agent-2"}')"

echo "== 3. 旧代理恢复，旧 fencing token 被拒 (409) =="
OLD=$(post /v1/leases '{"key":"demo-fence","agentId":"agent-old"}' | token_of)
NEW=$(post /v1/leases '{"key":"demo-fence","agentId":"agent-new"}' | token_of)
echo "旧 token=${OLD} 新 token=${NEW}"
echo "旧代理提交 HTTP 状态: $(curl -s -o /dev/null -w '%{http_code}' -X POST ${BASE}/v1/effects -d "{\"key\":\"demo-fence\",\"action\":\"charge\",\"fencingToken\":${OLD},\"agentId\":\"agent-old\"}")"

echo "== 4. 显式失败 -> 自动补偿，保留失败与来源记录 =="
post /v1/mock/behavior '{"key":"demo-fail","behavior":"fail"}' >/dev/null
T4=$(post /v1/leases '{"key":"demo-fail","agentId":"agent-1"}' | token_of)
post /v1/effects "{\"key\":\"demo-fail\",\"action\":\"reserve\",\"fencingToken\":${T4},\"agentId\":\"agent-1\"}" >/dev/null
post /v1/reconcile "{\"key\":\"demo-fail\",\"fencingToken\":${T4},\"agentId\":\"agent-1\"}" \
  | python3 -c "import sys,json;r=json.load(sys.stdin)['record'];print('补偿后状态:',r['status'],'补偿引用:',r['compensation']['downstreamRef'],'失败留痕:',len(r['failures']))"

echo "== 5. 四态看板 =="
curl -s "${BASE}/v1/status.json" | python3 -c "import sys,json;print(json.load(sys.stdin)['counts'])"
echo "状态页: ${BASE}/status"
echo "状态文件: ${STATE_DIR}/state.json"
