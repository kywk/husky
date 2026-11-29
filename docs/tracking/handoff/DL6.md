# DL6 Workspace 部署樣板

## Wave 2 整合約定

- DL6 使用 `internal/templates`、`web/src/DeploymentTemplatesPage.tsx` 與 migration `0011_workspace_deployment_templates.sql`。路由掛載於 `internal/application/application.go`，服務接入仍走現有 workspace boards API。
- 樣板每個 workspace 可有多個，第一份成為接入預設。預設指向樣板的最新版，可在工作區另外選擇。每次建立新版本只新增不可變快照，既有看板要明確選版本套用。接入可選擇改用內建設定。
- 樣板版本包含 DL1 的 `lines`、`targets`、DL7 的 `targets[].successBranch`，以及 `baseBranch`、`ticketBranchPattern`。套用既有看板須在同一交易鎖定 DL1 `lines_revision`、套用分支設定、驗證拓撲並保存版本來源。已套用的看板與樣板後續版本各自保存。
- DL1 整合需要 `lines.UpdateConfigTx(ctx, tx, board, expectedRevision, topology)` 重用既有 `PUT /boards/{id}/lines` 的活動指派、歷史目標與佇列驗證，以及共用拓撲驗證。新看板可在建立交易內使用樣板取代尚未提交的預設拓撲，避免初始內建目標占用歷史 ID。DL6 會視 DL1 合入後的介面補齊交易入口。
- DL7 請共用 `lines.Target.SuccessBranch` 與接受有效 `baseBranch`、`ticketBranchPattern` 的目標分支驗證。樣板驗證須可在無看板時呼叫。DL6 只把分支選項寫入設定，執行快照與 Git 寫入由 DL7 負責。
- 工作區管理權以 membership 的 `role = 'admin'` 判定，既有 membership 預設為 `member`。明確套用還需該看板的 repo 可見權。現有開發管理員模式沿用。

## 狀態

實作中。DL-09 在單元、PostgreSQL 與瀏覽器通過後會補上結果。實際 Git ref 由 DL5 在整合版本驗證。
