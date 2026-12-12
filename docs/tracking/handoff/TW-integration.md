# TW 整合驗收交接（TW01～TW10）

日期：2026-12-12

## 交付總覽

TW 期全部任務（`TW01`～`TW10`）已分兩波平行實作並合併完成，涵蓋 `TW-AC01`～`TW-AC14`：

- **企業 LDAP 認證（TW01～TW03）**：移除 OIDC 模組、`go-oidc` 與 `oauth2` 依賴，改以 `go-ldap/ldap/v3` 實作強制 LDAPS／StartTLS 雙階段驗證、AD `objectGUID`／OpenLDAP `entryUUID`、fail-closed 群組准入、登入限流、`husky-config check` 檢查及前端帳密登入表單。
- **工單功能增強（TW04、TW05、TW07）**：新增 migrations `0034`～`0036`，提供工作區外部議題連結範本、主單標題／備註與跨頁投影、缺失分支孤兒卡手動封存、單號規則回溯重算（含預覽）與卡片留言作者編刪。
- **UI/UX 設計對齊與細節打磨（TW06、TW07、TW09）**：統一 A 方案深藍 `:root` 主題變數與減少動態偏好、整合單一部署目標三分頁對話框、清除死碼、補齊全域工單搜尋、看板文字與異常篩選、卡片詳情直連移卡／封存、首頁防閃爍重載、凍結期時區標示、Webhook 一鍵複製與游標分頁上一頁。
- **事故脫困（TW08）**：新增 migration `0037`，提供 `unknown` 狀態退版的手動放棄（abandon）與稽核，並於整合階段修復 `internal/governance/rollback.go` 欄位更名（`r.phase`）與 `TestPostgresCardLifecycle` 測試角色設定。

## 整合驗證紀錄

| 項目 | 命令 | 結果 |
| --- | --- | --- |
| Go 全套件（含 `-race`） | `go test -race ./cmd/... ./internal/server/... ./internal/board/... ./internal/release/... ./internal/controlcenter/...` | 全部通過 |
| PostgreSQL 17 整合測試（migrations `0001`～`0037`） | `HUSKY_TEST_DATABASE_URL=... go test ./internal/store/... ./internal/board/... ./internal/controlcenter/... ./internal/release/... ./internal/server/... ./cmd/... -count=1` | 全部通過 |
| 前端型別與建置 | `cd web && npm run build`（`tsc --noEmit && vite build`） | 通過（0 錯誤） |
| 前端 Playwright 全套（Chrome） | `cd web && PLAYWRIGHT_CHROMIUM_CHANNEL=chrome npm test -- --workers=4 --reporter=dot` | 94/94 通過（模擬 API） |

## 待實機環境補驗項目

- 連線真實企業 Active Directory／OpenLDAP 伺服器驗證 StartTLS、巢狀群組與停權時效。
- 下一階段架構簡化任務 `TW11`（移除後端 `board_lists` 舊版雙軌查詢與觸發器、收斂為部署線單一模型）維持獨立排程。
