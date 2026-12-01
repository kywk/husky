# 發版復原與查詢 API 契約草案

本文件供分批實作與契約測試使用。路徑省略 /api/v1。

| 介面 | 輸入與成功回應 | 錯誤或相容行為 |
| --- | --- | --- |
| 既有正式發版與重試 | 沿用同批 publish job、核准與查詢入口。明確未受理時沿用 retryable 狀態，新增原因碼 production_dispatch_rejected；未知沿用 production_lookup_pending。 | 未知不可重新派送。客戶端可用既有 reason 顯示繁中處置說明。 |
| GET /boards/{id}/sync | 沿用 lastScanAt、lastSuccessfulScanAt、scanError、eventError，欄位可省略。 | 無成功時間時顯示尚無成功紀錄；請求失敗與成功取得的空狀態分別顯示。 |
| GET /boards/{id}/archives/page | limit 預設 25，範圍 1–100；cursor 選填。回傳 items 與選填 nextCursor。每筆含 id、releaseKey、runId、publishedAt。依 publishedAt 降冪、id 升冪；游標綁定看板與末筆排序鍵。用 limit+1 判斷下一頁。 | 無資料為空 items，無效游標或超出範圍的 limit 回 400。原 GET /boards/{id}/archives 繼續回完整陣列。 |
| GET /boards/{id}/archives/{archiveId} | 回傳與原完整清單同格式的單筆快照，保留舊快照選填欄位。 | 沿用看板授權，通過後查無此筆或該筆屬其他看板時均回 404。 |
| 成功分支衝突 | 儲存或套用時回 HTTP 400，code 為 success_branch_overlap，附 message 與 details。details 包含 targetId、branch、otherTargetId、otherBranch。 | 使用既有錯誤 envelope，其他驗證錯誤維持原合約。message 為可單獨顯示的繁中說明。 |
| workspace 工單摘要、GitLab 專案搜尋與選取 | 沿用既有路徑、JSON 欄位、權限、修訂與游標。 | 以同一組契約案例對照修改前後回應，涵蓋不可見、空集合及平台錯誤。 |

封存末頁回應範例：

```json
{"items":[{"id":"a047eb41-147b-416c-a110-4f3819ab4736","releaseKey":"20261205","runId":"8e1bccda-42ae-40cb-a785-967c8bd4c86c","publishedAt":"2026-12-05T08:00:00Z"}]}
```
