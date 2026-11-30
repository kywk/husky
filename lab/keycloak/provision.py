#!/usr/bin/env python3
"""Create or verify the dedicated Husky lab realm using Keycloak's Admin API."""

import argparse
import json
import os
import re
import secrets
import ssl
import stat
import sys
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import (HTTPSHandler, HTTPRedirectHandler, ProxyHandler, Request,
                            build_opener)


REALM = os.getenv("HUSKY_KEYCLOAK_REALM", "husky")
if not re.fullmatch(r"[a-zA-Z0-9_-]+", REALM):
    sys.exit("Keycloak realm 名稱僅允許英數、底線與連字號。")
CLIENT = "husky"
ROLE = "login"
CLAIM = "husky_roles"
ADMIN_REALM = "/admin/realms/" + REALM
BROWSER = "husky-browser"
BROKER_FIRST = "husky-broker-linked-only"
BROKER_POST = "husky-broker-admission"
ROLE_CONFIG = "require-husky-login"
ACCOUNT_FIELDS = {"username", "password", "firstName", "lastName", "email"}


class ValidationError(Exception):
    pass


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def base_url(value, label, allow_loopback_http=False):
    url = urlsplit(value)
    loopback = url.hostname in {"127.0.0.1", "::1", "localhost"}
    if (url.scheme != "https" and not (allow_loopback_http and loopback and url.scheme == "http")
            or not url.hostname or url.username is not None or url.password is not None
            or any(char in value for char in "?#*\\%") or any(char.isspace() for char in value)
            or not re.fullmatch(r"(/[A-Za-z0-9._~-]+)*/?", url.path)
            or any(part in {".", ".."} for part in url.path.split("/"))):
        raise ValidationError(label + " 需要明確的 HTTPS 網址及路徑。")
    return value.rstrip("/")


def private_text(path, label):
    with Path(path).open(encoding="utf-8") as stream:
        mode = os.fstat(stream.fileno()).st_mode
        if not stat.S_ISREG(mode) or mode & 0o077:
            raise ValidationError(label + " 需要僅檔案持有者可讀的普通檔案（例如 0600）。")
        return stream.read()


def read_accounts(path):
    accounts = json.loads(private_text(path, "測試帳號檔"))
    if not isinstance(accounts, list) or len(accounts) != 2:
        raise ValidationError("測試帳號檔需要 JSON 陣列兩筆。")
    for account in accounts:
        if (not isinstance(account, dict) or account.keys() != ACCOUNT_FIELDS
                or any(not isinstance(value, str) or not value.strip() for value in account.values())):
            raise ValidationError("每筆測試帳號需要 username、password、firstName、lastName、email。")
        if (not re.fullmatch(r"[a-z0-9][a-z0-9._-]{2,63}", account["username"])
                or not re.fullmatch(r"[^@\s]+@[^@\s]+\.[^@\s]+", account["email"])
                or len(account["password"]) < 12):
            raise ValidationError("測試帳號需要小寫帳號名稱、有效 Email 與至少 12 字元的密碼。")
    for key in ("username", "email", "password"):
        if accounts[0][key].lower() == accounts[1][key].lower():
            raise ValidationError("兩筆測試帳號需要各自的 username、email 與 password。")
    return accounts


def read_client_secret(path):
    value = private_text(path, "Client secret 檔").rstrip("\r\n")
    # URL-safe text allows the same value to be used by both OIDC Basic implementations.
    if not re.fullmatch(r"[A-Za-z0-9_~-]{32,256}", value):
        raise ValidationError("Client secret 需要 32 至 256 個 URL-safe 字元。")
    return value


def tls_context(ca_file):
    context = ssl.create_default_context()
    if ca_file:
        context.load_verify_locations(cafile=ca_file)
    return context


class Keycloak:
    def __init__(self, server, context):
        self.server = server
        self.opener = build_opener(ProxyHandler({}), NoRedirect(), HTTPSHandler(context=context))
        self.token = None

    def request(self, path, expected=(200,), body=None, form=None, headers=None, method=None):
        headers = dict(headers or {}, Accept="application/json")
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        if form is not None:
            headers["Content-Type"] = "application/x-www-form-urlencoded"
            data = urlencode(form).encode()
        request = Request(self.server + path, data=data, headers=headers, method=method)
        try:
            with self.opener.open(request, timeout=10) as response:
                if response.status not in expected:
                    raise ValidationError("Keycloak 回應 HTTP {}。".format(response.status))
                content = response.read()
                return response.status, json.loads(content) if content else None
        except HTTPError as error:
            with error:
                if error.code in expected:
                    return error.code, None
                raise ValidationError("Keycloak {} {} 回應 HTTP {}。".format(
                    request.get_method(), path.split("?", 1)[0], error.code)) from None

    def authenticate(self, token_file):
        if token_file:
            self.token = private_text(token_file, "管理 Token 檔").strip()
        else:
            username = os.environ.get("KC_BOOTSTRAP_ADMIN_USERNAME")
            password = os.environ.get("KC_BOOTSTRAP_ADMIN_PASSWORD")
            if not username or not password:
                raise ValidationError("請在私有程序環境設定 KC_BOOTSTRAP_ADMIN_USERNAME/PASSWORD。")
            _, response = self.request("/realms/master/protocol/openid-connect/token", form={
                "client_id": "admin-cli", "grant_type": "password", "username": username, "password": password,
            })
            self.token = response.get("access_token")
        if not self.token or any(char.isspace() for char in self.token):
            raise ValidationError("無法取得有效的 Keycloak 管理 Token。")


def flow(alias, *steps, **options):
    executions = []
    for priority, (requirement, name, target_type) in enumerate(steps, 1):
        execution = {"requirement": requirement, "priority": 10 * priority,
                     "authenticatorFlow": target_type == "flow"}
        if target_type == "flow":
            execution["flowAlias"] = name
        else:
            execution["authenticator"] = name
        if target_type == "role":
            execution["authenticatorConfig"] = ROLE_CONFIG
        executions.append(execution)
    return dict({"alias": alias, "providerId": "basic-flow", "builtIn": False,
                 "topLevel": False, "authenticationExecutions": executions}, **options)


def authentication_flows(browser_id):
    def role_steps():
        return (("REQUIRED", "conditional-user-role", "role"),
                ("REQUIRED", "allow-access-authenticator", "execution"))

    return [
        flow(BROWSER, ("REQUIRED", "husky-identify", "flow"),
             ("REQUIRED", "husky-browser-admission", "flow"), topLevel=True, id=browser_id),
        flow("husky-identify", ("ALTERNATIVE", "auth-cookie", "execution"),
             ("ALTERNATIVE", "identity-provider-redirector", "execution"),
             ("ALTERNATIVE", "husky-password", "flow")),
        flow("husky-password", ("REQUIRED", "auth-username-password-form", "execution"),
             ("CONDITIONAL", "husky-conditional-otp", "flow")),
        flow("husky-conditional-otp", ("REQUIRED", "conditional-user-configured", "execution"),
             ("REQUIRED", "auth-otp-form", "execution")),
        # An empty required flow fails when the positive role condition is skipped.
        flow("husky-browser-admission", ("CONDITIONAL", "husky-browser-has-role", "flow")),
        flow("husky-browser-has-role", *role_steps()),
        flow(BROKER_POST, ("CONDITIONAL", "husky-broker-has-role", "flow"), topLevel=True),
        flow("husky-broker-has-role", *role_steps()),
        flow(BROKER_FIRST, ("REQUIRED", "deny-access-authenticator", "execution"), topLevel=True),
    ]


def realm_config(public_base, client_secret):
    # The import representation needs a flow ID for the client's browser override.
    browser_id = "f7cc0aa6-1c0d-4f1c-9c5d-1441fe0a534a"
    return {
        "realm": REALM, "enabled": True, "sslRequired": "all",
        "registrationAllowed": False, "resetPasswordAllowed": False,
        "loginWithEmailAllowed": False, "duplicateEmailsAllowed": False,
        "rememberMe": False, "bruteForceProtected": True,
        "ssoSessionIdleTimeout": 900, "ssoSessionMaxLifespan": 1800,
        "accessTokenLifespan": 300, "accessCodeLifespan": 60,
        "roles": {"client": {CLIENT: [{"name": ROLE, "clientRole": True}]}},
        "authenticatorConfig": [{"alias": ROLE_CONFIG, "config": {"condUserRole": CLIENT + "." + ROLE}}],
        "authenticationFlows": authentication_flows(browser_id),
        "clients": [{
            "clientId": CLIENT, "enabled": True, "protocol": "openid-connect",
            "publicClient": False, "bearerOnly": False, "clientAuthenticatorType": "client-secret",
            "standardFlowEnabled": True, "implicitFlowEnabled": False,
            "directAccessGrantsEnabled": False, "serviceAccountsEnabled": False,
            "fullScopeAllowed": False, "webOrigins": [], "secret": client_secret,
            "redirectUris": [public_base + "auth/callback"],
            "attributes": {
                "pkce.code.challenge.method": "S256", "post.logout.redirect.uris": public_base,
                "oauth2.device.authorization.grant.enabled": "false", "oidc.ciba.grant.enabled": "false",
            },
            "authenticationFlowBindingOverrides": {"browser": browser_id},
            "defaultClientScopes": ["profile", "email"], "optionalClientScopes": [],
            "protocolMappers": [{
                "name": "husky-login-roles", "protocol": "openid-connect",
                "protocolMapper": "oidc-usermodel-client-role-mapper",
                "config": {"usermodel.clientRoleMapping.clientId": CLIENT, "claim.name": CLAIM,
                           "jsonType.label": "String", "multivalued": "true", "id.token.claim": "true",
                           "access.token.claim": "false", "userinfo.token.claim": "false"},
            }],
        }],
    }


def seed_user(account):
    return dict({key: account[key] for key in ACCOUNT_FIELDS - {"password"}}, enabled=True,
                credentials=[{"type": "password", "value": account["password"], "temporary": False}],
                clientRoles={CLIENT: [ROLE]})


def require_matches(actual, expected, label):
    for key, value in expected.items():
        if actual.get(key) != value:
            raise ValidationError("{} 的 {} 與 ID2 契約不符。".format(label, key))


def verify_realm(api, desired, client_secret):
    _, current = api.request(ADMIN_REALM + "/partial-export?exportClients=true&exportGroupsAndRoles=true",
                             method="POST")
    require_matches(current, {key: value for key, value in desired.items()
                              if key not in {"roles", "authenticatorConfig", "authenticationFlows", "clients"}}, REALM)

    flows = {item["alias"]: item for item in current["authenticationFlows"]}
    for expected in desired["authenticationFlows"]:
        found = flows.get(expected["alias"], {})
        require_matches(found, {key: expected[key] for key in ("providerId", "builtIn", "topLevel")}, expected["alias"])
        steps = ("requirement", "authenticator", "flowAlias", "authenticatorConfig", "authenticatorFlow")
        actual_steps = found["authenticationExecutions"]
        if ([tuple(step.get(key) for key in steps) for step in actual_steps]
                != [tuple(step.get(key) for key in steps) for step in expected["authenticationExecutions"]]):
            raise ValidationError("{} 的流程順序或條件已變更。".format(expected["alias"]))
    configs = {item["alias"]: item["config"] for item in current["authenticatorConfig"]}
    require_matches(configs, {ROLE_CONFIG: desired["authenticatorConfig"][0]["config"]}, "准入條件")

    clients = {item["clientId"]: item for item in current["clients"]}
    actual = clients.get(CLIENT, {})
    expected = desired["clients"][0]
    require_matches(actual, {key: value for key, value in expected.items() if key not in {
        "secret", "attributes", "protocolMappers", "authenticationFlowBindingOverrides", "defaultClientScopes",
    }}, CLIENT)
    if set(actual.get("defaultClientScopes", [])) != set(expected["defaultClientScopes"]):
        raise ValidationError("Husky client 的預設 scope 與 ID2 契約不符。")
    require_matches(actual["attributes"], expected["attributes"], "Husky client attributes")
    require_matches(actual["authenticationFlowBindingOverrides"], {"browser": flows[BROWSER]["id"]}, CLIENT)
    mappers = actual["protocolMappers"]
    mapper = expected["protocolMappers"][0]
    if len(mappers) != 1:
        raise ValidationError("Husky client 的 protocol mapper 已變更。")
    require_matches(mappers[0], {key: mapper[key] for key in ("name", "protocol", "protocolMapper")}, "ID token mapper")
    require_matches(mappers[0]["config"], mapper["config"], "ID token claim")

    client_roles = current["roles"]["client"].get(CLIENT, [])
    if ROLE not in {role["name"] for role in client_roles}:
        raise ValidationError("Husky client 缺少准入角色。")
    for provider in current.get("identityProviders", []):
        if provider.get("enabled"):
            require_matches(provider, {"firstBrokerLoginFlowAlias": BROKER_FIRST,
                                       "postBrokerLoginFlowAlias": BROKER_POST}, "啟用中的 SSO 來源")
    _, credential = api.request(ADMIN_REALM + "/clients/" + actual["id"] + "/client-secret")
    if not secrets.compare_digest(credential.get("value", ""), client_secret):
        raise ValidationError("Client secret 檔與 Keycloak 目前設定不符。")


def discovery(issuer, context):
    _, metadata = Keycloak(issuer, context).request("/.well-known/openid-configuration")
    endpoints = {"authorization_endpoint": "auth", "token_endpoint": "token",
                 "jwks_uri": "certs", "end_session_endpoint": "logout"}
    require_matches(metadata, dict({"issuer": issuer}, **{
        key: issuer + "/protocol/openid-connect/" + value for key, value in endpoints.items()
    }), "OIDC discovery")
    if ("S256" not in metadata.get("code_challenge_methods_supported", [])
            or "client_secret_basic" not in metadata.get("token_endpoint_auth_methods_supported", [])):
        raise ValidationError("OIDC discovery 缺少 S256 或 client_secret_basic。")
    return metadata


def add_connection_args(parser):
    parser.add_argument("--server", required=True, help="Keycloak 管理 base URL，可含 Keycloak 子路徑")
    parser.add_argument("--issuer", help="Keycloak 公開 issuer，預設為 <server>/realms/<realm>")
    parser.add_argument("--public-base-url", required=True, help="Husky 公開 HTTPS base URL，包含部署前綴")
    parser.add_argument("--ca-file", help="由維運提供的 PEM CA，保留系統 CA")
    parser.add_argument("--client-secret-file", required=True, help="Husky confidential client 的私有 secret 檔")
    parser.add_argument("--admin-token-file", help="既有 Admin REST Token 的私有檔案")


def connection(args):
    public_base = base_url(args.public_base_url, "Husky public base URL") + "/"
    server = base_url(args.server, "Keycloak 管理端", allow_loopback_http=True)
    issuer = base_url(args.issuer or server + "/realms/" + REALM, "Keycloak issuer")
    if not issuer.endswith("/realms/" + REALM):
        raise ValidationError(f"Keycloak issuer 需要以 /realms/{REALM} 結尾。")
    return public_base, server, issuer, tls_context(args.ca_file)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("apply", "check"))
    add_connection_args(parser)
    parser.add_argument("--accounts-file", help="首次 apply 的兩名本機測試帳號私有 JSON")
    args = parser.parse_args()
    public_base, server, issuer, context = connection(args)
    client_secret = read_client_secret(args.client_secret_file)
    desired = realm_config(public_base, client_secret)
    api = Keycloak(server, context)
    api.authenticate(args.admin_token_file)
    status, _ = api.request(ADMIN_REALM, expected=(200, 404))
    created = False
    if status == 404:
        if args.command != "apply" or not args.accounts_file:
            raise ValidationError("Realm 尚未建立，首次 apply 需要 --accounts-file。")
        desired["users"] = [seed_user(account) for account in read_accounts(args.accounts_file)]
        status, _ = api.request("/admin/realms", expected=(201, 409), body=desired)
        created = status == 201
        del desired["users"]

    verify_realm(api, desired, client_secret)
    discovery(issuer, context)
    print("{} 已{}，client 准入與 OIDC discovery 核對通過。".format(REALM, "建立" if created else "存在"))


if __name__ == "__main__":
    try:
        main()
    except ValidationError as error:
        sys.exit(str(error))
    except URLError:
        sys.exit("連線失敗。請確認服務、連接埠、TLS 信任錨及憑證主機名稱。")
    except (OSError, ValueError, KeyError, TypeError):
        sys.exit("讀取私有輸入檔、CA 或 Keycloak 回應失敗。")
