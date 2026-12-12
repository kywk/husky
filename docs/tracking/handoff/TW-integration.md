# TW 期整合驗收與交接總覽（TW01～TW11）

- **日期**：2026-12-12
- **分支**：`develop`（TW01～TW10 合併於 `1ac45cf`，TW11 與 OpenLDAP 冒煙合併於 `20d8935`）
- **對應規格**：[產品規格](../../requirements/spec.md#工單增強介面精進與企業-ldap-規格)（`TW-AC01`～`TW-AC14`）、[架構與流程圖](../../architecture/ticket-ux-ldap.md)、[API 契約](../../api/ticket-ux-ldap.md)、[工作階段契約](../../api/session.md)

## 1. 任務交接索引

| 任務 | 範圍摘要 | 對應驗收 | 狀態 | 細部交接 |
| --- | --- | --- | --- | --- |
| TW01 | 企業 LDAP 雙階段認證核心（`go-ldap/ldap/v3`）、限流、移除 OIDC 與 `go-oidc`/`oauth2` | TW-AC09～12 | 已合併驗證 | [TW01.md](TW01.md) |
| TW02 | `husky-config check` 擴充 LDAP 設定／密碼檔權限／Bind 檢查、`deploy/README.md` 與 `compose.ldap.example.yaml` | TW-AC09 | 已合併驗證 | [TW02.md](TW02.md) |
| TW03 | 前端企業 LDAP 帳密登入表單（`POST /auth/login`、`204` 登出、`auth_not_enabled`）、Vite `/auth` proxy、`session.spec.ts` | TW-AC10～12 | 已合併驗證 | [TW03.md](TW03.md) |
| TW04 | 工作區外部議題連結範本、主單標題／備註 API 與跨頁投影（migration `0034`） | TW-AC01 | 已合併驗證 | [TW04.md](TW04.md) |
| TW05 | 缺失分支孤兒卡手動封存、單號規則回溯重算（含 `dryRun`）、留言作者編輯／軟刪除（migrations `0035`、`0036`） | TW-AC02～04 | 已合併驗證 | [TW05.md](TW05.md) |
| TW06 | 統一深藍 `:root` 主題變數、整合單一部署目標三分頁對話框、點遮罩關閉、減少動態偏好與死碼清理 | TW-AC05、08 | 已合併驗證 | [TW06.md](TW06.md) |
| TW07 | 全域工單搜尋、看板篩選、卡片詳情直連移卡／編輯主單／封存／留言編刪、範本與單號重算 UI、Webhook 一鍵複製 | TW-AC01～04、06、07 | 已合併驗證 | [TW07.md](TW07.md) |
| TW08 | 未知狀態退版手動放棄前後端與稽核（migration `0037`） | TW-AC13 | 已合併驗證 | [TW08.md](TW08.md) |
| TW09 | 首頁重載防閃爍、凍結期時區標示、`CursorPagination` 上一頁導覽 | TW-AC08 | 已合併驗證 | [TW09.md](TW09.md) |
| TW10 | 整合回歸修復（`governance/rollback.go` `r.phase` 與測試角色）、同步 [HD00.md](HD00.md)、[user-guide.md](../../guides/user-guide.md) 與 [tasks.md](../tasks.md) | TW-AC01～14 | 已合併驗證 | 本文件 |
| TW11 | 收斂組版、發版、衝突警示與工單摘要至部署線單一來源（`deployment_line_assignments`） | AC／DL／CC／HD／TW 回歸 | 已合併驗證 | [TW11.md](TW11.md) |

## 2. 資料庫 Migration 與部署切換注意

| 編號 | 檔案 | 重點與部署注意事項 |
| --- | --- | --- |
| `0034` | `0034_workspace_tickets.sql` | `workspaces.ticket_url_template` 與 `workspace_ticket_metadata` 表。 |
| `0035` | `0035_card_orphan_archive.sql` | `cards.archived_reason`、`archived_by` 欄位。 |
| `0036` | `0036_card_comment_edits.sql` | `card_comments.updated_at`、`deleted_at`、`deleted_by` 欄位。 |
| `0037` | `0037_rollback_abandon.sql` | `release_rollbacks.status` 更名為 `phase`，新增 `unknown`／`abandoned` 與放棄欄位；**API 與 worker 須同步升級**。 |

- **認證模式切換（Breaking Change）**：已完全移除 OIDC（`/auth/callback`、`HUSKY_OIDC_*`、`go-oidc`、`oauth2`）。正式部署改設 `HUSKY_AUTH_MODE=ldap` 與 `HUSKY_LDAP_*`（詳見 [session.md](../../api/session.md) 與 [deploy/README.md](../../../deploy/README.md)），上線前先執行 `husky-config check`。

## 3. 整合驗證紀錄

| 項目 | 命令／環境 | 結果 |
| --- | --- | --- |
| Go 核心套件（`-race`） | `go test -race ./cmd/... ./internal/server/... ./internal/board/... ./internal/release/... ./internal/controlcenter/...` | 全部通過 |
| PostgreSQL 17 整合測試（`0001`～`0037`） | `HUSKY_TEST_DATABASE_URL=... go test ./internal/store/... ./internal/board/... ./internal/controlcenter/... ./internal/release/... ./internal/server/... ./cmd/... -count=1` | 全部通過 |
| TW11 部署線收斂（PostgreSQL 17） | `HUSKY_TEST_DATABASE_URL=... go test ./internal/board/... ./internal/controlcenter/... ./internal/orchestration/... ./internal/release/... ./internal/lines/... -count=1` | 五套件全數通過 |
| 前端型別與建置 | `cd web && npm run build`（`tsc --noEmit && vite build`） | 通過（0 錯誤） |
| 前端 Playwright 全套（Chrome） | `cd web && PLAYWRIGHT_CHROMIUM_CHANNEL=chrome npm test -- --workers=4 --reporter=dot` | 94/94 通過（模擬 API） |
| 本機 OpenLDAP（LDAPS）實機冒煙 | `osixia/openldap:1.5.0`（TLS 強制）＋ PostgreSQL 17 ＋ `husky-config check` ＋ `husky-api` | 8/8 通過：`husky-config check` 通過、匿名 401、錯密 401、非授權群組 403、授權群組登入 200（`entryUUID`）、CSRF 建立工作區與寫入 `ticketUrlTemplate` 200、登出 204 與後續 401 |

## 4. 接續事項與待實機補驗清單

1. **真實企業目錄驗證**：連線企業 Active Directory（`objectGUID`、巢狀群組）與 OpenLDAP（StartTLS），驗證停權後新登入立即被拒與既有工作階段到期／`husky-session disable` 撤銷時效。
2. **上線前環境盤點（[HD00.md](HD00.md)）**：補齊 `HUSKY_ALLOWED_SECRET_REFS`、`HUSKY_GITLAB_ALLOWED_HOSTS`、`main` 分支保護規則與退版產物保留政策，並安排真實 GitLab／Runner 端到端演練。
3. **部署線寫入端後續簡化**：`TW11` 已完成讀取、組版與發版收斂；剩餘寫入端（`cards.list_id`、`board_lists` 批次與 `0007` 觸發器）之保留邊界記錄於 [TW11.md](TW11.md)，可視需要於後續版本進一步移除。
