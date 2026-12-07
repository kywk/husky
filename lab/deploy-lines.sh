#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

[[ "$CI_PROJECT_PATH" =~ ^husky-lines-qa/husky-dl5-[a-f0-9]{12}-lines2?$ ]]
test "$(id -u)" -ne 0
test ! -r /etc/gitlab-runner/config.toml
test ! -S /var/run/docker.sock
test -z "${DOCKER_HOST:-}"
test "$CI_ENVIRONMENT_NAME" = "$HUSKY_ENVIRONMENT"
bash ci/husky-validate-deployment.sh husky-lines-api

# 退版只部署既有產物，沒有產物 ID 時不得重新建置。
case "${HUSKY_DEPLOY_INTENT:-}" in
  '') ;;
  rollback) [[ -n "${HUSKY_ARTIFACT_ID:-}" ]] ;;
  *) exit 1 ;;
esac

if [[ -n "${HUSKY_ARTIFACT_ID:-}" ]]; then
  source_job=${HUSKY_DL5_ARTIFACT_JOB_ID:?}
  [[ "$source_job" =~ ^[0-9]+$ ]]
  curl --noproxy '*' --fail --silent --show-error --max-time 10 \
    --header "PRIVATE-TOKEN: ${HUSKY_DL5_ARTIFACT_TOKEN:?}" \
    "http://gitlab/api/v4/projects/$CI_PROJECT_ID/jobs/$source_job/artifacts/artifact.txt" > artifact.txt
else
  # Include the build job ID so rebuilding even the same SHA produces different bytes.
  printf '%s\n' "$CI_COMMIT_SHA" "$CI_JOB_ID" > artifact.txt
fi
digest=$(sha256sum artifact.txt | cut -d ' ' -f 1)
test "${HUSKY_ARTIFACT_ID:-sha256:$digest}" = "sha256:$digest"

if [[ "$HUSKY_ENVIRONMENT" == "${HUSKY_DL5_FAIL_TARGET:-}" ]]; then
  printf '%s\n' 'fixture_target_failure' > husky-dl5-result.txt
  exit 1
fi

# The guard has already validated all interpolated fields for JSON and URL use.
payload=$(printf '{"run_id":"%s","environment":"%s","candidate_sha":"%s","artifact_sha256":"%s"}' \
  "$HUSKY_RUN_ID" "$HUSKY_ENVIRONMENT" "$CI_COMMIT_SHA" "$digest")
curl --noproxy '*' --fail --silent --show-error --max-time 10 --request PUT \
  --header "Authorization: Bearer ${HUSKY_LAB_DEPLOY_TOKEN:?}" \
  --header 'Content-Type: application/json' --data "$payload" \
  "http://husky-lines-deploy:8090/deployments/$HUSKY_OPERATION_ID" > husky-deployment.json
printf '%s\n' 'deployed' > husky-dl5-result.txt
