# UAT、正式發版與封存 API

所有路徑使用 `/api/v1` 前綴。`{releaseListId}` 是看板回應中 release 列表的 `id`。發版命令限已啟用的開發管理員使用，查詢發版與封存沿用所屬看板的可見權限。

| 方法與路徑 | 請求 | 回應 |
| --- | --- | --- |
| `POST /releases/{releaseListId}/approvals` | `{"runId":"…","artifactId":"…"}` | `201` 與核准紀錄。只接受 REG 已確認的 run 與產物。 |
| `POST /releases/{releaseListId}/publish` | `{"runId":"…","artifactId":"…","approvalId":"…"}` | `202` 與發版工作。省略 `approvalId` 時使用該候選與產物最近一次的核准。 |
| `GET /publishes/{id}` | | `200` 與發版工作。`id` 使用發版回應的值。 |
| `GET /boards/{boardId}/archives` | | 看板的封存清單。 |

核准回應包含 `id`、`boardId`、`releaseListId`、`releaseKey`、`runId`、`sha`、`artifactId`、`actorId`、`approvedAt`。REG 切換版本後仍保留先前核准。發版需比對同一 release 的列表內容、基底與核准證據。

發版工作包含 `id`、`boardId`、`releaseListId`、`runId`、`artifactId`、`approvalId`、`status`、`requestedBy`、`requestedAt`。等待或失敗時可能附 `code` 與 `reason`。完成快轉後提供 `mainSha`，封存完成後提供 `archiveId`。

| 狀態 | 下一步 |
| --- | --- |
| `queued`、`publishing` | 輪詢發版工作。外部結果待核對時，worker 依同一操作識別碼繼續查證。 |
| `retryable` | 處理 `reason` 所列問題，再對同一 release 重送原本的 `runId` 與 `artifactId`。 |
| `revalidation_required` | 依 `code` 核對變更。`main_changed` 表示基底漂移，`candidate_changed` 表示列表內容或發版設定變更。以新候選部署 REG 後重新核准。 |
| `succeeded` | 用 `archiveId` 在看板的封存清單開啟該批次。 |

命令遇到 `409` 時依錯誤碼處理。`reg_not_current` 表示請求的候選與產物無法在現行 REG 確認，`approval_required` 表示找不到對應核准，`candidate_changed` 表示候選過期，`release_publishing` 表示同 repo 已有另一發版工作，`release_archived` 表示該列表已封存。發版排程後才發現的漂移由發版狀態回報。對同一候選重送已完成的發版會回傳同一筆工作與封存 ID。

封存的 `cards` 依核准時的組版順序保存，並附 `baseSha`、`candidateSha`、`mainSha`、`artifactId`、`approval`、`publishedBy`、`publishedAt`、`regDeployment` 及配置正式部署時的 `productionDeployment`。頂層 `pipeline` 與 `deploymentId` 指向正式部署證據，僅快轉的 repo 則使用 REG 證據。
