#!/usr/bin/env python3
"""Exercise Keycloak 26.0.8 against a disposable HTTPS loopback instance."""

import argparse
import base64
import hashlib
import json
import secrets
import sys
import time
from html.parser import HTMLParser
from http.cookiejar import CookieJar
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qs, urlencode, urlsplit
from urllib.request import (HTTPCookieProcessor, HTTPSHandler, ProxyHandler, Request,
                            build_opener)

from provision import (ADMIN_REALM, CLAIM, CLIENT, ROLE, Keycloak, NoRedirect, ValidationError,
                       add_connection_args, connection, discovery, read_accounts, read_client_secret,
                       realm_config, seed_user, verify_realm)


def require(condition, message):
    if not condition:
        raise ValidationError(message)


class LoginForm(HTMLParser):
    action = None

    def handle_starttag(self, tag, attributes):
        data = dict(attributes)
        if tag == "form" and data.get("id") == "kc-form-login":
            self.action = data.get("action")


class Browser:
    def __init__(self, issuer, public_base, context, metadata):
        self.issuer = issuer
        self.public_base = public_base
        self.callback = public_base + "auth/callback"
        self.metadata = metadata
        self.opener = build_opener(ProxyHandler({}), NoRedirect(), HTTPSHandler(context=context),
                                   HTTPCookieProcessor(CookieJar()))

    def request(self, url, form=None):
        # Follow only internal realm redirects. The app callback is observed at the boundary.
        for _ in range(10):
            require(url.startswith(self.issuer + "/"), "登入流程導向了 issuer 範圍外的端點。")
            data = urlencode(form).encode() if form is not None else None
            try:
                with self.opener.open(Request(url, data=data), timeout=10) as response:
                    return response.status, "", response.read().decode()
            except HTTPError as error:
                with error:
                    status, location = error.code, error.headers.get("Location", "")
                    if status not in (302, 303) or not location.startswith(self.issuer + "/"):
                        return status, location, ""
                    url, form = location, None
        raise ValidationError("Keycloak 內部登入導向次數超過預期。")

    def authorize(self, account=None, pkce=True, **overrides):
        verifier = secrets.token_urlsafe(32)
        challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).rstrip(b"=").decode()
        nonce, state = secrets.token_urlsafe(18), secrets.token_urlsafe(18)
        params = {"client_id": CLIENT, "redirect_uri": self.callback, "response_type": "code",
                  "scope": "openid profile email", "nonce": nonce, "state": state}
        if pkce:
            params.update(code_challenge=challenge, code_challenge_method="S256")
        params.update(overrides)
        status, location, html = self.request(self.metadata["authorization_endpoint"] + "?" + urlencode(params))
        if account and status == 200:
            form = LoginForm()
            form.feed(html)
            require(form.action and form.action.startswith(self.issuer + "/login-actions/"),
                    "未收到預期的 Keycloak 帳密表單。")
            status, location, _ = self.request(form.action, {key: account[key] for key in ("username", "password")})
        code = None
        if status in (302, 303) and location.partition("?")[0] == self.callback:
            query = parse_qs(urlsplit(location).query)
            require(query.get("state") == [state], "回呼的 state 不符。")
            code = query.get("code", [None])[0]
        return code, verifier, nonce, status

    def exchange(self, result, secret, context):
        code, verifier, nonce, _ = result
        require(code, "已准入帳號未取得授權碼。")
        basic = base64.b64encode((CLIENT + ":" + secret).encode()).decode()
        _, tokens = Keycloak(self.issuer, context).request("/protocol/openid-connect/token", form={
            "grant_type": "authorization_code", "redirect_uri": self.callback, "code": code,
            "code_verifier": verifier,
        }, headers={"Authorization": "Basic " + basic})
        token = tokens["id_token"]
        # Claim inspection is against the verified TLS token endpoint. Husky validates JWT signatures in ID3.
        payload = token.split(".")[1]
        claims = json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)).decode())
        require(claims.get(CLAIM) == [ROLE], "ID token 的 husky_roles 需為 [\"login\"]。")
        require(claims.get("iss") == self.issuer and claims.get("aud") in (CLIENT, [CLIENT])
                and claims.get("nonce") == nonce and claims.get("sub") and claims.get("exp", 0) > time.time(),
                "ID token 的 issuer、audience、nonce、subject 或效期不符。")
        return token, claims["sub"]

    def logout(self, token, redirect):
        params = {"id_token_hint": token, "post_logout_redirect_uri": redirect}
        return self.request(self.metadata["end_session_endpoint"] + "?" + urlencode(params))[:2]


def check_revocation(api, context, get_browser, client_secret):
    _, clients = api.request(ADMIN_REALM + "/clients?" + urlencode({"clientId": CLIENT}))
    client_id = clients[0]["id"]
    _, role = api.request(ADMIN_REALM + "/clients/" + client_id + "/roles/" + ROLE)
    username = "id2-smoke-" + secrets.token_hex(6)
    account = {"username": username, "firstName": "ID2", "lastName": "Smoke",
               "email": username + "@example.test", "password": secrets.token_urlsafe(32)}
    user = seed_user(account)
    del user["clientRoles"]
    api.request(ADMIN_REALM + "/users", expected=(201,), body=user)
    _, users = api.request(ADMIN_REALM + "/users?" + urlencode({"username": username, "exact": "true"}))
    user_path = ADMIN_REALM + "/users/" + users[0]["id"]
    mapping = user_path + "/role-mappings/clients/" + client_id
    try:
        require(not get_browser().authorize(account)[0], "未獲准帳號取得了授權碼。")
        api.request(mapping, expected=(204,), body=[role])
        browser = get_browser()
        browser.exchange(browser.authorize(account), client_secret, context)
        require(browser.authorize(prompt="none")[0], "未建立可重用的 Keycloak SSO cookie。")
        api.request(mapping, expected=(204,), method="DELETE", body=[role])
        require(not browser.authorize(prompt="none")[0], "移除角色後仍能用 Keycloak SSO cookie 取得授權碼。")
        api.request(mapping, expected=(204,), body=[role])
        api.request(user_path, expected=(204,), method="PUT", body={"enabled": False})
        api.request(user_path + "/logout", expected=(204,), method="POST")
        require(not get_browser().authorize(account)[0], "停權帳號取得了新的授權碼。")
    finally:
        api.request(user_path, expected=(204,), method="DELETE")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    add_connection_args(parser)
    parser.add_argument("--accounts-file", required=True)
    args = parser.parse_args()
    public_base, server, issuer, context = connection(args)
    for url in (public_base, server, issuer):
        require(urlsplit(url).hostname in {"127.0.0.1", "::1"}, "Smoke 僅能在本機 loopback fixture 執行。")
    client_secret = read_client_secret(args.client_secret_file)
    api = Keycloak(server, context)
    api.authenticate(args.admin_token_file)
    verify_realm(api, realm_config(public_base, client_secret), client_secret)
    metadata = discovery(issuer, context)

    def get_browser():
        return Browser(issuer, public_base, context, metadata)

    subjects = set()
    for account in read_accounts(args.accounts_file):
        browser = get_browser()
        token, subject = browser.exchange(browser.authorize(account), client_secret, context)
        subjects.add(subject)
        require(browser.logout(token, public_base + "other")[0] == 400, "未登記的登出回站網址未遭拒。")
        require(browser.logout(token, public_base) == (302, public_base), "OIDC 登出未導向已登記的網址。")
        require(not browser.authorize(prompt="none")[0], "登出後仍能重用 Keycloak SSO cookie。")
    require(len(subjects) == 2, "兩名已准入帳號需要各自的 subject。")
    require(get_browser().authorize(redirect_uri=public_base + "other")[3] == 400, "未登記的回呼網址未遭拒。")
    require(get_browser().authorize(pkce=False)[3] in (302, 400), "缺少 PKCE 仍能到達登入頁。")
    check_revocation(api, context, get_browser, client_secret)
    print('AUTH-01、AUTH-05（Keycloak）：兩組授權碼換 token、husky_roles=["login"]、'
          '精確回呼與登出、S256、未准入與停權拒絕均通過。')


if __name__ == "__main__":
    try:
        main()
    except ValidationError as error:
        sys.exit(str(error))
    except (OSError, URLError, ValueError, KeyError, TypeError, IndexError):
        sys.exit("Smoke 讀取私有設定或 Keycloak 回應失敗。")
