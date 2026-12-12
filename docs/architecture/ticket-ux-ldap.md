# 工單增強、介面精進與企業 LDAP 架構

本文件定義 TW 期（[產品規格](../requirements/spec.md#工單增強介面精進與企業-ldap-規格) `TW-AC01`～`TW-AC14`）的系統架構、資料流與狀態轉移。API 請求格式、設定鍵與 migration 佔號見[契約文件](../api/ticket-ux-ldap.md)與[工作階段契約](../api/session.md)。

## 1. 系統元件與企業 LDAP 認證邊界

移除 OIDC 身分仲介層後，瀏覽器直接向 Go API 提交企業帳號密碼，由 Go API 透過強制加密通道（LDAPS 或 StartTLS）對接企業 LDAP／AD 目錄，並維持既有 PostgreSQL 工作階段與 CSRF 防護機制。

```mermaid
flowchart LR
    UI["React 工作台"] -->|"POST /auth/login (HTTPS + Origin)"| Auth["Go API · LDAP 認證與限流"]
    UI -->|"帶 Cookie + X-CSRF-Token"| API["Go API · 看板／工單／治理"]
    Auth -->|"1. 服務帳號 Bind 與目錄查詢 (LDAPS/StartTLS)"| LDAP["企業 LDAP / Active Directory"]
    Auth -->|"2. 使用者 DN Bind 驗密"| LDAP
    Auth -->|"3. 綁定穩定 ID 與簽發工作階段"| DB[("PostgreSQL")]
    API -->|"讀寫主單中繼資料／留言／稽核／退版"| DB
    DB -->|"工作佇列與快照"| Worker["Go Worker"]
    Worker -->|"分支巡檢與部署核對"| LAB["自架 GitLab / Runner"]
```

### 認證與識別邊界設計
- **穩定使用者識別**：沿用 `user_identities(issuer, subject, user_id)` 資料表，不更動既有 `users.id` UUID 與外鍵關聯。
  - `issuer`：明確設定的目錄識別碼（`HUSKY_LDAP_ISSUER`，預設為正規化的 `ldaps://host:port/<baseDN>`），避免目錄主機更換導致身分分裂。
  - `subject`：不可變目錄唯一識別碼（Active Directory 為二進位 `objectGUID` 格式化成標準 UUID 字串；OpenLDAP／389ds／FreeIPA 為 `entryUUID`），不使用會因改名或調動部門而變動的 DN／`uid`／Email。
- **Fail-closed 准入與傳輸安全**：
  - 僅接受 `ldaps://` 或啟用 `StartTLS` 的 `ldap://`（TLS 1.2+），支援自訂企業 CA（`HUSKY_LDAP_CA_FILE`）。
  - 啟動時必須配置至少一項准入限制（如 `HUSKY_LDAP_REQUIRED_GROUP_DN`）或顯式宣告 `HUSKY_LDAP_ALLOW_ANY_USER=true`。
  - 登入端點實作 IP＋帳號雙維度限流、空密碼拒絕、`ldap.EscapeFilter` 跳脫、固定錯誤碼（防帳號列舉）與 `Origin` 比對。

## 2. 企業 LDAP 登入與工作階段時序

```mermaid
sequenceDiagram
    participant B as 瀏覽器 SPA
    participant A as Go API (BrowserAuth)
    participant L as 企業 LDAP / AD
    participant D as PostgreSQL

    B->>A: GET /api/v1/session
    A-->>B: 401 unauthenticated (呈現帳密表單)
    B->>A: POST /auth/login (JSON username/password + Origin)
    A->>A: 檢查 Origin、限流、非空與 Filter 跳脫
    A->>L: 連線 (LDAPS / StartTLS) 並以服務帳號 Bind
    A->>L: Search 使用者 DN、穩定 ID、displayName、mail、memberOf
    alt 查無或超過一筆
        A-->>B: 401 invalid_credentials
    else 唯一定位使用者 DN
        A->>L: 以使用者 DN + 密碼執行 Bind
        alt 密碼錯誤或帳號停用
            A-->>B: 401 invalid_credentials
        else 密碼正確
            A->>A: 檢查群組准入規則 (必要時查群組條目)
            alt 未獲准使用 Husky
                A-->>B: 403 forbidden
            else 通過准入
                A->>D: CreateSession (綁定 issuer+subject，寫入 SHA-256 token 摘要)
                A-->>B: 200 Session JSON + Set-Cookie (__Secure-husky_session)
            end
        end
    end
```

登出時由前端帶 `X-CSRF-Token` 呼叫 `POST /auth/logout`，後端撤銷資料庫工作階段、清除 Cookie 並固定回傳 `204 No Content`。停權帳號在 LDAP 層立即無法建立新工作階段；既有工作階段最長於 `HUSKY_SESSION_TTL`（上限 1 小時）內失效，亦可透過 `husky-session disable` 或 `revoke` 立即中止。

## 3. 工單中繼資料、單號重算與孤兒卡生命週期

```mermaid
flowchart TD
    Push["GitLab Push Webhook / 巡檢"] --> Sync["分支同步 (gitlab_sync)"]
    Sync -->|"符合 ticket_branch_pattern"| Card["服務卡片 (cards · repo + branch)"]
    Card -->|"擷取 ticket_key"| Key["主單號 (如 COM-248)"]

    WS["工作區設定 · 外部連結範本"] --> Link["展開外部連結 URL"]
    Meta["工作區主單中繼資料 (workspace_ticket_metadata · 標題/備註)"] --> Read["統一讀取投影"]
    Key --> Read
    Link --> Read
    Read --> Views["首頁總覽 / 跨服務進度 / 看板卡片 / 卡片詳情 / 發版相關服務提示"]

    Rule["修改 ticket_key_pattern"] --> Recalc["回溯重算既有活動卡片"]
    Recalc -->|"更新 cards.ticket_key + 寫入稽核"| Card

    Del["遠端分支刪除並經核對 (branch_present = false)"] --> Orphan["孤兒卡狀態"]
    Orphan -->|"使用者點擊手動封存並填原因"| Archive["標記 archived_at + archived_reason + 稽核"]
    Archive -->|"清除列表待辦，移出活動看板"| Done["歷史可查，不再阻擋組版"]
```

### 資料模型設計原則
- **主單中繼資料歸屬工作區**：同一主單號跨多個服務看板時，於 `workspace_ticket_metadata(workspace_id, ticket_key)` 保存單一份標題與備註，並留空外部來源欄位（`external_source`、`external_synced_at`）供日後唯讀同步 Jira／GitLab Issues 擴充。
- **外部連結範本**：存於 `workspaces.ticket_url_template`，只允許 `http://` 或 `https://` 開頭且含 `{ticketKey}` 佔位符，前端與後端均套用 URL encode 防 XSS／注入。
- **孤兒卡手動封存**：僅允許 `branch_present = false` 且尚未封存的卡片執行；同一交易內移除部署線活動指派、遞增看板修訂版、清理空待辦並記錄操作紀錄。
- **單號回溯重算**：僅重算該看板「未封存」活動卡片的 `ticket_key`，不更動歷史 `release_archives` 快照，確保已發版稽核不可變；提供預覽模式（dry-run）與執行模式，並刷新工作區控制中心快照。

## 4. 未知狀態退版手動放棄（Rollback Abandon）

比照正式發版 `abandon`（HD13），為退版補齊 `unknown` 狀態的脫困轉移，防止外部部署證據永遠無法確認時鎖死看板：

```mermaid
stateDiagram-v2
    [*] --> queued: 建立退版 (填寫原因與相容性確認)
    queued --> dispatching: Worker 領取並派送舊產物
    dispatching --> succeeded: CI 回報與產物核對成功 (建立退版保留)
    dispatching --> failed: 外部明確失敗
    dispatching --> unknown: 派送後回應遺失或證據不明
    unknown --> succeeded: 核對找回成功證據 (建立退版保留)
    unknown --> failed: 核對確認未變更正式環境
    unknown --> abandoned: 管理員手動放棄 (須填原因＋寫入稽核)
    abandoned --> [*]: 解除看板退版鎖定，不改動 main
```

- **狀態守衛**：僅 `unknown` 狀態允許放棄（`queued`、`dispatching`、`succeeded`、`failed` 回 `409 Conflict`）。
- **不改動 `main` 與現行版本證據**：放棄僅解除看板的「進行中退版鎖定」，讓團隊在人工確認外部環境後可重新核准並發版。

## 5. 前端統一主題與部署目標對話框收斂

```mermaid
flowchart TD
    Root["styles.css :root (單一 A 方案深藍變數來源)"] --> Shell["WorkspaceShell / 側欄 / 頂列"]
    Root --> Outside["殼層外元件 (CreateWorkspaceDialog / 404 / 遮罩)"]
    Root --> Pages["首頁 / 跨服務頁 / 看板 / 設定頁"]

    E1["看板欄位設定鈕"] --> Unified["單一部署目標對話框 (TargetDialog)"]
    E2["環境部署頁目標設定"] --> Unified
    E3["發佈線設定 · 實體目標"] --> Unified
    Unified --> Tab1["分頁 1：環境與 CI/CD"]
    Unified --> Tab2["分頁 2：產物下載"]
    Unified --> Tab3["分頁 3：外部 Webhook"]
```

- 移除 `shell.css`、`service-navigation.css`、`card-detail.css`、`target-settings.css`、`login.css` 中重複且漂移的顏色變數覆寫，全部收斂至 [styles.css](file:///Users/kywk/kywk/project/husky/web/src/styles.css) `:root`，並加入 `@media (prefers-reduced-motion: reduce)` 全域規則。
- 刪除未使用的 [WorkspaceHomePage.tsx](file:///Users/kywk/kywk/project/husky/web/src/WorkspaceHomePage.tsx) 與重複路由輔助函式，並讓 [Dialog](file:///Users/kywk/kywk/project/husky/web/src/ui.tsx) 原生支援點擊 `::backdrop` 關閉。
