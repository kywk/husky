# FR8 工作區 GitLab 專案目錄驗收

比較基準為 `ebb2318`。HTTP 層定義 `WorkspaceProjectCatalog`，由 `cmd/api` 注入 GitLab adapter。Adapter 將專案識別碼和平台錯誤轉成 `provider` 契約型別。搜尋及選取沿用工作區授權、憑證解析與連線修訂檢查。建立看板時會向平台重新查核專案，寫入交易也會檢查連線修訂。

| 驗收 | 操作 | 預期 | 實際 |
| --- | --- | --- | --- |
| RR-08、AC-01 | 用 PostgreSQL 的獨立 schema，執行同一組 HTTP 搜尋、兩頁游標、空清單、選取及重複接入。GitLab adapter 接 GitLab HTTP fixture，替身實作目錄介面。 | 回應的 HTTP 狀態和 JSON 符合既有契約；成功選取後重複接入回 409。 | PASS，已納入 PostgreSQL 17 的 Go race 全套回歸。 |
| RR-08、AC-12 | 使用匿名、一般成員及開發管理員身分。GitLab 以 401、403、404、429、500 回應，再模擬專案移出群組及設定修訂更新。 | 授權及修訂失效的請求在呼叫目錄前被拒。移出範圍回 400，過期修訂回 `409 workspace_gitlab_changed`，看板清單仍為空。平台錯誤沿用原有繁中訊息及狀態。 | PASS，已納入 PostgreSQL 17 的 Go race 全套回歸。 |
| AC-01、AC-12 | 執行看板接入、工作區隔離、移卡及受限身分的查詢回歸。 | 保留憑證解析、建板與移卡。無權存取的 repo、組版、封存及摘要皆受資源授權保護。 | PASS，已納入 PostgreSQL 17 的 Go race 全套回歸。 |
| RR-08、AC-01、AC-12 | 用正式 GitLab adapter 對共用 QA 的 FR8 專屬群組搜尋、翻頁及選取，將搜尋結果中的一個專案移到另一個專屬群組，再更新工作區修訂。 | 取得兩頁搜尋結果。移出的專案與過期修訂都被拒，且未建立看板。另一個專案可用最新修訂接入一次。 | PASS（66.91 秒）。兩頁各一筆，匿名與一般成員分別回 401、403。移出的專案回 400，過期修訂回 409，看板清單仍為空。最新修訂接入回 201，重複接入回 409。 |

`internal/gitlab`、`internal/server` 的非 PostgreSQL 測試及 `cmd/api` 測試已通過。HTTP 契約案例見 [TestWorkspaceProjectCatalogContract](../../../internal/server/workspace_project_catalog_test.go)。

PM 初跑在 `POST /projects` 等待回應標頭時觸發 6 秒 client 逾時。重跑將 QA 佈建單次請求上限設為 45 秒，整案 context 設為 4 分鐘，移轉與輪詢合計最多 90 秒。實機案例使用 `husky-fr8-1796171201990859000` 及其 `-outside` 群組，測試專案 ID 為 4、5。 [初跑紀錄](/private/tmp/husky-fr9-live-catalog.log) · [實機重跑紀錄](/private/tmp/husky-fr8-live-catalog.6gQYap)

## GitLab TLS 驗收

| 驗收 | 操作與預期 | 實際 |
| --- | --- | --- |
| RR-08、AC-01、AC-12 | 兩個工作區使用同一台自簽 HTTPS GitLab。只有明確啟用的連線可讀取目錄、查核專案及接入看板。變更網址時預設驗證，原看板繼續使用原連線。 | PostgreSQL 與 HTTPS 替身驗收通過。取消原連線的勾選後，目錄及既有看板的 GitLab API 都恢復驗證。 |
| AC-01 | 以鍵盤勾選、儲存並重開表單。修改 GitLab 網址時應清除勾選。使用 Git HTTPS 讀取同一份自簽憑證服務的 ref，應依連線設定驗證。 | Playwright 表單案例與 Git HTTPS 測試均通過。 |

## 在共用 QA 重跑

待預設 QA 的 `qa.json` 可用後，在專案根目錄執行以下案例。測試以 `qa.json` 的佈建憑證建立兩個 `husky-fr8-*` 群組、兩個私有專案與獨立 PostgreSQL schema，並透過 Husky HTTP handler 驗證正式 GitLab adapter。測試要求 GitLab 每頁回傳一筆，以兩個專案確認真實的續頁游標。結束時回收 schema，保留 GitLab 群組和專案供查證。 [實機案例](../../../internal/server/workspace_project_catalog_gitlab_test.go) · [GitLab 專案移轉 API](https://docs.gitlab.com/api/projects/#transfer-a-project-to-a-new-namespace)

```sh
HUSKY_TEST_GITLAB_CATALOG_QA_STATE="$HOME/.local/state/husky/t11/qa" \
  go test -count=1 -v -timeout 5m ./internal/server -run '^TestWorkspaceProjectCatalogGitLabQA$'
```

將 `HUSKY_TEST_DATABASE_URL` 設為 QA PostgreSQL 的連線字串後，可重跑替身契約與授權回歸。

```sh
go test -count=1 -v ./internal/server ./internal/board \
  -run '^(TestWorkspaceProjectCatalogContract|TestWorkspaceGitLabDiscoveryAndBoardPostgres|TestFoundationPostgres|TestPostgresBoardMoves|TestPostgresBoardReadIsolation)$'
```
