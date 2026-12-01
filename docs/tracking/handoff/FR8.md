# FR8 工作區 GitLab 專案目錄交接

工作區 GitLab 專案目錄已由 `cmd/api` 注入。搜尋與建板前重新查核使用同一個目錄介面。工作區設定修訂失效時，管理員可先重新載入 GitLab 設定再選取。 [操作指南](../../guides/user-guide.md#管理員接入-gitlab)

FR8 已實作。共用 QA 由 PM 監控，GitLab 和 PostgreSQL 案例待環境就緒後重跑。RR-08、AC-01 與 AC-12 的結果和指令見 [FR8 驗收紀錄](../devlog/workspace-project-catalog.md#在共用-qa-重跑)。
