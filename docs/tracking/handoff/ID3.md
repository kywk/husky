# ID3 OIDC 與登入畫面

OIDC 模式以 go-oidc 驗證身分，由 Go API 交換授權碼及建立 PostgreSQL 工作階段。React 以 session API 還原登入，保留深層連結，並在工作階段到期、撤銷或登出後顯示登入畫面。既有開發模式繼續支援開發管理員 Token。

## 整合契約

- ID1 的 `provider.SessionStore` 由 `*store.Store` 實作。`server.New` 將 `Options.BrowserAuth` 用作 `Identity`。API 啟動時在 OIDC 模式啟用 ID4 的 `NamedUsersAreGlobalAdmins`。
- `HUSKY_AUTH_MODE=oidc` 搭配公開 HTTPS 入口、issuer、client ID 與機密檔。lab 設定 `HUSKY_OIDC_REQUIRED_ROLE=login`，由 API 檢查已驗證 ID token 的 `husky_roles`。 [部署設定](../../guides/user-guide.md#部署-oidc-具名登入)
- lab 代理 `/husky/auth/callback` 到 `/auth/callback`，並代理 `/husky/api/v1/session` 到 `/api/v1/session`。登出先撤銷本地工作階段，支援時再由瀏覽器前往 IdP 的登出端點。 [工作階段 API](../../api/session.md)
- 登入與回呼須抵達同一 API 行程。重新啟動 API 後，未完成的登入須重新開始。已簽發的工作階段由 PostgreSQL 查驗。

## 驗證結果

| 驗收 | 證據 |
| --- | --- |
| AUTH-01 | 本機 TLS 測試 issuer 驗證指定 CA、client secret Basic 驗證、正確 ID token 准入與角色不足。錯誤設定與 issuer 無法存取時拒絕啟用或登入。 |
| AUTH-02 | Go 驗證 PKCE S256、state、nonce、簽章、issuer、audience、效期、重放與站外返回。PostgreSQL 案例驗證 Cookie、具名寫入、CSRF 與期限。Chromium 以替身 API 驗證 `/husky/` 深層連結、重新整理、寫入、登出與 401 返回登入。 |
| AUTH-05 | PostgreSQL 案例驗證登出、重新登入時撤銷舊 Cookie、停用後立即拒絕舊工作階段及新登入。具名模式拒絕開發 Bearer，既有開發管理員測試通過。 |

以 Go 1.25.0 執行 `go test -v ./cmd/api ./internal/server -run 'Test(APIAuthOptions|OIDCBrowser|DevelopmentAdminGate)' -count=1`，使用隔離 PostgreSQL schema。前端通過 `npm run build -- --base=/husky/`，以及 `HUSKY_PLAYWRIGHT_SUBPATH=1 PLAYWRIGHT_CHROMIUM_CHANNEL=chrome npm test -- tests/session.spec.ts --workers=1` 的 3 個測試。

真實 Keycloak lab 路由、雙帳號與機器入口由 ID5 整合驗收。LDAP／企業 SSO 與來源停權時限由 ID6 實測。主動撤銷對下一次請求有效，外部停權時限仍取決於 IdP 准入與部署設定的 session TTL。
