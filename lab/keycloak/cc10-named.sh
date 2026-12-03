# CC10 具名驗收，由 verify-local.sh 載入並管理資源生命週期。

postgres_image=postgres:16

check_named_prerequisites() {
    local docker_version
    docker_version=$("${docker_local[@]}" version --format '{{.Server.Version}}')
    [[ $docker_version =~ ^[0-9]+\. && ${docker_version%%.*} -ge 28 ]] || fail 'CC10 需要 Docker Engine 28 以上。'
    "${docker_local[@]}" image inspect "$postgres_image" >/dev/null
    [[ -f web/node_modules/@playwright/test/package.json ]] || fail '請先在此工作樹執行 npm --prefix web ci。'
}

wait_named() {
    local description=$1 attempt
    shift
    for (( attempt=0; attempt<60; attempt++ )); do
        if "$@" >/dev/null 2>&1; then
            return 0
        fi
        sleep 1
    done
    fail "$description 未就緒。"
}

prepare_named_husky() {
    local pg="$container-postgres" pg_address workspaces api_address
    echo "CC10 具名驗收 $(git rev-parse --short HEAD) · $container"
    mkdir "$fixture/tmp"
    named_env=(env -i "PATH=$PATH" "TMPDIR=$fixture/tmp")
    echo '建置 Husky API 與 /husky/ 正式前端'
    "${named_env[@]}" GOENV=off GOWORK=off GOFLAGS=-modcacherw CGO_ENABLED=0 \
        "GOPATH=$fixture/go" "GOCACHE=$fixture/go-cache" \
        go build -o "$fixture/husky-api" ./cmd/api
    "${named_env[@]}" npm --userconfig=/dev/null --globalconfig="$fixture/global.npmrc" --cache "$fixture/npm-cache" \
        --prefix web run build -- --base=/husky/ --outDir "$fixture/dist"

    openssl rand -hex 32 > "$fixture/postgres-password"
    openssl rand -hex 32 > "$fixture/old-token"
    "${docker_local[@]}" run --detach --pull=never --name "$pg" --cidfile "$fixture/postgres.cid" \
        --network "$network" --publish 127.0.0.1::5432 --tmpfs /var/lib/postgresql/data \
        --env POSTGRES_USER=husky --env POSTGRES_DB=husky --env POSTGRES_PASSWORD_FILE=/qa/postgres-password \
        --mount "type=bind,src=$fixture/postgres-password,target=/qa/postgres-password,readonly" \
        "$postgres_image" >/dev/null
    pg_address=$(loopback_address "$pg" 5432)
    wait_named PostgreSQL "${docker_local[@]}" exec "$pg" pg_isready -h 127.0.0.1 -U husky -d husky

    api_address=$(python3 - <<'PY'
import socket

with socket.socket() as listener:
    listener.bind(("127.0.0.1", 0))
    print("127.0.0.1:{}".format(listener.getsockname()[1]))
PY
)
    named_api_env=("${named_env[@]}" "HUSKY_API_ADDR=$api_address"
        "HUSKY_DATABASE_URL=postgres://husky:$(<"$fixture/postgres-password")@$pg_address/husky?sslmode=disable")
    "${named_api_env[@]}" HUSKY_AUTH_MODE=development HUSKY_DEV_ADMIN_ENABLED=true \
        "HUSKY_DEV_ADMIN_TOKEN=$(<"$fixture/old-token")" "$fixture/husky-api" > "$fixture/dev-api.log" 2>&1 &
    api_pid=$!
    named_curl=(curl -q --noproxy '*' --fail --silent --show-error --max-time 5)
    wait_named '開發模式 Husky API' "${named_curl[@]}" "http://$api_address/healthz"

    "${named_env[@]}" node web/qa/named-preview.mjs "$fixture" "$api_address" > "$fixture/edge.log" 2>&1 &
    edge_pid=$!
    wait_named 'Husky HTTPS 入口' test -s "$fixture/husky-url"
    public_base=$(<"$fixture/husky-url")
    named_curl+=(--cacert "$ca")
    "${named_curl[@]}" "$public_base" >/dev/null
    workspaces=$(printf 'Authorization: Bearer %s\n' "$(<"$fixture/old-token")" | \
        "${named_curl[@]}" --header @- "${public_base}api/v1/workspaces")
    [[ $workspaces == '[]' ]] || fail '開發模式應回傳本次新資料庫的空工作區清單。'
    echo '通過  切換前的臨時開發 Token 可讀取工作區'
}

run_named_acceptance() {
    local issuer="$server/realms/husky"
    local -a browser_env
    stop_child "$api_pid"
    api_pid=

    "${named_api_env[@]}" HUSKY_AUTH_MODE=oidc "HUSKY_PUBLIC_BASE_URL=$public_base" \
        "HUSKY_OIDC_ISSUER=$issuer" HUSKY_OIDC_CLIENT_ID=husky HUSKY_OIDC_REQUIRED_ROLE=login \
        "HUSKY_OIDC_CA_FILE=$ca" "HUSKY_OIDC_CLIENT_SECRET_FILE=$fixture/client-secret" HUSKY_SESSION_TTL=15m \
        "$fixture/husky-api" > "$fixture/oidc-api.log" 2>&1 &
    api_pid=$!
    wait_named '具名模式 Husky API' "${named_curl[@]}" "${public_base}healthz"
    echo "Husky $public_base · Keycloak $issuer"
    browser_env=("${named_env[@]}" PLAYWRIGHT_BROWSERS_PATH=/private/tmp/husky-cc10-named-browsers)
    if [[ -n ${PLAYWRIGHT_CHROMIUM_CHANNEL:-} ]]; then
        browser_env+=("PLAYWRIGHT_CHROMIUM_CHANNEL=$PLAYWRIGHT_CHROMIUM_CHANNEL")
    fi
    "${browser_env[@]}" node web/qa/named-login.mjs \
        --base-url "$public_base" --issuer "$issuer" --edge-cert "$ca" \
        --accounts-file "$fixture/accounts.json" --old-token-file "$fixture/old-token" &
    browser_pid=$!
    wait "$browser_pid"
    browser_pid=
}
