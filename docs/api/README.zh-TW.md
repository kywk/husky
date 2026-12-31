# Husky v1 API 範例

[English](README.md) | 繁體中文

[控制中心畫面與資料來源](control-center.md) · [工單與 LDAP](ticket-ux-ldap.md) · [外掛 API 與 YAML](plugin-pipelines.md) · [高可用與機器通道](service-ha.md)

初版路徑使用 `/api/v1` 前綴。ID 與 Git ref 使用字串，ref 採完整名稱，修訂版使用正整數，時間採 RFC 3339。

[組版摘要與歷史 API](run-queries.md) · [UAT、正式發版與封存 API](releases.md) · [部署線設定與指派 API](deployment-lines.md) · [部署樣板 API](deployment-templates.md) · [上線強化與發版治理](governance.md)

| 請求 | HTTP | JSON 範例 |
| --- | --- | --- |
| `GET /api/v1/session` | 200 / 401 | [具名工作階段契約](session.md) · [登入回應](session.json) |
| `GET /api/v1/boards/payments` | 200 | [UAT 部署中](board-uat-deploying.json) · [UAT 狀態待確認](board-uat-unknown.json) |
| `POST /api/v1/boards/payments/releases` | 201 | 請求 `{"releaseKey":"20261219"}`，回傳更新後的 Board |
| `GET /api/v1/boards/payments/runs/summary` | 200 | 每個活動傳統列表的最近組版與相符卡片步驟。 |
| `GET /api/v1/boards/payments/runs/history` | 200 | 傳統及配置部署線的組版摘要，依游標分頁。 |
| `GET /api/v1/boards/payments/runs` | 200 | 相容介面，依時間回傳傳統組版的完整 Run 陣列。 |
| `GET /api/v1/runs/2` | 200 | [第二張卡片合併衝突](run-conflict.json) |
| `PATCH /api/v1/boards/payments/cards/card-pay-124` | 409 | [移卡請求](move-card.json) · [修訂版衝突回應](revision-conflict.json) |
| `GET /api/v1/workspaces/commerce/tickets/PAY-123` | 200 | 工單摘要列陣列 |
| `GET /api/v1/boards/payments/archives` | 200 | 封存快照陣列，最近發版者優先 |

## 工作區 GitLab

- `GET /api/v1/workspaces/{id}/gitlab` 回傳工作區連線。初始 `revision` 為 0，`baseUrl` 為空字串。回應提供驗證方式與參照，Access Token 欄位只接受寫入。
- `PUT /api/v1/workspaces/{id}/gitlab` 儲存設定，例如 `{"expectedRevision":0,"baseUrl":"https://gitlab.example","groupIdentifier":"team/platform","includeSubgroups":true,"authentication":"environment","credentialRef":"env:GITLAB_TOKEN","webhookSecretRef":"env:GITLAB_HOOK"}`。驗證方式也可填 `none`（公開存取）或 `token`（另傳 `accessToken`，沿用同一實例已儲存的權杖時可省略）。設定更新後回傳新 `revision`。
- 工作區設定與手動接入看板時，GitLab 主機及 `env:` 參照須通過部署端白名單，否則回 400 `gitlab_host_not_allowed` 或 `secret_ref_not_allowed` 且不儲存。列出專案時也會重新檢查。見[啟動設定](governance.md#啟動設定)。
- HTTPS GitLab 連線的 `skipTlsVerify` 預設為 `false`。設為 `true` 會略過該連線的伺服器憑證及名稱驗證。更新同一網址時省略此欄會沿用原值。
- `GET /api/v1/workspaces/{id}/gitlab/projects?revision=1` 回傳 `items` 及選填的 `nextCursor`。可傳 `search`，下一頁另傳 `cursor`。專案的 `id` 是字串，`registered` 表示已接入。只有看板屬於當前工作區時才附上 `boardId`。
- `GET /api/v1/workspaces/{id}/boards` 回傳該工作區可見看板的摘要陣列。
- `POST /api/v1/workspaces/{id}/boards` 傳入 `{"name":"Payments","workspaceGitLab":{"projectId":"123","revision":1}}`，即可使用工作區連線建立看板。原有的手動 `gitlab` 格式仍可使用。修訂過期回傳 409 `workspace_gitlab_changed`，已接入的專案回傳 409 `repository_already_registered`。
- 接入時可用 `settings.ticketBranchPatterns` 設定多組 glob，並用 `topology` 設定自訂部署線和 GitLab 環境。看板設定 GET 回傳完整規則，PATCH 傳陣列可替換整組。相容的 `ticketBranchPattern` 讀寫第一筆。[接入拓撲與樣板](deployment-templates.md#接入新-repo)

## 看板與移卡

- `GET /api/v1/boards/{id}`、`GET /api/v1/boards/{id}/lines` 與 `GET /api/v1/boards/{id}/runs/summary` 回應帶弱 `ETag`。以 `If-None-Match` 帶回且內容未變時回 304、不含 body；授權每次照常檢查。回應仍為 `Cache-Control: no-store`，標籤與內容由用戶端自行保存。
- 用戶端送 `Accept-Encoding: gzip` 時，1 KiB 以上的 JSON 與文字回應以 gzip 傳輸。附件下載維持原內容。
- `lists` 依 local、dev、sit、release 排列，各列表的 `cards` 依畫面順序排列。只有 release 列表提供 `releaseKey`。各 repo 以 `provider`、`instance`、`projectId` 辨識。`path` 用於顯示。
- `revision` 是看板列表與卡片位置的樂觀鎖。`lists[].revision` 表示該列表的組版內容版本，來源 SHA 或分支存在狀態改變時也會遞增。移卡與受影響列表的修訂版及重算意圖在同一交易更新。
- `beforeCardId` 指定目的列表中的下一張卡。移卡時先從舊位置移除該卡，再定位相鄰卡。省略位置表示移至末尾。成功回傳 HTTP 200 與更新後的看板。遇到 `revision_conflict` 時重新讀取看板。
- 新 release 接在既有列表之後，使用可作為單一 Git ref 路徑片段的 `releaseKey`。同一看板內重複使用已登記的 key 回傳 HTTP 409 `release_exists`。
- 看板與 run 的 workspace 由服務端依資源查得。授權以服務端政策判定。現行具名登入採全域管理政策，工作區與 repo 仍限定資料查詢範圍。詳見[工作階段契約](session.md)。

## 組版與部署

- run 以 `snapshot.listRevision`、`baseSha`、上游成功部署及排序後的卡片 SHA 固定組版輸入。release 從基底起步。SIT 與 DEV 只有在確認上游從未部署時才可省略 `upstream`。遇到衝突時，run 為 `blocked`，衝突步驟列出 `conflictFiles`，後續步驟保持 `pending`。空的 `deployments` 代表尚無部署嘗試。
- `environments` 以 DEV、SIT、UAT 為鍵。兩份看板範例描述同一次 B 部署。部署中保留先前確認的 A 為 `current`，同時顯示 B 為 `active`。B 結果待核對時，`current` 為 `null`，`lastSuccessful` 繼續指向 A，並保留 B 和排隊項目。經證實回滾時，`current` 可指向比 `lastSuccessful` 更早的版本。
- `queue` 依排程順序列出待組版列表及修訂版。`readyAt` 是最早可排程時間，仍受上游與目標環境的執行限制。空集合皆以 JSON 陣列 `[]` 回傳。
- 部署嘗試保存 `operationId`。復原時先依該識別碼查證外部操作，核對 SHA、環境及產物後才能更新成功紀錄。run 為 `ref_sync_pending` 時，已保存成功證據，重試只補寫固定 ref。更早的回報須通過執行順序檢查才可更新現行版本。

- `POST /api/v1/boards/{id}/environments/{env}/reconcile` 要求立即核對環境現況，`env` 為 `DEV`、`SIT` 或 `UAT`，不需本文。回 202，由 worker 核對，不會重新派送。其他環境名稱回 400。

## CI 產物上傳

部署 Job 以 `PUT /api/v1/internal/deployments/{operationId}/artifacts/{uploadId}?path=<相對路徑>` 上傳檔案，不使用瀏覽器工作階段。`uploadId` 是 Job 產生的 UUID，重送時沿用。

| 項目 | 規則 |
| --- | --- |
| 標頭 | `Authorization: Bearer <GitLab ID token>`、`Content-Type: application/octet-stream`、`X-Artifact-SHA256`（64 位小寫十六進位）與 `Content-Length` |
| 身分 | ID token 的專案、ref、SHA、環境與 pipeline 須符合該次部署，且 Job 為目標設定的部署 Job |
| 路徑 | 須與目標設定的 `ci.artifactPaths` 其中一筆完全相同。拒絕絕對路徑、`..`、反斜線與控制字元 |
| 成功 | 首次 201，同 `uploadId` 且內容相同的重送 200，回傳檔案紀錄 |

| 錯誤 | 意義與處理 |
| --- | --- |
| 409 `artifact_operation_pending` | 部署尚未登錄 pipeline，依 `Retry-After` 重試 |
| 409 `artifact_content_conflict` | 已收過不同內容 |
| 413 `artifact_too_large`、422 `artifact_checksum_mismatch` | 超過 `HUSKY_ARTIFACT_MAX_BYTES`，或長度與摘要不符 |
| 503 `artifact_storage_unavailable`、`artifact_platform_unavailable` | 儲存空間或 GitLab 暫時無法使用，可重試 |

使用者以 `GET /api/v1/boards/{id}/runs/{runId}/artifacts` 列出（可傳 `targetId`、`limit`、`cursor`），再以 `…/artifacts/{artifactId}/download` 下載。每次下載重查授權，過期檔案回 410 `artifact_expired`。

## 介面文字的代碼

固定的中文句另附代碼與參數，供其他語言翻譯。中文欄位、HTTP 狀態與原有代碼不變，新欄位只在有內容時出現。

| 位置 | 原有欄位 | 新增欄位 |
| --- | --- | --- |
| 錯誤回應 | `code`、`message`、`details` | `reason`（比 `code` 更細的句子代碼）、`params` |
| 組版、部署嘗試、發版、退版、失敗摘要 | `reason` | `reasonCode`、`reasonParams` |
| 環境的等待說明 | `waitingReason` | `waitingReasonCode`、`waitingReasonParams` |
| 跨服務總覽的固定目標名稱 | `name` | `nameCode` |

- `params` 的值都是字串，只含中文句已寫出的內容。
- 錯誤回應先查 `reason`，沒有時查 `code`，再沒有就顯示 `message`。登入與權限錯誤只有 `code`。
- 升級前保存的資料與外部系統回傳的內容沒有代碼，直接顯示原文。
- 完整代碼見 [server-codes.json](../../web/tests/contracts/server-codes.json)。聊天室通知、CLI 與日誌不附代碼。

## 工單摘要與封存

- 工單摘要依可讀的 repo 與分支分列。每列包含 `boardId`、`repository`、`branchRef` 及 `archives`（`id`、`releaseKey`）。有活動卡時包含 `cardId`、`listKind`，release 卡片另含 `releaseKey`。最近一次包含該卡的 run 可提供 `runId`、`runStatus`、`stepStatus`、`failedStep`、`deploymentStatus`、`pipeline` 與 `reason`。只出現在封存中的分支也會列出。
- `assignments` 依部署線與階段列出每個指派，包含 `id`、`lineId`、`lineName`、`stageId`、`stageName`，並依設定附上目標及批次。`latestRun` 提供該指派最近組版、合併步驟、失敗原因及 pipeline。`current` 提供實體目標上可確認屬於此指派的證據，包含 `runId`、工單 `cardSha`、候選 `sha`、不可變 `artifactId`、部署與 pipeline 識別。狀態待核對或目標已切換時，仍可在 `lastConfirmed` 找到此指派自己的最近確認紀錄。
- 封存陣列回傳當次發版的不可變快照，包含 `id`、`releaseKey`、`runId`、依序排列的 `cards`、`baseSha`、`candidateSha`、`mainSha`、`artifactId`、`approval`、`publishedBy`、`publishedAt` 和可查得的部署證據。
- 可讀範圍內沒有符合項目時回傳 `[]`。摘要與直接查詢皆以服務端解析的 workspace 與 repo 權限為準。

### A/B 路由觀測

部署 job 若能從流量控制器讀回套用後的路由設定，可在已驗證的 `husky-deployment.json` 加入選填的 `routing`。以下範例表示部署時控制器回報此槽的設定權重為 12.5%。保留控制器回條或設定版本以供追查。

```json
{
  "routing": {
    "environment": "experiment/a",
    "candidate_sha": "0123456789abcdef0123456789abcdef01234567",
    "controller": "gateway",
    "receipt_id": "route-payments-generation-42",
    "observed_at": "2026-11-29T10:00:00Z",
    "weight_bps": 1250
  }
}
```

Husky 比對部署目標、候選 SHA、pipeline 時間範圍與權重（0 至 10000 基點）。符合條件時，部署證據附帶 `routing.controller`、`receiptId`、`observedAt`、`weightBps`。來源為該 GitLab job 的產物；CI 整合負責向控制器讀回資料。這筆數值描述觀測時間點的路由設定。部署之後的調整及實際請求量須向控制器或監控系統查詢。

發版復原原因碼、封存分頁與明細、設定錯誤及工作區查詢介面見[改善契約](recovery-and-reads.md)。
