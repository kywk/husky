# 具名工作階段與企業 LDAP 認證契約

[English](../en/api/session.md) | 繁體中文

瀏覽器以 `GET /api/v1/session` 還原登入狀態。部署在 `/husky/` 時，瀏覽器使用 `/husky/api/v1/session`。

本專案自 TW 期起全面採用**企業 LDAP／AD 直接驗證**，移除 OIDC 相關路由（`/auth/callback`）與相依套件，僅保留 `ldap` 與開發環境專用的 `development` 兩種模式。

## 端點契約

### `GET /api/v1/session`

| HTTP | 回應 |
| --- | --- |
| 200 | [有效的工作階段](session.json)。`user.id` 是穩定的 Husky 使用者 ID，`user.displayName` 與選填的 `user.email` 是目前的個人資料。`expiresAt` 是絕對到期時間，`csrfToken` 供所有寫入請求攜帶於 `X-CSRF-Token`。 |
| 401 | `{"code":"unauthenticated"}`。適用於缺少有效 Cookie、工作階段過期或已撤銷，以及使用者已停用。 |
| 404 | `{"code":"auth_not_enabled"}`。API 使用開發模式（`HUSKY_AUTH_MODE=development`）時回傳。 |
| 503 | `{"code":"authentication_unavailable"}`。工作階段查詢暫時無法完成。 |

回應使用 `Cache-Control: no-store`。

### `POST /auth/login`

由瀏覽器登入頁以 `Content-Type: application/json` 送出企業帳號與密碼，不經由跨站重導：

```json
{
  "username": "alice",
  "password": "secret"
}
```

- **安全檢查**：
  1. 強制驗證 `Origin` 標頭須完全符合 `HUSKY_PUBLIC_BASE_URL` 的 `scheme://host`。
  2. 拒絕空 `username` 或空 `password`（防止 LDAP 匿名綁定），並以 `ldap.EscapeFilter` 跳脫查詢字元。
  3. 套用 API 層雙維度限流（依來源 IP 與帳號），防止暴力破解與觸發 AD 鎖帳。
  4. 請求與回應均帶 `Cache-Control: no-store`，絕不記錄密碼至日誌或稽核表。

| HTTP | 回應 |
| --- | --- |
| 200 | 回傳與 `GET /api/v1/session` 相同的 `Session` JSON，並寫入符合部署路徑的 `__Secure-husky_session` Cookie（`Secure`、`HttpOnly`、`SameSite=Lax`）。前端可直接進入原深層連結頁面，無須全頁跳轉。若原本帶有舊工作階段 Cookie，於簽發新工作階段前先撤銷舊工作階段。 |
| 400 | `{"code":"invalid_request"}`。缺少必填欄位或非 JSON 請求。 |
| 401 | `{"code":"invalid_credentials"}`。帳號不存在、查詢不唯一、密碼錯誤或 LDAP 帳號停用／鎖定（統一錯誤碼，不洩漏帳號是否存在）。 |
| 403 | `{"code":"forbidden"}`。Origin 不符、帳號已於 Husky 停用，或通過驗密但不在允許登入的 LDAP 群組內。 |
| 429 | `{"code":"rate_limited"}`。觸發登入頻率限制，回應附 `Retry-After` 標頭。 |
| 503 | `{"code":"authentication_unavailable"}`。無法連線至企業 LDAP 或連線逾時。 |

### `POST /auth/logout`

驗證 `__Secure-husky_session` Cookie、`Origin` 與 `X-CSRF-Token`，撤銷資料庫工作階段並清除 Cookie，固定回傳 `204 No Content`。

在 `/husky/` 部署時，以上外部路徑皆以 `/husky` 開頭。`ldap` 模式拒絕人員 API 的 `Authorization: Bearer` 請求（回 `401`）；有效工作階段的寫入請求（非 `GET`/`HEAD`/`OPTIONS`）若缺少或帶有錯誤的 `X-CSRF-Token` 或異常 `Origin`，回 `403 {"code":"forbidden"}`。

## 企業 LDAP 環境變數

| 環境變數 | 必填 | 說明與預設值 |
| --- | --- | --- |
| `HUSKY_AUTH_MODE` | 是 | `ldap` 或 `development`（未設時視為 `development`）。 |
| `HUSKY_PUBLIC_BASE_URL` | `ldap` 必填 | 部署對外 HTTPS 網址（如 `https://husky.example/husky/`），用於 Cookie `Path`、HSTS 與 `Origin` 驗證。 |
| `HUSKY_LDAP_URL` | `ldap` 必填 | `ldaps://host:636` 或 `ldap://host:389`（若用 `ldap://` 必須啟用 `HUSKY_LDAP_STARTTLS=true`，否則啟動失敗）。 |
| `HUSKY_LDAP_STARTTLS` | 否 | `true`/`false`（預設 `false`）；使用 `ldap://` 時必填 `true`。 |
| `HUSKY_LDAP_CA_FILE` | 否 | 自訂企業 CA PEM 路徑，附加至系統憑證池，強制 TLS 1.2+。 |
| `HUSKY_LDAP_ISSUER` | 否 | 綁定 `user_identities.issuer` 的穩定目錄識別碼；預設為正規化後的 `HUSKY_LDAP_URL + "/" + HUSKY_LDAP_BASE_DN`。 |
| `HUSKY_LDAP_BIND_DN` | 否 | 查詢用服務帳號 DN（企業 AD／封閉目錄建議必填）。 |
| `HUSKY_LDAP_BIND_PASSWORD_FILE` | 搭配 Bind DN | 服務帳號密碼檔路徑（如 `/etc/husky/ldap-bind-password`，`chmod 400`）。 |
| `HUSKY_LDAP_BASE_DN` | `ldap` 必填 | 使用者查詢基底 DN（如 `DC=corp,DC=example,DC=com`）。 |
| `HUSKY_LDAP_USER_FILTER` | 否 | 使用者查詢篩選器（含單一 `%s` 佔位符），預設 `(&(objectClass=person)(uid=%s))`；AD 可設 `(&(objectClass=user)(!(objectClass=computer))(sAMAccountName=%s))`。 |
| `HUSKY_LDAP_USER_ID_ATTR` | 否 | 不可變使用者唯一識別屬性，預設 `entryUUID`（AD 設為 `objectGUID`，自動將 16-byte 二進位轉為標準 UUID 字串）。若屬性缺失則拒絕登入。 |
| `HUSKY_LDAP_DISPLAY_NAME_ATTR` | 否 | 顯示名稱屬性，預設 `displayName`（空值時退回 `cn`，再退回登入帳號）。 |
| `HUSKY_LDAP_EMAIL_ATTR` | 否 | Email 屬性，預設 `mail`。 |
| `HUSKY_LDAP_GROUP_ATTR` | 否 | 使用者條目上的群組屬性，預設 `memberOf`。 |
| `HUSKY_LDAP_GROUP_BASE_DN` | 否 | 當目錄不提供 `memberOf` 時的群組搜尋基底 DN。 |
| `HUSKY_LDAP_GROUP_FILTER` | 否 | 搭配 `GROUP_BASE_DN` 的群組查詢篩選器（如 `(&(objectClass=groupOfNames)(member=%s))`）。 |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` | 准入二選一 | 允許登入 Husky 的群組 DN（可逗號分隔多個，命中任一即放行；AD 支援巢狀群組規則選項）。 |
| `HUSKY_LDAP_ALLOW_ANY_USER` | 准入二選一 | 設為 `true` 表示允許所有通過 LDAP Bind 的帳號登入。與 `REQUIRED_GROUP_DN` 皆未設定時啟動失敗（fail-closed）。 |
| `HUSKY_LDAP_TIMEOUT` | 否 | LDAP 連線與查詢逾時，預設 `10s`。 |
| `HUSKY_SESSION_TTL` | 否 | 絕對工作階段效期，預設 `1h`，上限 `1h`。 |

## Go 共用介面

`internal/provider/session.go` 的 `provider.SessionStore` 由 `*store.Store` 實作，身份結構體由原 `OIDCIdentity` 更名為 `domain.ExternalIdentity`（保留 `Issuer`、`Subject`、`DisplayName`、`Email` 欄位）。

| 操作 | 契約 |
| --- | --- |
| `CreateSession(ctx, identity, lifetime)` | 接受經 LDAP 驗證的 `issuer`、`subject`、顯示名稱、Email 與效期。依 `(issuer, subject)` 原值綁定 `users`（首次登入建立 UUID，後續更新個人資料）並簽發新工作階段。停用回 `provider.ErrUserDisabled`。 |
| `LookupSession(ctx, token)` | 回傳個人資料、固定到期時間與 HMAC 衍生之 CSRF token。缺少、無效、過期、撤銷及停用均回 `provider.ErrInvalidSession`。 |
| `RevokeSession(ctx, token)` | 撤銷單一工作階段。 |
| `RevokeUserSessions(ctx, userID)` | 撤銷該使用者全部工作階段。 |
| `DisableUser(ctx, userID)` | 停用使用者並撤銷其工作階段。 |

## 授權與署名

有效工作階段的 `Session.Subject()` 回傳 `domain.Subject`。`ldap` 模式將登入主體交給全域管理政策，沿用 `Subject.ID`（`users.id` UUID）寫入操作者欄位與留言作者外鍵。停權帳號於 LDAP 層立即無法重新登入，既有工作階段於 `HUSKY_SESSION_TTL` 內自然到期，或由維運透過 `husky-session disable <user-uuid>` 立即撤銷。
