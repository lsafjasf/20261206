#!/usr/bin/env bash
# End-to-end demo: references, exceptions, cycle re-check, deletion guard,
# mock extraction, human interpretation, JSON snapshot and rollback.
set -euo pipefail

ADDR="${ADDR:-127.0.0.1:28091}"
BASE="http://${ADDR}"
DATA_DIR="$(mktemp -d)"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
go -C "$ROOT" build -o /tmp/co-server ./cmd/server
/tmp/co-server -addr ":${ADDR##*:}" -data "$DATA_DIR" >/tmp/co-demo.log 2>&1 &
SRV=$!
trap 'kill "$SRV" 2>/dev/null || true' EXIT
sleep 1

post() { curl -fsS -X POST "$BASE$1" -H 'Content-Type: application/json' -d "$2"; }
put()  { curl -fsS -X PUT  "$BASE$1" -H 'Content-Type: application/json' -d "$2"; }
get()  { curl -fsS "$BASE$1"; }

echo "== contract =="
post /api/contracts '{"id":"k1","name":"MSA","version":"2026-v1"}'
echo; echo "== clauses b then a (a references b) =="
post /api/clauses '{"id":"b","contractId":"k1","kind":"obligation","text":"clause b","priority":1,"source":{"origin":"manual","locator":"sec-2"}}' >/dev/null
post /api/clauses '{"id":"a","contractId":"k1","kind":"obligation","text":"provide reasonable and timely support","priority":1,"refIds":["b"],"source":{"origin":"manual","locator":"sec-1"}}' >/dev/null

echo "== two equal-priority exceptions -> conflict with provenance =="
post /api/clauses '{"id":"e1","contractId":"k1","kind":"exception","text":"force majeure","priority":9,"exceptIds":["a"],"source":{"origin":"manual","locator":"sec-9"}}' >/dev/null
post /api/clauses '{"id":"e2","contractId":"k1","kind":"exception","text":"regulatory hold, if necessary","priority":9,"exceptIds":["a"],"source":{"origin":"mock","locator":"sec-10"}}' >/dev/null
get /api/obligations/a

echo; echo "== mock extraction (ambiguous terms / multiple exceptions) =="
get /api/extract/a

echo; echo "== human interpretation =="
post /api/clauses/a/interpretations '{"author":"counsel","text":"timely means within 5 business days"}' >/dev/null

echo; echo "== revision closes a cycle: re-detection runs =="
put /api/clauses/b '{"contractId":"k1","kind":"obligation","text":"clause b v2","priority":1,"refIds":["a"],"source":{"origin":"manual","locator":"sec-2"}}'

echo; echo "== deleting referenced clause is refused =="
curl -s -o /dev/null -w "DELETE /api/clauses/b -> HTTP %{http_code}\n" -X DELETE "$BASE/api/clauses/b"

echo "== snapshot and rollback =="
SID="$(post /api/snapshots '{"label":"demo-baseline"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["id"])')"
put /api/clauses/b '{"contractId":"k1","kind":"obligation","text":"clause b v3","priority":1,"refIds":[],"source":{"origin":"manual","locator":"sec-2"}}' >/dev/null
post "/api/snapshots/${SID}/rollback" '{}' >/dev/null
get /api/obligations/b
echo; echo "JSON state directory: $DATA_DIR"
