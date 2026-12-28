#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
OUT_DIR="${1:-$ROOT_DIR/_site}"

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR/assets/brand" "$OUT_DIR/demo"

cp -R "$ROOT_DIR/site/." "$OUT_DIR/"
cp "$ROOT_DIR/web/src/brand/favicon.svg" \
   "$ROOT_DIR/web/src/brand/mark.svg" \
   "$ROOT_DIR/web/src/brand/logo.webp" \
   "$ROOT_DIR/web/src/brand/login-art.webp" \
   "$OUT_DIR/assets/brand/"
cp -R "$ROOT_DIR/lab/ui-options/." "$OUT_DIR/demo/"
touch "$OUT_DIR/.nojekyll"

required=(
  "index.html"
  "zh/index.html"
  "styles.css"
  "app.js"
  ".nojekyll"
  "assets/brand/favicon.svg"
  "assets/brand/mark.svg"
  "assets/brand/logo.webp"
  "assets/brand/login-art.webp"
  "demo/index.html"
  "demo/plugins.html"
)

for rel in "${required[@]}"; do
  if [[ ! -f "$OUT_DIR/$rel" ]]; then
    echo "error: missing expected pages artifact: $rel" >&2
    exit 1
  fi
done

echo "GitHub Pages site assembled at: $OUT_DIR"
