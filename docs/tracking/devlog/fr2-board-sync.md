# FR2 看板分支同步警示

FR2 已實作並完成下列驗證，待整合。基準提交 `ebb2318` 在 Chrome 可顯示原有卡片並處理拖曳修訂衝突。新增的 RR-03 案例在基準因看板沒有顯示同步狀態而失敗。

同步狀態在 `BoardPage` 掛載，依工作區與看板 ID 查詢。前景看板沿用 5 秒輪詢，點「重新整理」也會重讀狀態。 [產品規格](../../requirements/spec.md) · [操作指南](../../guides/user-guide.md)

| 驗收 | 操作與預期 | 實際結果與證據 |
| --- | --- | --- |
| RR-03 | 依序回傳空狀態、巡檢及事件同時失敗、僅事件失敗、HTTP 503、恢復成功。應顯示對應原因及可取得的最後成功時間，原卡可操作。 | 通過。空狀態提示尚無成功巡檢紀錄，兩個錯誤分開顯示，巡檢恢復後保留事件警示。503 顯示暫時無法確認，移卡按鈕仍可操作。成功後警示清除。 [瀏覽器測試](../../../web/tests/board-sync.spec.ts) |
| RR-03 看板範圍 | 切換服務、進入封存、返回看板，並讓同步端點回 403。應各自顯示當前看板狀態，封存頁停止查詢，403 時移除先前的錯誤與時間。 | 通過。切換後顯示新看板狀態。封存頁前進 10.4 秒的測試時鐘期間未增加同步請求，返回後重新讀取。403 只顯示暫時無法確認。 [瀏覽器測試](../../../web/tests/board-sync.spec.ts) |
| AC-10 分支巡檢 | 用分支 provider 替身讓第二頁讀取失敗，再完成巡檢。確認只有經查核缺失的分支會被標記。 | 通過。PostgreSQL 保留原有活動卡與 SHA，完整巡檢後才標記缺失分支，也補回新發現的待辨識分支。`/sync` 回應巡檢錯誤，恢復後錯誤清除並有成功時間。 [TestGitLabSyncPostgreSQL](../../../internal/gitlabsync/sync_test.go) |
| 移卡與登入回歸 | 拖曳後製造修訂衝突，重新讀取並移卡。確認重新整理、具名登出及工作階段失效的行為。 | 通過。修訂衝突重新載入後可移卡，具名登入及 401 返回登入頁的案例通過。 [看板測試](../../../web/tests/board.spec.ts) · [登入測試](../../../web/tests/session.spec.ts) |

`npm run build` 通過。Chrome 搭配 API 替身的 12 個案例全數通過。上述 AC-10 測試使用獨立 PostgreSQL 17 與 GitLab provider 替身。

## RR-03 實機驗收

2026-12-02 08:41:41 至 08:43:13（台灣時間）執行一個完整案例。暫用 `cmd/api` 與 `cmd/worker` 皆由 `work/fr2` 的 `a593d2711cb56768456d86224ef84c57bdab3418` 建置。使用預設 QA GitLab 的 `root/husky-t11-smoke`（專案 1），API 位於 `127.0.0.1:52820`，資料放在 PostgreSQL 16.16 的專用 schema `fr2_rr03_d03be2454f1d`。 [HTTP 回應及卡片回讀證據](evidence/fr2-rr03-live.jsonl)

| 時間（台灣時間） | 操作 | 實際結果 |
| --- | --- | --- |
| 08:42:18.156357 | 有效憑證巡檢兩支專用分支。 | `/sync` 回 200，`lastSuccessfulScanAt` 為本次巡檢時間。兩張卡在 local，部署線 revision 為 3。 |
| 08:42:22 | 刪除其中一支專用分支。 | GitLab 回 204，依分支名稱回查得到 404。 |
| 08:42:29.289216 | 暫用 worker 改用無效的 GitLab 憑證，再以真 adapter 執行巡檢。 | GitLab 回 401。`/sync` 回 200，包含 `scanError`，最後成功時間仍為 08:42:18.156357。看板回 200，兩張卡的 ID、SHA、位置與存在標記均一致，部署線 revision 仍為 3。 |
| 08:42:32 | 以交易短暫鎖定專用 schema 的同步狀態表。 | `/sync` 回 500（`internal_error`），API 記錄 PostgreSQL 鎖定逾時（`55P03`）。看板回 200，原卡資料一致。回滾後 `/sync` 回 200，仍可讀到原巡檢錯誤。 |
| 08:43:09.188259 | 換回有效憑證，等待暫用 worker 自動重試。 | `/sync` 回 200，`lastSuccessfulScanAt` 更新至本次巡檢時間，`scanError` 清除。只有已從 GitLab 移除的分支標為缺失，部署線 revision 更新至 4。 |
| 08:43:10 | 呼叫看板使用的 `PATCH /api/v1/boards/{id}/lines/assignments`。 | 舊 `expectedRevision: 3` 回 409，`currentRevision` 為 4。用剛讀到的 revision 4 再送，回 200、revision 5。回讀看板與部署線皆確認同一張卡、同一 SHA 已移至 DEV。 |

完整案例的 GitLab 寫入限於兩支 `qa-fr2/RR-03-d03be2454f1d-*` 分支。移卡前已停止暫用 worker，專用分支的 GitLab pipeline 與專用 schema 的組版執行均為零。08:43:13 已確認暫用 API／worker 停止、schema 移除、兩支分支的刪除皆回 204。準備階段因 GitLab 回應逾時而中止的兩次樣本也已確認回收。
