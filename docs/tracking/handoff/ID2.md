# ID2 身分來源與環境交接

`husky` realm、`husky` confidential client、兩名受邀本機帳號與 `husky.login` 准入已在本機隔離的 Keycloak 26.0.8 驗證。平台用 `provision.py apply` 建立設定，重跑或使用 `check` 核對既有設定。[佈建與 CA 手冊](../../history/oidc-keycloak/README.md) · [API 環境範本](../../../lab/keycloak/oidc.env.example)

| 驗收 | 操作與預期 | 本機結果 |
| --- | --- | --- |
| AUTH-01 | 使用兩位獲准帳號完成授權碼與 PKCE S256，透過 `client_secret_basic` 換 token。兩位各有自己的 subject。 | 通過。在 `fullScopeAllowed=false` 下，兩組 ID token 都含 `husky_roles: ["login"]`。 |
| AUTH-01 | 測試有效但無 `husky.login` 的帳號、缺少 PKCE、未登記的 `/husky/` 回呼與登出回站網址。 | 通過。未准入帳號無授權碼，缺少 PKCE 或使用未登記網址遭拒。登出後原 SSO cookie 無法取得新授權碼。 |
| AUTH-05 | 用既有 Keycloak SSO cookie 重登入。移除角色，再停用測試帳號並清除 Keycloak sessions。 | 通過。撤角色前可重用 cookie，撤角色後舊 cookie 也拿不到新授權碼。停用帳號無法用有效密碼重新登入。 |
| 佈建與 TLS | 對新 realm 執行 `apply`，再重跑 `apply` 及 `check`。用自簽 fixture PEM 核對 HTTPS discovery，另測未配置此 CA。 | 通過。既有 realm 可重跑，兩名初始帳號可繼續登入。信任 PEM 時 discovery 可讀，缺少時 TLS 驗證失敗。 |

重跑 `bash lab/keycloak/verify-local.sh`。腳本使用現有映像、暫時的 loopback TLS 入口及獨立資料。Python 部署腳本已用 3.6 語法解析檢查。本機 smoke 在隔離 Keycloak 端點驗證 OIDC 與准入。

ID5 將實際 HTTPS origin、Keycloak issuer、機密掛載路徑及 edge 信任 PEM 填入部署，完成 `/husky/` 瀏覽器走查、Husky session 主動撤銷與效期、舊開發 Token 拒絕、機器驗證及回切。ID2 的環境範本採 15 分鐘 Husky 絕對效期。實際 lab 路由、公開 CA 與應用程式 AUTH 驗收待切換階段執行。

ID6 使用企業測試 LDAP／OIDC／SAML 與各自的准入清單、CA／簽章信任、測試身分和停權操作窗口，逐一驗證來源啟停、未准入、既有 SSO session、停權傳播時限及隔離來源故障。[LDAP 與 SSO 設定範本](../../history/oidc-keycloak/sources.md)
