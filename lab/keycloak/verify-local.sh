#!/usr/bin/env bash
set -euo pipefail
umask 077

cd "$(dirname "$0")/../.."
port=${HUSKY_ID2_PORT:-19462}
if [[ ! $port =~ ^[1-9][0-9]{3,4}$ ]] || (( port < 1024 || port > 65535 )); then
    echo 'HUSKY_ID2_PORT 需要介於 1024 至 65535。' >&2
    exit 1
fi

endpoint=${DOCKER_HOST:-}
if [[ -n ${DOCKER_CONTEXT:-} || -z $endpoint ]]; then
    endpoint=$(docker context inspect --format '{{ (index .Endpoints "docker").Host }}')
fi
if [[ $endpoint != unix:///* ]]; then
    echo 'ID2 驗證需要本機 Docker Unix socket。' >&2
    exit 1
fi
docker_local=(env -u DOCKER_HOST -u DOCKER_CONTEXT docker --host "$endpoint")
image=quay.io/keycloak/keycloak:26.0.8
"${docker_local[@]}" image inspect "$image" >/dev/null

mkdir -p .local
fixture=$(mktemp -d "$PWD/.local/husky-id2.XXXXXX")
container="${fixture##*/}"
started=0
cleanup() {
    if (( started )); then
        "${docker_local[@]}" stop "$container" >/dev/null || return 1
    fi
    rm -rf -- "$fixture"
}
trap cleanup EXIT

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

server="https://127.0.0.1:$port"
"${docker_local[@]}" run --detach --rm --pull=never --name "$container" --publish "127.0.0.1:$port:8443" \
    --env KC_BOOTSTRAP_ADMIN_USERNAME --env KC_BOOTSTRAP_ADMIN_PASSWORD \
    --env KC_HTTPS_CERTIFICATE_FILE=/id2-tls/edge.crt --env KC_HTTPS_CERTIFICATE_KEY_FILE=/id2-tls/edge.key \
    --mount "type=bind,src=$fixture/tls,target=/id2-tls,readonly" \
    "$image" start-dev --hostname="$server" --http-enabled=false >/dev/null
started=1

ca="$fixture/tls/edge.crt"
ready="$server/realms/master/.well-known/openid-configuration"
for (( retry=0; retry<60; retry++ )); do
    if curl --noproxy '*' --fail --silent --max-time 1 --cacert "$ca" --output /dev/null "$ready"; then
        break
    fi
    sleep 1
done
curl --noproxy '*' --fail --silent --show-error --max-time 5 --cacert "$ca" --output /dev/null "$ready"
if curl --noproxy '*' --fail --silent --max-time 5 --output /dev/null "$ready"; then
    echo '未信任 fixture CA 的連線仍然成功。' >&2
    exit 1
fi

args=(--server "$server" --public-base-url "$server/husky/" --ca-file "$ca"
      --client-secret-file "$fixture/client-secret")
python3 lab/keycloak/provision.py apply "${args[@]}" --accounts-file "$fixture/accounts.json"
python3 lab/keycloak/provision.py apply "${args[@]}"
python3 lab/keycloak/provision.py check "${args[@]}"
python3 lab/keycloak/smoke.py "${args[@]}" --accounts-file "$fixture/accounts.json"
