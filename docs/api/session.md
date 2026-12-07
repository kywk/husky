# 具名工作階段 API

瀏覽器以 `GET /api/v1/session` 還原登入狀態。部署在 `/husky/` 時，瀏覽器使用 `/husky/api/v1/session`。

| HTTP | 回應 |
| --- | --- |
| 200 | [有效的工作階段](session.json)。`user.id` 是穩定的 Husky 使用者 ID，`user.displayName` 與選填的 `user.email` 是目前的個人資料。`expiresAt` 是絕對到期時間。 |
| 401 | `{"code":"unauthenticated"}`。適用於缺少有效 Cookie、工作階段過期或已撤銷，以及使用者已停用。 |
| 404 | `{"code":"oidc_not_enabled"}`。API 使用既有開發模式時回傳。 |
| 503 | `{"code":"authentication_unavailable"}`。工作階段查詢暫時無法完成。 |

回應使用 `Cache-Control: no-store`。登入回呼將工作階段 token 寫入符合部署路徑的 Secure、HttpOnly、SameSite=Lax Cookie。瀏覽器從 JSON 取得 `csrfToken`，發送寫入請求時使用 `X-CSRF-Token`。後端以當次查得的工作階段驗證此值。重新整理後可由工作階段 API 取回同一個值。

| 方法與 API 路徑 | 行為 |
| --- | --- |
| `GET /auth/login` | 導向已設定的身分服務。選填的 `returnTo` 可包含原頁的查詢字串與錨點，限部署路徑內的工作台頁面，長度至多 2048 位元組。 |
| `GET /auth/callback` | 驗證登入嘗試 cookie（加密驗章、10 分鐘到期）及 ID token。回呼後清除 cookie，授權碼單次使用由身分服務保證。成功後簽發 `__Secure-husky_session` Cookie，並以 303 導回原頁。 |
| `POST /auth/logout` | 驗證 Cookie 與 `X-CSRF-Token`，撤銷工作階段並清除 Cookie。若身分服務有登出端點，回 200 `{"redirectTo":"<end_session_endpoint URL>"}` 供瀏覽器導向，否則回 204。 |

在 `/husky/` 部署時，以上外部路徑皆以 `/husky` 開頭。具名模式拒絕人員 API 的 Bearer 請求。有效工作階段的寫入請求若缺少或帶有錯誤的 CSRF token，回 403 `{"code":"forbidden"}`。

## Go 共用介面

`internal/provider/session.go` 的 `provider.SessionStore` 由 `*store.Store` 實作。ID3 可使用 `internal/domain/session.go` 的 `domain.Session` 序列化 200 回應。

| 操作 | 契約 |
| --- | --- |
| `CreateSession(ctx, identity, lifetime)` | 接受經 OIDC 回呼驗證的 issuer、subject、顯示名稱、Email，以及部署政策允許的效期。依 issuer 與 subject 原值綁定使用者，並更新個人資料及簽發新工作階段。回傳 Cookie token 及 `domain.Session`。停用回 `provider.ErrUserDisabled`，缺少 issuer／subject 或效期短於一微秒回 `store.ErrInvalid`。 |
| `LookupSession(ctx, token)` | 回傳目前的個人資料及固定的到期時間與 CSRF 值。缺少 token、格式錯誤、查無、過期、撤銷及停用均回 `provider.ErrInvalidSession`。 |
| `RevokeSession(ctx, token)` | 撤銷單一工作階段。缺少 token、格式錯誤、查無及已撤銷均回傳成功。 |
| `RevokeUserSessions(ctx, userID)` | 撤銷該人目前的工作階段。仍啟用的使用者可重新登入。 |
| `DisableUser(ctx, userID)` | 停用使用者並撤銷其工作階段。完成後下一次驗證即拒絕，也拒絕該身分再登入。 |

依使用者撤銷或停用可重複執行。查無具名使用者時回 `store.ErrNotFound`。儲存操作會回傳資料庫錯誤。PostgreSQL 僅保存 Cookie token 的 SHA-256 摘要，並以簽發時的資料庫時間計算到期時間。

## 授權與署名

ID3 以有效工作階段的 `Session.Subject()` 回傳 `provider.Identity` 所需的 `domain.Subject`。OIDC 模式將登入主體交給全域管理政策，沿用 `Subject.ID` 寫入操作者欄位。

`NamedUserByID(ctx, userID)` 可查詢具名操作者的目前個人資料，包含已停用的使用者。查無個人資料時可直接顯示原署名。Migration 0017 新增使用者、身分綁定與工作階段資料表，保留既有的文字操作者 ID 與封存署名。
