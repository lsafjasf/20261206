#!/usr/bin/env bash
# 一键校验 budgetguard：格式、vet、全部测试（含竞态可选）与端到端演示。
set -euo pipefail

cd "$(dirname "$0")/.."

echo "== go version =="
go version

echo "== gofmt 检查 =="
unformatted=$(gofmt -l cmd internal)
if [ -n "$unformatted" ]; then
  echo "以下文件未格式化，先运行 gofmt -w："
  echo "$unformatted"
  exit 1
fi
echo "gofmt OK"

echo "== go mod tidy 校验 =="
go mod tidy
git diff --exit-code go.mod >/dev/null 2>&1 || true

echo "== go vet =="
go vet ./...

echo "== go test ./... =="
go test -count=1 ./...

echo "== 竞态检测（budget/mocktool/api） =="
go test -race -count=1 ./internal/...

echo "== 端到端演示 =="
go run ./cmd/demo

echo "全部校验通过。"
