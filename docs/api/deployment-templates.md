# Workspace 部署樣板與 repo 分支

DL6 負責 workspace 樣板的完整讀寫、歷史版本與 repo 套用，含管理介面。DL7 負責目標設定中的選填 `successBranch` 短分支名，例如 `deploy/staging`，以及既有和新式執行路徑的快照、Git 寫入與重試。省略時沿用原固定分支規則。實體目標名稱使用 `environment`，顯示名稱使用 `name`。組版仍由 repo 的 `baseBranch` 起步，`ticketBranchPattern` 決定追蹤哪類工單。正式發布的基底受核准保護。

## 成功部署分支

工作區樣板與 repo 的 `targets` 均可使用下列欄位。repo 的 `PUT /api/v1/boards/{boardID}/lines` 隨完整拓撲儲存，清空或省略 `successBranch` 即使用預設值。

```json
{"id":"staging","name":"Staging","environment":"staging/internal","successBranch":"deploy/staging"}
```

分支須為 Git 短分支名，避開 `main`、repo 基底、工單規則與已追蹤工單，以及 `preview`、`husky`、`refs` 命名空間。不同目標須使用互不重疊的路徑，例如 `deploy` 與 `deploy/staging` 會相撞。與執行中快照衝突的設定以及正式發版目標自訂分支會回 `400 invalid_request`。

run 的 `successRef` 為建立當時固定的完整 ref。預設 DEV、SIT 與 UAT 批次沿用 `husky/dev`、`husky/sit` 與 `husky/release/<批次>`，其餘新式目標的預設是 `husky/targets/<targetId>`。核對部署成功後，worker 用 Git CAS 寫入原部署 SHA。`ref_sync_pending` 可依 run ID 重試，既有部署紀錄及其 ref 會保留。當前自訂分支與曾固定到 run 的自訂分支均排除於工單 webhook 和巡檢。
