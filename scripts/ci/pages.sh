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
cp "$ROOT_DIR/web/src/i18n/dogstack-i18n.js" "$OUT_DIR/"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"
npm --prefix "$ROOT_DIR/web" run build:demo -- --outDir "$OUT_DIR/demo"
touch "$OUT_DIR/.nojekyll"

required=(
  "index.html"
  "zh/index.html"
  "styles.css"
  "frame.css"
  "app.js"
  "dogstack-i18n.js"
  "locales/manifest.json"
  "locales/en/site.json"
  "locales/zh-TW/site.json"
  ".nojekyll"
  "assets/brand/favicon.svg"
  "assets/brand/mark.svg"
  "assets/brand/logo.webp"
  "assets/brand/login-art.webp"
  "demo/index.html"
  "demo/theme.js"
)

for rel in "${required[@]}"; do
  if [[ ! -f "$OUT_DIR/$rel" ]]; then
    echo "error: missing expected pages artifact: $rel" >&2
    exit 1
  fi
done

python3 - "$OUT_DIR" <<'PY'
import hashlib
import re
import sys
from pathlib import Path

index = Path(sys.argv[1]) / "index.html"

def version(match):
    asset = index.parent / match["path"]
    digest = hashlib.sha256(asset.read_bytes()).hexdigest()[:16]
    return f'{match[0]}?v={digest}'

local_asset = r'(?:href|src)="(?P<path>(?:\./)?[\w./-]+\.(?:css|js))(?=")'
index.write_text(re.sub(local_asset, version, index.read_text(encoding="utf-8")), encoding="utf-8")
PY

echo "GitHub Pages site assembled at: $OUT_DIR"
