#!/usr/bin/env bash
# End-to-end demo for the design-spec retrieval service.
# Runs checks, regenerates the local mock corpus, builds JSON snapshots,
# starts the stdlib HTTP server and records representative API responses.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Allocate a free ephemeral port unless the caller explicitly sets PORT.
if [ -z "${PORT:-}" ]; then
  PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
fi
BASE="http://127.0.0.1:${PORT}"
HTTP_DIR="artifacts/http"
SERVER_LOG="${HTTP_DIR}/server.log"
SERVER_BIN="bin/designspec-server"

mkdir -p "$HTTP_DIR" bin

say() { printf '\n\033[1;36m== %s ==\033[0m\n' "$*"; }

say "1/8 gofmt check"
UNFORMATTED="$(gofmt -l main.go cmd internal)"
if [ -n "$UNFORMATTED" ]; then
  echo "gofmt reported unformatted files:"
  echo "$UNFORMATTED"
  exit 1
fi
echo "gofmt clean"

say "2/8 go vet + go test"
go vet ./...
go test ./...

say "3/8 regenerate local mock corpus"
go run ./cmd/genmock --out internal/dataset/data

say "4/8 run snapshot pipeline (as-of 2026-12-06)"
go run ./cmd/snapshot --as-of=2026-12-06 --out artifacts

say "5/8 build and start HTTP server on ${BASE}"
go build -o "$SERVER_BIN" ./cmd/server
"$SERVER_BIN" -addr "127.0.0.1:${PORT}" -artifacts artifacts >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!
trap 'kill "${SERVER_PID}" 2>/dev/null || true' EXIT

HEALTH_OK=0
for _ in $(seq 1 50); do
  if curl -fsS "${BASE}/healthz" 2>/dev/null | grep -q '"service": "designspec-retrieval"'; then
    HEALTH_OK=1
    break
  fi
  sleep 0.2
done
if [ "$HEALTH_OK" -ne 1 ]; then
  echo "server failed to become healthy; log:"
  cat "$SERVER_LOG"
  exit 1
fi
if grep -q "bind: address already in use" "$SERVER_LOG"; then
  echo "server could not bind ${PORT}; set PORT to a free port"
  cat "$SERVER_LOG"
  exit 1
fi
curl -fsS "${BASE}/healthz" >"${HTTP_DIR}/health.json"
echo "server is healthy on ${BASE} (pid ${SERVER_PID})"

# curl_save NAME [curl args...]
curl_save() {
  local name="$1"; shift
  local status
  status="$(curl -sS -H "X-Trace-Id: demo-${name}" -o "${HTTP_DIR}/${name}.json" -w '%{http_code}' "$@")"
  printf '%s' "$status" > "${HTTP_DIR}/${name}.status"
  printf '  %-38s HTTP %s -> %s\n' "${name}.json" "${status}" "${HTTP_DIR}/${name}.json"
}

say "6/8 exercise retrieval / scope / recheck / validation APIs"
curl_save components "${BASE}/api/v1/components"
curl_save component-button "${BASE}/api/v1/components/button"
curl_save retrieve-button-all "${BASE}/api/v1/retrieve?component_id=button&as_of=2026-12-06"
curl_save retrieve-button-mobile "${BASE}/api/v1/retrieve?component_id=button&as_of=2026-12-06&platform=mobile"
curl_save retrieve-button-desktop "${BASE}/api/v1/retrieve?component_id=button&as_of=2026-12-06&platform=desktop"
curl_save retrieve-icon-button-isolation "${BASE}/api/v1/retrieve?component_id=icon-button&as_of=2026-12-06"
curl_save retrieve-button-historical "${BASE}/api/v1/retrieve?component_id=button&as_of=2025-10-01"
curl_save platform-diff-button "${BASE}/api/v1/platform-diff?component_id=button&version=2.0.0"
curl_save recheck-button-140-to-200 "${BASE}/api/v1/pages/recheck?component_id=button&from=1.4.0&to=2.0.0&as_of=2026-12-06"
curl_save validate-drafts "${BASE}/api/v1/validate/drafts?as_of=2026-12-06"
curl_save validate-snapshots "${BASE}/api/v1/validate/snapshots?as_of=2026-12-06"
curl_save snapshot-get "${BASE}/api/v1/snapshot?as_of=2026-12-06"
curl_save unknown-component-404 "${BASE}/api/v1/retrieve?component_id=does-not-exist&as_of=2026-12-06"

say "7/8 POST build JSON snapshot via API"
curl_save snapshot-build -X POST "${BASE}/api/v1/snapshots/build?as_of=2026-12-06"

say "8/8 assert expected status codes"
assert_status() {
  local name="$1" expected="$2" actual
  actual="$(cat "${HTTP_DIR}/${name}.status")"
  if [ "$actual" != "$expected" ]; then
    echo "FAIL: ${name} expected HTTP ${expected}, got ${actual}"
    cat "${HTTP_DIR}/${name}.json"
    exit 1
  fi
  echo "  ${name}: HTTP ${actual} OK"
}
for name in components component-button retrieve-button-all retrieve-button-mobile \
  retrieve-button-desktop retrieve-icon-button-isolation retrieve-button-historical \
  platform-diff-button recheck-button-140-to-200 validate-drafts validate-snapshots \
  snapshot-get; do
  assert_status "$name" 200
done
assert_status unknown-component-404 404
assert_status snapshot-build 200

say "artifact manifest"
find artifacts -type f | sort | sed 's/^/  /'
echo
echo "Demo complete. Key outputs:"
echo "  artifacts/snapshots/design-spec-snapshot.json"
echo "  artifacts/retrieval/retrieval-report.json"
echo "  artifacts/recheck/version-switch-recheck.json"
echo "  artifacts/validation/validation-report.json"
echo "  artifacts/trace.jsonl"
echo "  artifacts/http/*.json"
