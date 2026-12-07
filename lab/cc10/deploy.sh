#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

[[ "$CI_PROJECT_PATH" =~ ^husky-qa/husky-cc10-[a-f0-9]{12}-release$ ]]
test "$(id -u)" -ne 0
test ! -r /etc/gitlab-runner/config.toml
test ! -S /var/run/docker.sock
test -z "${DOCKER_HOST:-}"
test "$CI_ENVIRONMENT_NAME" = "$HUSKY_ENVIRONMENT"
bash ci/husky-validate-deployment.sh

if [[ -f cc10-failure.txt ]]; then
    printf '%s\n' 'CC10 fixture: deployment failed after validation' >&2
    exit 1
fi

# 退版只部署既有產物：必須指定產物 ID，並以 digest 核對。
case "${HUSKY_DEPLOY_INTENT:-}" in
    '') ;;
    rollback) test -n "${HUSKY_ARTIFACT_ID:-}" ;;
    *) exit 1 ;;
esac

printf '%s\n' "$CI_COMMIT_SHA" > artifact.txt
digest=$(sha256sum artifact.txt | cut -d ' ' -f 1)
test "${HUSKY_ARTIFACT_ID:-sha256:$digest}" = "sha256:$digest"
payload=$(printf '{"run_id":"%s","environment":"%s","candidate_sha":"%s","artifact_sha256":"%s"}' \
    "$HUSKY_RUN_ID" "$HUSKY_ENVIRONMENT" "$CI_COMMIT_SHA" "$digest")
curl --noproxy '*' --fail --silent --show-error --max-time 10 --request PUT \
    --header "Authorization: Bearer ${HUSKY_LAB_DEPLOY_TOKEN:?}" \
    --header 'Content-Type: application/json' --data "$payload" \
    "http://fake-deploy:8090/deployments/$HUSKY_OPERATION_ID" > husky-deployment.json
