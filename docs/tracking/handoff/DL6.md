# DL6 Workspace 部署樣板

## Wave 2 整合約定

- DL6 使用 `internal/templates`、`web/src/DeploymentTemplatesPage.tsx` 與 migration `0011_workspace_deployment_templates.sql`。路由掛載於 `internal/application/application.go`，服務接入仍走現有 workspace boards API。
- 樣板每個 workspace 可有多個，第一份成為接入預設。預設指向樣板的最新版，可在工作區另外選擇。每次建立新版本只新增不可變快照，既有看板要明確選版本套用。接入可選擇改用內建設定。
- 樣板版本包含 DL1 的 `lines`、`targets`、DL7 的 `targets[].successBranch`，以及 `baseBranch`、`ticketBranchPattern`。套用既有看板須在同一交易鎖定 DL1 `lines_revision`、套用分支設定、驗證拓撲並保存版本來源。已套用的看板與樣板後續版本各自保存。
- DL6 提供 `lines.UpdateConfigTx(ctx, tx, board, expectedRevision, topology)`，重用既有 `PUT /boards/{id}/lines` 的活動指派、批次與佇列驗證。新看板在接入交易內從 DL1 初始修訂 `1` 呼叫同一入口。自訂拓撲以新設定版保存，讓 DL3 依設定選擇適當的執行路徑。
- DL6 依 DL7 契約於樣板存檔呼叫 `lines.ValidateSuccessBranches(topology, baseBranch, ticketBranchPattern)`。套用時先鎖定 DL1 修訂，再由 `store.UpdateBoardSettingsTx` 寫入新分支規則，最後由 `lines.UpdateConfigTx` 驗證完整的新拓撲及 repo 設定。DL7 在 `UpdateConfigTx` 內加入 repo 分支檢查，單獨的 repo 設定 PATCH 仍檢查目前拓撲。若同時變更分支與拓撲，暫存的舊拓撲須留到最後一起驗證，避免拒絕可原子套用的新組合。
- 工作區管理權以 membership 的 `role = 'admin'` 判定，既有 membership 預設為 `member`。明確套用還需該看板的 repo 可見權。現有開發管理員模式沿用。

## 狀態

實作中。DL-09 在單元、PostgreSQL 與瀏覽器通過後會補上結果。實際 Git ref 由 DL5 在整合版本驗證。
