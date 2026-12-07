#!/usr/bin/env bash
# Go 檢查：格式、vet、含 PostgreSQL 整合測試的全部測試。
# 需要：Go、git、HUSKY_TEST_DATABASE_URL（可建立 schema 的拋棄式資料庫）。
set -euo pipefail
cd "$(dirname "$0")/../.."

if [[ -z "${HUSKY_TEST_DATABASE_URL:-}" ]]; then
	echo "錯誤：未設定 HUSKY_TEST_DATABASE_URL，PostgreSQL 整合測試會被略過，CI 不得通過。" >&2
	exit 1
fi

echo "==> gofmt"
unformatted=$(gofmt -l cmd internal scripts)
if [[ -n "$unformatted" ]]; then
	printf '下列檔案未經 gofmt：\n%s\n' "$unformatted" >&2
	exit 1
fi

echo "==> go vet"
go vet ./...

echo "==> go test"
go test -count=1 -json ./... | go run ./scripts/ci/skipgate
