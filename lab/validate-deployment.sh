#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

: "${HUSKY_RUNNER_TOKEN:?Set the QA Runner token}"
api_host=${1:-husky-api}
case "$api_host" in husky-api|husky-lines-api) ;; *) exit 1 ;; esac
operation=${HUSKY_OPERATION_ID:?}
run=${HUSKY_RUN_ID:?}
environment=${HUSKY_ENVIRONMENT:?}
artifact=${HUSKY_ARTIFACT_ID:-}
sha=${CI_COMMIT_SHA:?}

[[ "$operation" =~ ^[A-Za-z0-9_-]{1,128}$ ]]
[[ "$run" =~ ^[A-Za-z0-9_-]{1,128}$ ]]
[[ "$CI_PROJECT_ID" =~ ^[0-9]+$ ]]
[[ "$sha" =~ ^[0-9a-f]{40}([0-9a-f]{24})?$ ]]
[[ "$sha" == "$HUSKY_CANDIDATE_SHA" && "$sha" == "$(git rev-parse HEAD)" ]]
[[ "$CI_COMMIT_BRANCH" == "$CI_COMMIT_REF_NAME" ]]
[[ -z "$artifact" || "$artifact" =~ ^sha256:[0-9a-f]{64}$ ]]
environment_name='^[A-Za-z0-9_. /${}-]{1,255}$'
[[ "$environment" =~ $environment_name && -n "${environment// /}" ]]

ref="refs/heads/$CI_COMMIT_REF_NAME"
git check-ref-format "$ref"
ref=${ref//\"/\\\"}
payload=$(printf '{"projectId":"%s","runId":"%s","candidateRef":"%s","candidateSha":"%s","environment":"%s","artifactId":"%s"}' \
  "$CI_PROJECT_ID" "$run" "$ref" "$sha" "$environment" "$artifact")

status=$(curl --noproxy '*' --silent --show-error --max-time 10 --output /dev/null --write-out '%{http_code}' \
  --header "Authorization: Bearer $HUSKY_RUNNER_TOKEN" --header 'Content-Type: application/json' \
  --data "$payload" "http://$api_host:8080/api/v1/internal/deployments/$operation/validate")
if [[ "$status" != 204 ]]; then
  printf 'Husky deployment validation returned HTTP %s.\n' "$status" >&2
  exit 1
fi
