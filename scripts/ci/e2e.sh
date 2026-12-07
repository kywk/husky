#!/usr/bin/env bash
# Playwright 瀏覽器測試。瀏覽器需先備妥：CI 使用 Playwright 官方映像；
# 本機執行 `npx playwright install chromium`，或設定 PLAYWRIGHT_CHROMIUM_CHANNEL=chrome。
set -euo pipefail
cd "$(dirname "$0")/../../web"

npm ci --no-audit --no-fund
npm test -- --forbid-only "$@"
