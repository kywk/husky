# 看板組版摘要與歷史 API

[English](../en/api/run-queries.md) | 繁體中文

所有路徑使用 `/api/v1` 前綴。服務端先解析路徑資源，確認 workspace 成員資格及 repo 讀取權，再執行資料查詢。未登入回傳 `401`，不可讀或不存在的資源回傳 `404`。空集合以 `[]` 回傳。

| 方法與路徑 | 用途 |
| --- | --- |
| `GET /boards/{boardId}/runs/summary` | 看板輪詢目前活動的傳統列表及卡片組版狀態。 |
| `GET /boards/{boardId}/runs/history?limit=25&cursor=…&targetId=…` | 逐頁查詢傳統看板以及配置部署線的組版，可用穩定的目標 ID 篩選。 |
| `GET /boards/{boardId}/deployment-lines/runs/{runId}` | 開啟單筆完整組版明細，包含快照、合併步驟及各次部署證據。 |
| `GET /boards/{boardId}/environments/{env}/run-failure` | 傳統目標對話框所需的最近一次部署失敗。 |
| `GET /releases/{releaseListId}/legacy-candidates` | 查詢傳統 release 當前欄位修訂版的 UAT 候選。 |

## 看板摘要

回應為 `{ "boardId": "…", "lists": […] }`。每個尚未封存且曾有傳統組版的 DEV、SIT 或 release 列表各有一筆，依看板欄位順序排列。每筆含 `id`（組版 ID）、`listId`、`status` 與 `steps`。服務端依 `createdAt DESC, id DESC` 選取各列表最新組版，所以其他列表新增任意數量的執行，舊列表仍可顯示自己的最新結果。

`steps` 依合併順序，僅包含目前仍指派至該欄位且輸入 SHA 相符的卡片步驟。每步提供 `cardId`、`inputSha`、`status`。看板會再比對畫面上的卡片 SHA，以處理看板與摘要請求之間的更新。

## 分頁紀錄

回應為 `{ "boardId": "…", "items": […], "nextCursor": "…" }`。每筆包含 `id`、`createdAt`、`status`、`environment`、`lineId`、`stageId`、`targetId`、`targetEnvironment`，並依資料附帶 `listId`、`releaseKey`、`candidateSha`、`deploymentStatus` 與 `pipeline`。來源與目標依該次組版記錄，傳統組版使用預設部署線。部署狀態與 pipeline 取自最後一次非正式發布的部署嘗試。

- `limit` 預設為 25，接受 1 至 100 的整數，超出範圍或格式錯誤回傳 `400 invalid_limit`。
- 首頁省略 `cursor`。後續頁原樣傳入上一頁的 `nextCursor`。游標綁定看板及選填的 `targetId`，格式錯誤或範圍不符回傳 `400 invalid_cursor`。
- 依 `createdAt DESC, id DESC` 排列，下一頁從上一頁最後一筆之後開始。同時間建立的紀錄依 ID 區分。返回最新紀錄時重新讀取首頁。最後一頁省略 `nextCursor`。
- 快照、合併步驟及完整嘗試與證據可經明細路徑取得。明細與重試路徑同時檢查看板與組版 ID。

## 傳統部署與發版

- `env` 接受 `DEV`、`SIT`、`UAT`。其他值回傳 `400 invalid_environment`。回應含 `boardId`、`environment` 及選填的 `failure`。最近失敗可來自舊批次或封存列表，以嘗試結束時間（缺少時採用開始時間）及嘗試序號排序。失敗資訊包含 `runId`、`status`、`at`，並依資料附帶 `reason`、`pipeline`。介面比較該時間與最近成功版本，只顯示較新的失敗。配置目標沿用 [部署線執行 API](deployment-line-runtime.md) 的 runtime。
- 活動傳統 release 的候選回應含 `boardId`、`releaseListId`、`listRevision` 與 `candidates`。每筆候選提供 `runId`、`artifactId`、`sha`，依組版建立時間與 ID 由新到舊。看板修訂版與候選欄位修訂版一致時，介面才會顯示這批候選。發版與核准仍依 [發版 API](releases.md) 驗證候選。

## 相容介面

`GET /boards/{boardId}/runs` 依建立時間與 ID 由新到舊回傳傳統組版的完整 `Run[]`。`GET /boards/{boardId}/deployment-lines/runs` 依原有篩選欄位回傳完整 `Run[]`。`GET /runs/{runId}` 依組版所屬看板授權並回傳完整 `Run`。
