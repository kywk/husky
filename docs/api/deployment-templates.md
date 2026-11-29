# Workspace 部署樣板與 repo 分支

DL6 負責 workspace 樣板的完整讀寫、歷史版本與 repo 套用，含管理介面。DL7 負責目標設定中的選填 `successBranch` 短分支名，例如 `deploy/staging`，以及既有和新式執行路徑的快照、Git 寫入與重試。省略時沿用原固定分支規則。實體目標名稱使用 `environment`，顯示名稱使用 `name`。組版仍由 repo 的 `baseBranch` 起步，`ticketBranchPattern` 決定追蹤哪類工單。正式發布的基底受核准保護。
