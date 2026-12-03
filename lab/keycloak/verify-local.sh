#!/usr/bin/env bash
set +x
set -euo pipefail
umask 077

cd "$(dirname "$0")/../.."
usage() {
    echo 'bash lab/keycloak/verify-local.sh [--cc10-named]'
    echo '預設執行 ID2 Keycloak 驗證。--cc10-named 執行隔離的 CC10 具名登入驗收。'
}
fail() { echo "$*" >&2; exit 1; }

named=0
case "$#:${1:-}" in
    0:) ;;
    1:--cc10-named) named=1 ;;
    1:--help|1:-h) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
esac
if (( named )); then
    source lab/keycloak/cc10-named.sh
    fixture_template=/private/tmp/husky-cc10-named.XXXXXX
    publish=127.0.0.1::8443
    hostname=127.0.0.1
else
    port=${HUSKY_ID2_PORT:-19462}
    if [[ ! $port =~ ^[1-9][0-9]{3,4}$ ]] || (( port < 1024 || port > 65535 )); then
        fail 'HUSKY_ID2_PORT 需要介於 1024 至 65535。'
    fi
    fixture_template="$PWD/.local/husky-id2.XXXXXX"
    publish="127.0.0.1:$port:8443"
    hostname="https://127.0.0.1:$port"
fi

endpoint=${DOCKER_HOST:-}
if [[ -n ${DOCKER_CONTEXT:-} || -z $endpoint ]]; then
    endpoint=$(docker context inspect --format '{{ (index .Endpoints "docker").Host }}')
fi
[[ $endpoint == unix:///* ]] || fail '驗證需要本機 Docker Unix socket。'
docker_local=(env -u DOCKER_HOST -u DOCKER_CONTEXT docker --host "$endpoint")
image=quay.io/keycloak/keycloak:26.0.8
"${docker_local[@]}" image inspect "$image" >/dev/null
if (( named )); then
    check_named_prerequisites
else
    mkdir -p .local
fi

fixture=$(mktemp -d "$fixture_template")
container="${fixture##*/}"
network=bridge
network_id=
stop_child() {
    if [[ -n $1 ]]; then
        kill "$1" 2>/dev/null || true
        wait "$1" 2>/dev/null || true
    fi
}
cleanup() {
    local status=$? service
    trap '' INT TERM
    stop_child "${browser_pid:-}"
    stop_child "${api_pid:-}"
    stop_child "${edge_pid:-}"
    for service in postgres keycloak; do
        if [[ -s $fixture/$service.cid ]]; then
            "${docker_local[@]}" rm -fv "$(<"$fixture/$service.cid")" >/dev/null || status=1
        fi
    done
    if [[ -n $network_id ]]; then
        "${docker_local[@]}" network rm "$network_id" >/dev/null || status=1
    fi
    rm -rf -- "$fixture" || status=1
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

loopback_address() {
    local address
    address=$("${docker_local[@]}" port "$1" "$2/tcp") || return 1
    [[ $address =~ ^127\.0\.0\.1:[0-9]+$ ]] || fail 'Docker 須將服務發佈至單一 IPv4 回環埠。'
    printf '%s\n' "$address"
}

mkdir "$fixture/tls"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=127.0.0.1 \
    -addext 'subjectAltName=IP:127.0.0.1' -addext 'basicConstraints=critical,CA:TRUE' \
    -keyout "$fixture/tls/edge.key" -out "$fixture/tls/edge.crt" 2>/dev/null
# The bind mount presents this directory to the container's Keycloak UID.
chmod 755 "$fixture/tls"
chmod 644 "$fixture/tls/edge.crt" "$fixture/tls/edge.key"
export KC_BOOTSTRAP_ADMIN_USERNAME=id2-admin
KC_BOOTSTRAP_ADMIN_PASSWORD=$(openssl rand -hex 32)
export KC_BOOTSTRAP_ADMIN_PASSWORD
openssl rand -hex 32 > "$fixture/client-secret"
python3 - "$fixture/accounts.json" <<'PY'
import json
import secrets
import sys

with open(sys.argv[1], "w") as stream:
    json.dump([{
        "username": "id2-fixture-" + label,
        "email": "id2-fixture-" + label + "@example.test",
        "firstName": "ID2", "lastName": label, "password": secrets.token_urlsafe(32),
    } for label in ("one", "two")], stream)
PY

ca="$fixture/tls/edge.crt"
if (( named )); then
    network_id=$("${docker_local[@]}" network create "$container")
    network=$container
    prepare_named_husky
fi

"${docker_local[@]}" run --detach --pull=never --name "$container" --cidfile "$fixture/keycloak.cid" \
    --network "$network" --publish "$publish" \
    --env KC_BOOTSTRAP_ADMIN_USERNAME --env KC_BOOTSTRAP_ADMIN_PASSWORD \
    --env KC_HTTPS_CERTIFICATE_FILE=/id2-tls/edge.crt --env KC_HTTPS_CERTIFICATE_KEY_FILE=/id2-tls/edge.key \
    --mount "type=bind,src=$fixture/tls,target=/id2-tls,readonly" \
    "$image" start-dev --hostname="$hostname" --http-enabled=false >/dev/null
if (( named )); then
    server="https://$(loopback_address "$container" 8443)"
    export HUSKY_KEYCLOAK_REALM=husky
else
    server=$hostname
    public_base="$server/husky/"
fi

ready="$server/realms/master/.well-known/openid-configuration"
for (( retry=0; retry<60; retry++ )); do
    if curl -q --noproxy '*' --fail --silent --max-time 1 --cacert "$ca" --output /dev/null "$ready"; then
        break
    fi
    sleep 1
done
curl -q --noproxy '*' --fail --silent --show-error --max-time 5 --cacert "$ca" --output /dev/null "$ready"
if curl -q --noproxy '*' --fail --silent --max-time 5 --output /dev/null "$ready"; then
    fail '未信任 fixture CA 的連線仍然成功。'
fi

args=(--server "$server" --public-base-url "$public_base" --ca-file "$ca"
      --client-secret-file "$fixture/client-secret")
python3 lab/keycloak/provision.py apply "${args[@]}" --accounts-file "$fixture/accounts.json"
if (( named )); then
    unset KC_BOOTSTRAP_ADMIN_USERNAME KC_BOOTSTRAP_ADMIN_PASSWORD
    run_named_acceptance
else
    python3 lab/keycloak/provision.py apply "${args[@]}"
    python3 lab/keycloak/provision.py check "${args[@]}"
    python3 lab/keycloak/smoke.py "${args[@]}" --accounts-file "$fixture/accounts.json"
fi
