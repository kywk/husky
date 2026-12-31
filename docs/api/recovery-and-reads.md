# 發版復原與查詢 API 契約

[English](../en/api/recovery-and-reads.md) | 繁體中文

本文件記錄已整合的發版復原與查詢介面。路徑省略 `/api/v1`。契約驗收與 GitLab 實機驗收進度見 [FR9 交接](../tracking/handoff/FR9.md)。

| 介面 | 輸入與成功回應 | 錯誤或相容行為 |
| --- | --- | --- |
| 既有正式發版與重試 | 沿用同批發版工作、核准與查詢入口。明確未受理時回到 `retryable`，原因碼為 `production_dispatch_rejected`。待核對時維持 `publishing`，原因碼為 `production_lookup_pending`。 | 待核對期間重送會回傳原工作。客戶端可用 `reason` 顯示繁中處置說明，或以 `reasonCode` 翻譯。 |
| GET /boards/{id}/sync | 沿用 lastScanAt、lastSuccessfulScanAt、scanError、eventError，欄位可省略。 | 無成功時間時顯示尚無成功紀錄；請求失敗與成功取得的空狀態分別顯示。 |
| GET /boards/{id}/archives/page | limit 預設 25，範圍 1–100；cursor 選填。回傳 items 與選填 nextCursor。每筆含 id、releaseKey、runId、publishedAt。依 publishedAt 降冪、id 升冪；游標綁定看板與末筆排序鍵。用 limit+1 判斷下一頁。 | 無資料為空 items，無效游標或超出範圍的 limit 回 400。原 GET /boards/{id}/archives 繼續回完整陣列。 |
| GET /boards/{id}/archives/{archiveId} | 回傳與原完整清單同格式的單筆快照，保留舊快照選填欄位。 | 查無此筆、該筆屬其他看板或看板不可見時，均回 `404 not_found`。 |
| 成功分支衝突 | 儲存或套用時回 HTTP 400，code 為 success_branch_overlap，附 message 與 details。details 包含 targetId、branch、otherTargetId、otherBranch。 | 使用既有錯誤 envelope，其他驗證錯誤維持原合約。message 為可單獨顯示的繁中說明，params 帶有翻譯所需的值。 |
| GET /workspaces/{id}/tickets/{key} | 沿用既有摘要的 JSON 欄位及順序，依可見看板回傳活動與封存資料。 | 不可見的工單與查無工單皆回 `200` 及 `[]`。 |
| GET /workspaces/{id}/gitlab/projects、POST /workspaces/{id}/boards | 專案搜尋沿用 `revision`、`search` 與 `cursor`。以工作區連線接入看板時，提交 `workspaceGitLab.projectId` 及 `workspaceGitLab.revision`。 | 建板前重查專案可見性及群組範圍。專案移出範圍回 `400 invalid_request`，連線修訂過期回 `409 workspace_gitlab_changed`。兩者均拒絕建板。 |

以下範例為封存末頁回應。

```json
{"items":[{"id":"a047eb41-147b-416c-a110-4f3819ab4736","releaseKey":"20261205","runId":"8e1bccda-42ae-40cb-a785-967c8bd4c86c","publishedAt":"2026-12-05T08:00:00Z"}]}
```
