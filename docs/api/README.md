# Husky v1 API 範例

初版路徑使用 `/api/v1` 前綴。ID 與 Git ref 使用字串，ref 採完整名稱，修訂版使用正整數，時間採 RFC 3339。

| 請求 | HTTP | JSON 範例 |
| --- | --- | --- |
| `GET /api/v1/boards/payments` | 200 | [REG 部署中](board-reg-deploying.json) · [REG 狀態待確認](board-reg-unknown.json) |
| `GET /api/v1/runs/2` | 200 | [第二張卡片合併衝突](run-conflict.json) |
| `PATCH /api/v1/boards/payments/cards/card-pay-124` | 409 | [移卡請求](move-card.json) · [修訂版衝突回應](revision-conflict.json) |

## 看板與移卡

- `lists` 依 local、dev、qas、release 排列，各列表的 `cards` 依畫面順序排列。只有 release 列表提供 `releaseKey`。各 repo 以 `provider`、`instance`、`projectId` 辨識。`path` 用於顯示。
- `revision` 是看板列表與卡片位置的樂觀鎖。`lists[].revision` 表示該列表的組版內容版本，來源 SHA 或分支存在狀態改變時也會遞增。移卡與受影響列表的修訂版及重算意圖在同一交易更新。
- `beforeCardId` 指定目的列表中的下一張卡。移卡時先從舊位置移除該卡，再定位相鄰卡。省略位置表示移至末尾。成功回傳 HTTP 200 與更新後的看板。遇到 `revision_conflict` 時重新讀取看板。
- 看板與 run 的 workspace 由服務端依資源查得。一般成員須同時具備 workspace 成員資格與 repo 讀取權。移卡還須通過卡片策略。

## 組版與部署

- run 以 `snapshot.listRevision`、`baseSha`、上游成功部署及排序後的卡片 SHA 固定組版輸入。release 從基底起步。QAS 與 DEV 只有在確認上游從未部署時才可省略 `upstream`。遇到衝突時，run 為 `blocked`，衝突步驟列出 `conflictFiles`，後續步驟保持 `pending`。空的 `deployments` 代表尚無部署嘗試。
- `environments` 以 DEV、QAS、REG 為鍵。兩份看板範例描述同一次 B 部署。部署中保留先前確認的 A 為 `current`，同時顯示 B 為 `active`。B 結果待核對時，`current` 為 `null`，`lastSuccessful` 繼續指向 A，並保留 B 和排隊項目。經證實回滾時，`current` 可指向比 `lastSuccessful` 更早的版本。
- `queue` 依排程順序列出待組版列表及修訂版。`readyAt` 是最早可排程時間，仍受上游與目標環境的執行限制。空集合皆以 JSON 陣列 `[]` 回傳。
- 部署嘗試保存 `operationId`。復原時先依該識別碼查證外部操作，核對 SHA、環境及產物後才能更新成功紀錄。run 為 `ref_sync_pending` 時，已保存成功證據，重試只補寫固定 ref。更早的回報須通過執行順序檢查才可更新現行版本。
