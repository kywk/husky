# FR7 成功部署分支衝突

FR7 已實作並驗證。部署線與工作區樣板遇到同名或路徑前綴衝突時，API 回傳 HTTP 400 與 `success_branch_overlap`，包含兩個目標識別碼、兩個分支及可單獨顯示的繁中訊息。畫面以目標名稱和識別碼標示衝突，並保留草稿供修正。套用樣板時也會指出與另一個進行中部署目標的分支衝突。[API 契約](../../api/recovery-and-reads.md) · [操作指南](../../guides/user-guide.md#設定成功部署分支)

| 驗收 | 環境與操作 | 預期與實際結果 |
| --- | --- | --- |
| RR-07 | 已安裝的 Chrome，獨立埠 4287。於部署線輸入 `deploy/staging/next` 和 `deploy/staging`。 | 通過。模擬 API 回 400，提示列出兩個目標與分支、標示欄位並保留草稿。改為 `deploy/dev` 後以原修訂儲存，回 200。 |
| RR-07 | 同一個 Chrome 測試埠，390 px 寬。於樣板設定兩個 `deploy/staging`。 | 通過。模擬 API 回 400，繁中提示與兩個欄位關聯，樣板名稱及分支草稿均保留。改為 `deploy/sit` 後建立成功，回 201。 |
| RR-07、DL-09 | 真實 PostgreSQL 17。建立及更新樣板、儲存部署線，並套用與進行中部署分支衝突的樣板。 | 通過。各入口回 400 與四個結構化欄位。套用失敗時交易回復，原 repo 分支設定保留。有效設定仍可儲存與套用。 |
| DL-09 | 真實 PostgreSQL 17 與本機 Git。兩個 repo 套用同一樣板並個別覆寫。沿用既有分支同步測試。 | 通過。repo 設定各自生效，舊 run 保留原先固定的成功分支。本機 Git 驗證成功 ref 寫入與補寫。 |

前端 `npm run build` 通過。Chrome 證據來自兩個 [Playwright 案例](../../../web/tests/success-branch-overlap.spec.ts)。後端證據來自 `TestPostgresWorkspaceTemplates`、`TestDeploymentLinesPostgres`、`TestSuccessBranchValidation`、`TestSuccessBranchProtectsTicketGlobDirectories` 與 `TestPostgresPinnedSuccessBranchesUseRealGit`。

GitLab／Runner 實機部署未執行。DL-09 的分支寫入以本機 Git 驗證。
