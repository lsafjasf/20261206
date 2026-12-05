#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$ROOT_DIR"

if [ -z "${GO:-}" ]; then
  if [ -x /home/hj/go124/go/bin/go ]; then
    GO=/home/hj/go124/go/bin/go
  else
    GO=go
  fi
fi

PORT="${PORT:-28097}"
DATA_DIR="$(mktemp -d /tmp/regionpolicy-demo.XXXXXX)"
BUILD_DIR="$(mktemp -d /tmp/regionpolicy-build.XXXXXX)"
BIN="$BUILD_DIR/rp-server"
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

echo "== 构建 regionpolicy =="
"$GO" build -o "$BIN" ./cmd/server

echo "== 启动服务：http://127.0.0.1:${PORT} =="
echo "归档目录：${DATA_DIR}"
"$BIN" \
  -addr "127.0.0.1:${PORT}" \
  -data "$DATA_DIR" \
  -mock "$ROOT_DIR/mockdata/policies.json" \
  >"$DATA_DIR/server.log" 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "服务进程提前退出，日志：" >&2
    cat "$DATA_DIR/server.log" >&2 || true
    exit 1
  fi
  sleep 0.5
done

if ! curl -fsS "http://127.0.0.1:${PORT}/healthz" >/dev/null; then
  echo "健康检查失败，日志：" >&2
  cat "$DATA_DIR/server.log" >&2 || true
  exit 1
fi

python3 "$SCRIPT_DIR/demo_check.py" "http://127.0.0.1:${PORT}" "$DATA_DIR"

echo
echo "演示完成；JSON 归档保留在：${DATA_DIR}"
echo "服务日志：${DATA_DIR}/server.log"
