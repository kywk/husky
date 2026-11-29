# DL4 工單摘要、發版與 A/B 槽證據

| 驗收 | 操作與預期 | 證據 |
| --- | --- | --- |
| DL-06、DL-08 | 查詢跨 repo 工單。只列出同一工作區可讀 repo，按指派追溯候選、產物、最末失敗及組版連結。共用實體目標上的其他指派證據不會誤列。 | `TestPostgresTicketAssignmentProofs`、`web/tests/deployment-evidence.spec.ts` |
| AC-09、AC-10、DL-08 | 在自訂線建立批次，驗證過期修訂、錯誤批次或產物及未核准發版會被拒絕。完成快轉與部署後，封存保留驗收及正式證據，同卡其他指派繼續保留。 | `TestPublishConfiguredBatchUsesExactApprovalAndKeepsOtherAssignments`、`TestConfiguredReleasePinsContentAndDestination` |
| DL-07 | 開啟兩個部署槽各自查看版本、產物及失敗。目標待核對時保留歷史證據。只有帶有外部控制器回條的證據顯示部署當時權重。 | `TestPostgresTicketAssignmentProofs`、`web/tests/deployment-evidence.spec.ts` |

整合工作樹已通過 `go test ./...` 的非 PostgreSQL 測試、`npm run build` 與 `git diff --check`。PostgreSQL 與 Playwright 的新情境已加入測試。管理沙箱拒絕連線本機 PostgreSQL 並阻擋 Vite 在本機監聽，留待整合環境執行。GitLab／Runner 實機證據由 DL5 驗收。
