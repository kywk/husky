#!/usr/bin/env bash
# 文件連結檢查，以及前端單元測試、型別檢查與建置（npm run build 內含 typecheck 與語言包檢查）。
set -euo pipefail
cd "$(dirname "$0")/../../web"

node ../scripts/ci/docs.mjs
npm ci --no-audit --no-fund
npm run test:unit
npm run check:site-locales
npm run build
