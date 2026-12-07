#!/usr/bin/env bash
# 建置 Husky 映像；HUSKY_IMAGE_PUSH=true 時推送。兩份 CI 定義共用。
#   HUSKY_IMAGE       不含標籤的映像名稱（必填）
#   HUSKY_IMAGE_TAGS  以空白分隔的標籤（必填）
#   HUSKY_REGISTRY_USER、HUSKY_REGISTRY_PASSWORD  推送用憑證；未設定時沿用現有 docker 登入
set -euo pipefail
cd "$(dirname "$0")/../.."

: "${HUSKY_IMAGE:?請設定 HUSKY_IMAGE}"
: "${HUSKY_IMAGE_TAGS:?請設定 HUSKY_IMAGE_TAGS}"

args=(--file deploy/Dockerfile --build-arg "HUSKY_REVISION=$(git rev-parse HEAD 2>/dev/null || echo unknown)")
# 左邊是 Dockerfile 的 build-arg，右邊是有設定才覆寫預設值的環境變數。
for pair in NODE_IMAGE:HUSKY_CI_NODE_IMAGE GO_IMAGE:HUSKY_CI_GO_IMAGE RUNTIME_IMAGE:HUSKY_CI_RUNTIME_IMAGE \
  GOPROXY:GOPROXY npm_config_registry:npm_config_registry HUSKY_WEB_BASE:HUSKY_WEB_BASE; do
  name=${pair#*:}
  [[ -z "${!name:-}" ]] || args+=(--build-arg "${pair%:*}=${!name}")
done
for tag in $HUSKY_IMAGE_TAGS; do
  args+=(--tag "$HUSKY_IMAGE:$tag")
done

DOCKER_BUILDKIT=1 docker build "${args[@]}" .

# 發布前確認映像內有 git 且以非 root 執行。
docker run --rm "$HUSKY_IMAGE:${HUSKY_IMAGE_TAGS%% *}" sh -c 'git --version && test "$(id -u)" != 0'

[[ "${HUSKY_IMAGE_PUSH:-false}" == true ]] || exit 0
if [[ -n "${HUSKY_REGISTRY_PASSWORD:-}" ]]; then
  printf '%s' "$HUSKY_REGISTRY_PASSWORD" |
    docker login --username "${HUSKY_REGISTRY_USER:?請設定 HUSKY_REGISTRY_USER}" --password-stdin "${HUSKY_IMAGE%%/*}"
fi
for tag in $HUSKY_IMAGE_TAGS; do
  docker push "$HUSKY_IMAGE:$tag"
done
