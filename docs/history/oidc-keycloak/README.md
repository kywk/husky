# Husky lab 身分來源

> 2026-12-22 歸檔。僅供重現 ID 期 Keycloak 佈建與來源准入。現行部署請用 [LDAP 指南](../../guides/user-guide.md#部署企業-ldap-具名登入)與[工作階段契約](../../api/session.md)。下列腳本以原專案根目錄為基準。

預設以 `husky` 為 Keycloak realm 名稱。佈建及驗證自訂名稱時設定 `HUSKY_KEYCLOAK_REALM`。`husky` 是 confidential OIDC client，使用授權碼、PKCE S256 與 `client_secret_basic`。管理員逐人授予 client role `husky.login`，Keycloak 才會發出授權碼。帳密、Keycloak 既有 SSO cookie 和 broker 回來的身分均須通過准入檢查。Husky API 另在已驗證的 ID token 檢查 `husky_roles`，其值為包含 `login` 的字串陣列。獲准者具有 Husky 全域管理權。[Keycloak 26.0.8 管理指南](https://www.keycloak.org/docs/26.0.8/server_admin/index.html)

## 佈建與重跑

腳本使用 Python 3.6 以上的標準函式庫。先備妥下列私有輸入。檔案權限設為 `0600`，由維運人員在版控外保管。

| 輸入 | 格式與用途 |
| --- | --- |
| `--accounts-file` | JSON 陣列兩筆，欄位皆為字串 `username`、`password`、`firstName`、`lastName`、`email`。帳號使用小寫字母、數字、`.`、`_`、`-`，各自使用不同帳號、Email 與至少 12 字元的隨機密碼。 |
| `--client-secret-file` | 一行隨機值，使用 `openssl rand -hex 32` 產生。Husky API 透過 `HUSKY_OIDC_CLIENT_SECRET_FILE` 讀取同一份機密的唯讀掛載。 |
| 管理憑證 | 佈建程序讀取 `KC_BOOTSTRAP_ADMIN_USERNAME` 與 `KC_BOOTSTRAP_ADMIN_PASSWORD`。既有環境可改用 `--admin-token-file`，提供可建立 realm 及管理該 realm 的短效 Admin REST bearer token。 |
| `--ca-file` | Keycloak 管理入口及 issuer 所需的 PEM 信任錨。公開 CA 已在系統信任庫時可省略。 |

從專案根目錄執行。`KEYCLOAK_SERVER` 是管理入口的完整 base URL，可含 Keycloak 子路徑。`HUSKY_BASE_URL` 是瀏覽器實際使用的入口，例如 `https://husky.lab.example/husky/`。管理入口和公開入口不同時，以 `--issuer` 傳入公開的 `https://<idp-host>[/<idp-prefix>]/realms/husky`。管理入口若透過本機 tunnel 可用 loopback HTTP，公開 issuer 仍使用 HTTPS。

```sh
python3 lab/keycloak/provision.py apply \
  --server "$KEYCLOAK_SERVER" --public-base-url "$HUSKY_BASE_URL" \
  --ca-file "$KEYCLOAK_CA_FILE" --client-secret-file "$HUSKY_CLIENT_SECRET_FILE" \
  --accounts-file "$HUSKY_ACCOUNTS_FILE"
```

首次 `apply` 一次建立 realm、client、准入流程與兩名獲准的本機帳號。已存在時，`apply` 與 `check` 都會核對 realm、client、准入流程、機密對應及公開 discovery。兩者在核對既有設定時可省略 `--accounts-file`。發現不符時，先核對目標環境，再由平台管理員審查並修正欄位。帳號名稱、密碼、角色指派和停權狀態由 Keycloak 管理員處理。

Realm 關閉公開註冊及自行寄送重設密碼信。管理員可使用 **Users → Credentials** 重設本機密碼，必要時標記臨時密碼。對指定成員加上 `Configure OTP` Required Action 可要求註冊 OTP。停用本機來源時，依停權步驟處理兩名本機帳號。LDAP 帳密由目錄管理。

## OIDC 與 `/husky/` 路由

用 [oidc.env.example](../../../lab/keycloak/oidc.env.example) 建立 API 服務的私有環境設定。`HUSKY_OIDC_ISSUER` 與 discovery 的 `issuer` 必須完全一致，包含 HTTPS 主機、連接埠和 Keycloak 子路徑。Keycloak 對外經反向代理時，`KC_HOSTNAME` 使用固定的公開 HTTPS base URL。配置代理轉送可信的原始 scheme 與 host，在公開路由提供 realm OIDC 端點與登入頁資源。管理入口留在平台管理網路。[Keycloak hostname 設定](https://www.keycloak.org/server/hostname) · [反向代理路徑](https://www.keycloak.org/server/reverseproxy)

| 用途 | 對外值 |
| --- | --- |
| Husky base URL、登出回站 | `https://<husky-host>/husky/` |
| 登入、回呼、登出 | `GET /husky/auth/login`、`GET /husky/auth/callback`、`POST /husky/auth/logout` |
| 工作階段 API | `GET /husky/api/v1/session` |
| OIDC issuer | `https://<idp-host>[/<idp-prefix>]/realms/husky` |
| Discovery | `<issuer>/.well-known/openid-configuration` |

API 在具名模式必須宣告准入方式，否則啟動失敗。lab 使用 `HUSKY_OIDC_REQUIRED_ROLE=login`。只有身分服務已在 client 層限制登入人員時，才改設 `HUSKY_OIDC_ALLOW_ANY_USER=true`。

登入嘗試存於 `__Secure-husky_oidc` cookie，以 client secret 衍生的金鑰加密驗章，10 分鐘到期。更換 client secret 後，進行中的登入需重新開始。授權碼單次使用由 Keycloak 保證。

回呼和登出回站各登記一個精確 URL。ID5 合併後，既有 TLS virtual host 把 `/husky/auth/` 交給 Go API，保留 query string。下例假設 Go API 在 upstream 根路徑註冊 `/auth/`。`/husky/api/v1/` 隨現有 API 路由轉送，Web 保有 `/husky/` 的 SPA 回退。

```nginx
location ^~ /husky/auth/ {
    access_log off;
    proxy_pass http://husky_api/auth/;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

從維運指定的位置取得 IdP TLS 簽發 CA 鏈，核對實際 hostname 的 SAN、指紋與效期。若 `edge.crt` 是私有 edge CA 或自簽 edge 的受信任 PEM，將它提供給瀏覽器信任庫、佈建 `--ca-file` 和 API 的 `HUSKY_OIDC_CA_FILE`。CA 檔以唯讀掛載交接；edge 私鑰由 TLS 端點保管。從 API 的實際執行環境核對 discovery、JWKS 與 TLS，並由瀏覽器開啟登入頁驗證同一路由。Keycloak 對上游目錄或 IdP 的出站信任另用 `KC_TRUSTSTORE_PATHS` 配置。[Keycloak 信任庫](https://www.keycloak.org/server/keycloak-truststore)

## 驗證入口

以下指令使用本機已有的 `quay.io/keycloak/keycloak:26.0.8`、Docker、Python 3、OpenSSL 及 curl。它用一個暫時的 loopback HTTPS 實例與獨立資料驗證，結束時停止該實例並清理私有測試資料。連接埠預設 `19462`，可由 `HUSKY_ID2_PORT` 指定。

```sh
bash lab/keycloak/verify-local.sh
```

驗證會執行 `apply`、重跑 `apply`、`check` 與 `smoke.py`，使用兩組真實授權碼向 Keycloak 換 token。Smoke 僅接受 loopback，檢查角色、不同 subject、S256、精確回呼與登出、SSO cookie 重用、未准入與停權。它在 Keycloak 端點驗證登入與 token 契約。Husky UI、資料庫工作階段與機器入口由 ID5 驗證。[ID2 驗收紀錄](../../tracking/handoff/ID2.md)

企業來源的欄位、啟停與停權程序見 [LDAP 與 SSO 範本](sources.md)。
