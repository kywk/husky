# UAT、正式發版與封存 API

[English](../en/api/releases.md) | 繁體中文

所有路徑使用 `/api/v1` 前綴。`{releaseListId}` 是看板回應中 release 列表的 `id`。發版命令限已啟用的開發管理員使用，查詢發版與封存沿用所屬看板的可見權限。

自訂線以 `POST /boards/{boardId}/releases` 建立批次，傳入 `releaseKey`、`lineId`、`stageId`、`releaseStageId` 及部署線的 `expectedRevision`。`stageId` 指定同一線上、位於正式發版階段之前的驗收部署欄位。回應使用原本的 Board 結構，配置的批次附帶 `releaseScope`。預設線建立批次可沿用 `releaseKey`。

| 方法與路徑 | 請求 | 回應 |
| --- | --- | --- |
| `POST /releases/{releaseListId}/approvals` | `{"runId":"…","artifactId":"…"}` | `201` 與核准紀錄。只接受 UAT 已確認的 run 與產物。 |
| `POST /releases/{releaseListId}/publish` | `{"runId":"…","artifactId":"…","approvalId":"…"}` | `202` 與發版工作。省略 `approvalId` 時使用該候選與產物最近一次的核准。 |
| `GET /releases/{releaseListId}/candidates` | | 配置批次的 `boardId`、`releaseListId`、`batch` 及符合目前批次內容的 `candidates`。驗收實體目標證據可對應同一候選時附帶 `current`。 |
| `GET /publishes/{id}` | | `200` 與發版工作。`id` 使用發版回應的值。 |
| `GET /boards/{boardId}/archives` | | 看板的完整封存快照陣列。 |
| `GET /boards/{boardId}/archives/page` | 選填 `limit` 與 `cursor` | 封存摘要 `items`，有下一頁時附 `nextCursor`。 |
| `GET /boards/{boardId}/archives/{archiveId}` | | 與完整清單相同格式的單筆快照。 |

核准回應包含 `id`、`boardId`、`releaseListId`、`releaseKey`、`runId`、`sha`、`artifactId`、`actorId`、`approvedAt`。UAT 切換版本後仍保留先前核准。發版需比對同一 release 的列表內容、基底與核准證據。

配置批次的核准另附 `batch`，保存線別、驗收與發版階段識別、設定修訂版、驗收目標與選填的正式目標。正式部署沿用同一候選和產物，並使用發版工作固定的目標。封存的 `approval.batch` 保留核准當時的設定識別。

新核准的 `targetConfigs.verification` 與選填的 `targetConfigs.production` 保存該次目標及 CI 快照。預設批次也會採用發版階段所綁定的正式目標。階段未綁定時沿用看板的正式環境映射。建立發版工作與快轉前都會比對驗收及正式目標的有效設定。快轉前發生不相容變更時，提交回 `409 candidate_changed`，已排程的工作進入 `revalidation_required`。快轉後的部署核對與續作使用原核准及快照，封存亦保存這份核准。

發版工作包含 `id`、`boardId`、`releaseListId`、`runId`、`artifactId`、`approvalId`、`status`、`requestedBy`、`requestedAt`。等待或失敗時可能附 `code` 與 `reason`。完成快轉後提供 `mainSha`，找到正式 pipeline 後附 `pipeline`，封存完成後提供 `archiveId`。

| 狀態 | 下一步 |
| --- | --- |
| `queued`、`publishing` | 輪詢發版工作。外部結果待核對時，worker 依同一操作識別碼繼續查證。 |
| `retryable` | 處理 `reason` 所列問題，再對同一 release 重送原本的 `runId` 與 `artifactId`。 |
| `revalidation_required` | 依 `code` 核對變更。`main_changed` 表示基底漂移，`candidate_changed` 表示列表內容或發版設定變更。以新候選部署 UAT 後重新核准。 |
| `succeeded` | 用 `archiveId` 在看板的封存清單開啟該批次。 |

GitLab 明確拒絕建立正式 pipeline 時，工作回到 `retryable`，`code` 為 `production_dispatch_rejected`。重送沿用原核准、已快轉的 SHA 與產物，在同一工作內建立新嘗試。`publishing` 搭配 `production_lookup_pending` 表示仍在核對原操作，保留目標席位。此時重送只會回傳既有工作。

命令遇到 `409` 時依錯誤碼處理。`uat_not_current` 表示請求的候選與產物無法在現行 UAT 確認，`approval_required` 表示找不到對應核准，`candidate_changed` 表示候選過期，`release_publishing` 表示同 repo 已有另一發版工作，`release_archived` 表示該列表已封存。發版排程後才發現的漂移由發版狀態回報。對同一候選重送已完成的發版會回傳同一筆工作與封存 ID。

封存的 `cards` 依核准時的組版順序保存，並附 `baseSha`、`candidateSha`、`mainSha`、`artifactId`、`approval`、`publishedBy`、`publishedAt`、`uatDeployment` 及配置正式部署時的 `productionDeployment`。頂層 `pipeline` 與 `deploymentId` 指向正式部署證據，僅快轉的 repo 則使用 UAT 證據。

## 封存分頁

摘要包括 `id`、`releaseKey`、`runId`、`publishedAt`，依發布時間由新到舊排列，同時發布時依 `id` 升冪排列。`limit` 預設為 25，可指定 1 至 100。取得 `nextCursor` 時，原樣傳入同一看板下次請求的 `cursor`。無資料回傳 `{"items":[]}`，末頁省略 `nextCursor`。

展開或直接開啟一筆封存時，可依摘要或工單連結帶來的 `archiveId` 查詢完整快照。單筆明細沿用封存當時的欄位。三種查詢皆使用看板可見權限。無效的 `limit` 或 `cursor` 分別回傳 `400 invalid_limit` 或 `400 invalid_cursor`。查無指定快照、快照屬於其他看板或看板不可見時回傳 `404 not_found`。
