# ID6 企業 LDAP／SSO 驗收

企業 LDAP／AD、OIDC 和 SAML 均待實測。以 ID5 已驗收的具名登入部署為基線，對每個要啟用的企業來源各跑一輪。[產品規格](../../requirements/spec.md) · [分工計畫](../tasks.md)

## 開測條件

- PM 確認 ID5 部署版本、入口及隔離看板、UAT 候選與發版目標。下文 `BASE` 為部署網址含子路徑，例如 `https://<驗收主機>/husky`。在原瀏覽器設定檔開啟 `<BASE>/api/v1/workspaces` 並查看 HTTP 狀態，先確認已登入為 200、未登入為 401，後續沿用此請求。
- 平台提供核准的測試端點與信任資料。LDAP／AD 需唯讀 federation、查詢範圍、bind 參照及 LDAPS／StartTLS 的 CA 與主機名稱。SSO 需測試應用、已註冊的回呼、HTTPS 信任 CA，以及 OIDC issuer／簽章信任或 SAML Entity ID／簽章憑證。記錄來源別名、實際准入規則及上游驗證事件的查閱方式。
- 準備獲准的企業測試身分 A、B，有效但未獲准的 N，以及與 A 同顯示名或同 Email 的對照身分 L，優先使用 Keycloak 本機測試帳號。SSO broker 另備未連結的有效身分。指定上游停權、Husky 撤銷、稽核查閱及隔離來源中斷與復原的操作人員和窗口。
- 依 ID2 的 broker 契約，realm `husky` 的 client `husky` 以角色 `login` 控制准入，ID token 的 `husky_roles` 包含 `login`。SSO 身分須先依上游不可變 ID 核實並連結，在 Post Broker Flow 檢查准入。直連企業 OIDC 時由企業測試應用執行准入並提供同一 token claim。設定欄位、來源啟停及中斷操作見 ID2（`0549585`）的 [來源範本](../../history/oidc-keycloak/sources.md)。[實作計畫](../implementation-plan.md)

## 驗收步驟

1. **證明來源（AUTH-01、AUTH-02）**　A 用乾淨的瀏覽器設定檔開啟 `<BASE>/`。LDAP／AD 從 Keycloak 帳密表單登入，SSO 走指定上游入口。另從測試看板深層連結登入，應返回原頁、可重新整理，且 `GET <BASE>/api/v1/session` 的 `user.id` 相同。登出後受保護 API 回 401。
   - LDAP／AD 核對目錄的使用者成功驗證事件、不可變使用者 ID 和 Keycloak federation 連結。SSO 核對上游成功驗證事件、應用、OIDC `issuer/sub` 或 SAML Entity ID 與不可變使用者 ID，以及 Keycloak broker 連結（若有）。以時間、事件 ID 和來源身分對到 Husky 的 `(issuer, sub)` 與 `user.id`。在 broker 模式，Husky issuer 證明的是 Keycloak，企業來源由上游事件與連結證明。
   - 用分開的設定檔走 L 所屬的入口。兩者若均可登入，Husky 使用者 ID 必須不同。若來源拒絕 UPN／帳號碰撞，留下拒絕事件，確認未連結到 A 或接手 A 的既有身分。
2. **准入與來源啟停（AUTH-01）**　N 從相同入口登入，核對企業身分有效及對 Husky 的拒絕理由，例如未指派應用或缺少准入角色。SSO broker 另確認未連結身分無法自動綁定。拒絕時受保護 API 為 401。在隔離環境停用目標來源後用獲准的 A 重試，應拒絕新登入。恢復來源後用 A 重測成功。
3. **稽核（AUTH-04）**　對 B 同樣核對來源及 ID。用 A、B 分開操作測試卡及候選，在隔離目標完成移卡、UAT 核准及發版。核對移卡 `actor_id`、核准 `actorId`、發版 `requestedBy`／封存 `publishedBy` 分別為實際操作者的 Husky 使用者 ID。測試身分改顯示名稱後重登，確認舊紀錄仍指向同一 ID。L 若可登入，做一筆移卡並核對使用自己的 ID。[發版 API](../../api/releases.md)
4. **停權與撤銷（AUTH-05）**　依下節計時，分別驗證上游停權與主動撤銷。
5. **來源中斷（AUTH-01、AUTH-05）**　在核准窗口只切斷該測試來源的連線，記錄起訖、錯誤與登入事件。用下節的 Cookie 分組從指定來源重試。各組均不得建立新 session，受保護 API 為 401，且未轉用同名本機帳號或開發管理員。若本機入口同時啟用，從該入口用 L 登入作對照。另記錄既有 Husky session 的狀態，到期或撤銷後須為 401。恢復連線，用 A 確認原來源可登入且 `user.id` 相同。

## 停權計時

1. 開測前填入部署核定上限 `W`，核對 `D + C + T ≤ W`。`D` 是上游停權到准入停止的最長時間，涵蓋目錄同步、Keycloak 去角色或停用，以及既有 SSO session 撤銷或重新驗證。`C` 是已通過認證的在途回呼在此後仍可建立 session 的最長時間。`T` 填 Husky 的絕對 session 效期 `HUSKY_SESSION_TTL` 實值，ID2 範例為 `15m`。任一時間無法界定時，停權上限待驗。
2. 先讓 A 在兩個設定檔建立 Husky session 並確認 API 為 200。另備獨立設定檔測新登入，各組都從沒有 Husky Cookie 開始。一組全新。經 Keycloak 時另測一組保留 Keycloak Cookie 的設定檔。企業 SSO 另測一組只保留上游 Cookie，確認回到企業 IdP 時的狀態。由平台停權 A，記上游操作完成時間 `t0`（UTC）。立即確認乾淨登入遭拒，重試各 Cookie 組並記錄任何新 session 的核發時間。`t0 + D` 起各組新登入都須遭拒。若可控制回呼時點，在停權前完成上游驗證、停權後繼續回呼，核對 `C` 及最後的失效時間。
3. 用 A 的兩份原 session 定時呼叫受保護 API，保持原設定檔且避免重新登入。逐一記下最後一次 200 與第一次 401，最遲於 `t0 + W` 均須為 401。重試或在途回呼若曾建立 session，也追蹤至同一截止時間。
4. 恢復 A 後新建兩份 A session 和一份 B session。由 Husky 維運使用部署提供的撤銷程序，依 `user.id` 撤銷 A 的全部 session（ID1 `RevokeUserSessions` 契約）。記下執行時間。A 兩份的下一次受保護請求皆為 401，B 仍為 200。

## 證據與目前結果

每個來源記錄部署版本、來源別名、准入與信任設定摘要，以及各步的 UTC 時間、測試身分代號、相對 URL／狀態、上游與 Husky 紀錄 ID、預期及實際結果與判定。停權附 `t0`、`D/C/T/W` 及各次 200／401 時間。交接只留去識別證據及機密參照。

| 來源或證據 | 目前結果 |
| --- | --- |
| 企業 LDAP／AD | 待平台提供連線、信任、准入、測試身分與操作窗口。 |
| 企業 OIDC、SAML | 兩種協定均待平台提供端點、簽章信任、應用指派、測試身分與操作窗口。上游既有 SSO Cookie 的停權傳播與 Husky session 失效時限待實測。 |
| 隔離 PostgreSQL | ID1 整合紀錄（`234e07c`）的 `TestPostgresNamedIdentityBinding`、`TestPostgresSessionLifecycle` 通過，涵蓋同名身分隔離、session 效期與撤銷。 |
| 隔離 Keycloak | ID2 整合紀錄（`0549585`）通過兩位本機帳號的 OIDC 授權碼交換、未准入拒絕、撤角色後既有 Keycloak Cookie 無法取得新授權碼、停權及 TLS 信任驗證。證據在 `docs/tracking/handoff/ID2.md`，重跑 `bash lab/keycloak/verify-local.sh`。 |
