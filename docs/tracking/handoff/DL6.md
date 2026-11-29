# DL6 Workspace 部署樣板

## Wave 2 整合約定

- DL6 使用 `internal/templates`、`web/src/DeploymentTemplatesPage.tsx` 與 migration `0011_workspace_deployment_templates.sql`。路由掛載於 `internal/application/application.go`，服務接入仍走現有 workspace boards API。
- 樣板每個 workspace 可有多個，第一份成為接入預設。預設指向樣板的最新版，可在工作區另外選擇。每次建立新版本只新增不可變快照，既有看板要明確選版本套用。接入可選擇改用內建設定。
- 樣板版本包含 DL1 的 `lines`、`targets`、DL7 的 `targets[].successBranch`，以及 `baseBranch`、`ticketBranchPattern`。套用既有看板須在同一交易鎖定 DL1 `lines_revision`、套用分支設定、驗證拓撲並保存版本來源。已套用的看板與樣板後續版本各自保存。
- DL6 提供 `lines.UpdateConfigTx(ctx, tx, board, expectedRevision, topology)`，重用既有 `PUT /boards/{id}/lines` 的活動指派、批次與佇列驗證。新看板在接入交易內從 DL1 初始修訂 `1` 呼叫同一入口。自訂拓撲以新設定版保存，讓 DL3 依設定選擇適當的執行路徑。
- DL6 依 DL7 契約於樣板存檔呼叫 `lines.ValidateSuccessBranches(topology, baseBranch, ticketBranchPattern)`。套用時先鎖定 DL1 修訂，再由 `store.UpdateBoardSettingsTx` 寫入新分支規則，最後由 `lines.UpdateConfigTx` 驗證完整的新拓撲及 repo 設定。DL7 在 `UpdateConfigTx` 內加入 repo 分支檢查，單獨的 repo 設定 PATCH 仍檢查目前拓撲。若同時變更分支與拓撲，暫存的舊拓撲須留到最後一起驗證，避免拒絕可原子套用的新組合。
- 工作區管理權以 membership 的 `role = 'admin'` 判定，既有 membership 預設為 `member`。明確套用還需該看板的 repo 可見權。現有開發管理員模式沿用。

## 驗證與整合狀態

- DL-09 的設定驗證已串接 DL7。現有看板套用與逐 repo 覆寫皆要求工作區管理權和 repo 可見權。接入新服務沿用現有開發管理員路徑。
- `go test ./internal/templates ./internal/lines ./internal/server ./internal/store` 用於樣板、設定及授權。設定 `HUSKY_TEST_DATABASE_URL` 後，`TestPostgresWorkspaceTemplates` 會驗證既有 repo 的明確套用、新 repo 的預設與略過、不同 repo 獨立覆寫、舊 run 固定分支不變、活動指派回滾及跨 workspace 拒絕。
- `cd web && npm run build` 已通過。`npm test -- deployment-templates.spec.ts --workers=1` 包含建立、更新、查看舊版、確認套用、409 後手動重試，以及接入時選擇設定來源。
- DL6 工作樹的執行沙箱限制了 PostgreSQL TCP 連線、Vite 本機監聽及 Chromium 啟動。請在整合環境跑 PostgreSQL 與瀏覽器案例。實際部署及 Git ref 由 DL5 在整合版本驗證。
