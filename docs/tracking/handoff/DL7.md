# DL7 成功部署分支

DL-09 與 AC-06 的實作已接上目標編輯、repo／樣板驗證和兩種排程。`0012_success_branches.sql` 固定每次 run 的 `successRef`，並回填升級前的分支。舊式 UAT 保留每批次分支，已開始的 QAS run 保留原 ref 與 CAS 預期值。候選派送使用目的地的設定版與成功分支。[API 契約](../../api/deployment-templates.md) · [操作指南](../../guides/user-guide.md)

| 驗收 | 操作與預期 | 結果 |
| --- | --- | --- |
| DL-09、AC-06 | 在 bare Git repo 嘗試更新受保護、非該次及路徑重疊的 ref。異動 ref 後執行 CAS，再恢復預期值並重試。 | `TestCustomSuccessRefCASWithRealGit` 通過，外部更新受保護且重試得到原部署 SHA。 |
| DL-09 | 拒絕完整 ref、基底、工單、保留命名空間、其他目標以及正式發版目標的衝突設定。 | `TestSuccessBranchValidation` 通過。 |
| DL-09、AC-06 | 跑 PostgreSQL 遷移、設定 API、舊式與新式 run、派送、Git 拒寫後重試及 webhook 排除。 | `TestPostgresPinnedSuccessBranchesUseRealGit`、`TestDeploymentLinesPostgres`、`TestPostgresUpgradeEnvironmentNames` 已備妥。此工作樹的沙箱拒絕連線至 PostgreSQL。 |
| DL-09 | 在部署線設定儲存、重新載入及清空成功分支。 | TypeScript 與前端建置通過。Playwright 的本機服務與 Chromium 啟動均遭沙箱拒絕。 |
