# 部署線 API（DL1）

[English](../en/api/deployment-lines.md) | 繁體中文

`GET /api/v1/boards/{boardID}/lines` 回傳 HTTP 200 與下列資料。PUT、PATCH 成功也回傳同一份結構。所有陣列在空集合時回傳 `[]`。

```json
{
  "boardId": "<看板 UUID>",
  "revision": 4,
  "configRevision": 1,
  "localListId": "<共用 local 列表 UUID>",
  "lines": [{"id":"default","name":"預設","stages":[
    {"id":"dev","name":"DEV","kind":"deploy","targetId":"dev","upstreamTargetId":"sit"},
    {"id":"sit","name":"SIT","kind":"deploy","targetId":"sit","upstreamTargetId":"uat"},
    {"id":"uat","name":"UAT","kind":"deploy","targetId":"uat"},
    {"id":"release","name":"正式發版","kind":"release"}
  ]}],
  "targets": [
    {"id":"dev","name":"DEV","environment":"DEV"},
    {"id":"sit","name":"SIT","environment":"SIT"},
    {"id":"uat","name":"UAT","environment":"UAT"}
  ],
  "releaseBatches": [{"id":"<列表 UUID>","releaseKey":"20261219","position":3,"lineId":"default","stageId":"uat","releaseStageId":"release"}],
  "assignments": [{"id":"<指派 UUID>","cardId":"<來源卡 UUID>","lineId":"default","stageId":"uat","releaseListId":"<列表 UUID>","position":0}]
}
```

- `revision` 是兩個寫入端點共用的看板部署線修訂版，與舊看板的 `revision` 分開。`configRevision` 識別不可變的設定快照。`lines` 與 `stages` 陣列順序定義呈現及晉級順序。`upstreamTargetId` 則指定組版時繼承的最近成功目標，省略時由基底分支組版。
- `targets[].environment` 是 GitLab 實體環境名稱。多個階段可以引用同一個目標 ID。`tracking` 階段提供指派及排序。`deploy` 階段必填 `targetId`，可填 `upstreamTargetId`。`release` 階段對應既有核准、快轉與封存操作，可選 `targetId` 並沿用既有正式發版 API。
- 來源卡的分支與 SHA 可從既有看板 API 依 `cardId` 查得。共用 local 由 `localListId` 識別。`releaseBatches` 依列表順序回傳活動批次與綁定的驗收、發版階段。`default/uat` 指派須提供 `releaseListId`，自訂線的驗收階段可選一般組版或對應批次。正式發版批次以基底分支及批次內的指派組版。各目的地的 `position` 自 0 起算。

## 更新設定

`PUT /api/v1/boards/{boardID}/lines` 請求結構為 `{"expectedRevision":4,"lines":[…],"targets":[…]}`，兩個陣列均為完整替換。至少保留一條線及各線至少一個階段。ID 使用 `[a-z0-9][a-z0-9_-]{0,63}`。線與目標 ID 在看板內唯一，階段 ID 在線內唯一，實體環境名稱在同一設定版內唯一。名稱與環境須有文字。組版相依的目標圖須無環。活動指派與發版批次使用中的階段須保留原用途與 ID，涵蓋預設批次的驗收與正式發版階段。違反此限制回 `409 stage_in_use`。預設線中的 `dev`、`sit`、`uat` 保留為部署用途，`release` 保留為正式發版用途。欲保留刪除階段後的實體部署目標，PUT 請繼續帶入該目標。實質變更建立下一個 `configRevision`，並遞增 `revision`。

### 實體目標 CI 設定

`targets[].ci` 可省略。現有目標按 ID 保留已儲存的 CI 設定，新目標使用其用途的預設。提交 `ci` 時須提供下列完整欄位。

```json
{
  "triggerMode": "manual",
  "deploymentJob": "deploy: sit",
  "artifactPaths": ["dist/release-manifest.json"]
}
```

- 一般目標可選 `after_merge` 或 `manual`，預設 `after_merge`。切換為 `manual` 時，儲存交易移除該目標的待排自動意圖，卡片位置仍由指派管理。
- 正式目標使用 `approval_only`。正式目標由發版階段綁定或看板的舊式正式環境映射決定。
- `deploymentJob` 使用 GitLab Job 完整名稱，也可設定為 `null` 以沿用原部署核對。設定 `artifactPaths` 時須指定 Job。路徑為 repo 內相對檔案路徑，重複項依首次出現順序合併，空陣列表示沒有收集路徑。
- `ci:null`、缺欄、不合用途的觸發方式或無效路徑回 `400 invalid_request`。可提交適用的預設觸發方式、`deploymentJob:null` 與 `artifactPaths:[]` 清除自訂值。多使用者提交舊修訂時回 `409 revision_conflict` 及 `currentRevision`。

## 更新指派

`PATCH /api/v1/boards/{boardID}/lines/assignments` 接受下列物件。

```json
{
  "expectedRevision": 4,
  "operation": "add",
  "cardId": "<來源卡 UUID>",
  "destinations": [
    {"lineId":"default","stageId":"dev"},
    {"lineId":"internal","stageId":"qa","beforeAssignmentId":"<同目的地指派 UUID>"}
  ]
}
```

- `add` 接受一或多個目的地。`move` 另需 `assignmentId`，接受一個目的地。`move` 搭配 `destinations: []` 移除所選指派，保留來源卡及其他指派。
- 省略 `beforeAssignmentId` 時追加至末尾。有指定時須為目的地中另一張卡的指派 UUID。`move` 可在同一目的地排序。目的地已有同卡時，`add` 沿用該筆指派，跨目的地的 `move` 亦沿用該筆指派並移除來源。單一請求中的目的地須互異。`release` 階段以發版操作推進，指派目的地可選部署或追蹤階段。提供 `releaseListId` 時，批次須對應所選線與驗收階段。正在正式發版的批次回 `409 release_publishing`。
- 授權依看板的 workspace 與 repo 可見性。PUT 須具管理員權限，PATCH 對所選來源及各目的地執行現有移卡策略。隱藏看板或其他看板的來源卡、批次或指派以 `404 not_found` 回應。格式與拓撲錯誤為 `400 invalid_request`。移除有指派的階段回 `409 stage_in_use`。過期修訂版回 `409` 與 `{"code":"revision_conflict","currentRevision":5}`。有效的無異動請求回傳當前版本。

## PostgreSQL 與執行交接

- `boards.lines_revision`、`boards.lines_config_revision` 保存當前版本。`deployment_line_configs(board_id, revision, topology, created_at)` 的 `topology` 為 JSONB `{lines,targets}`，依 `(board_id, revision)` 讀取當時的目標、拓撲與設定。
- `deployment_line_assignments(id, board_id, card_id, line_id, stage_id, release_list_id, position, legacy_list_id)` 每卡每目的地一筆。目的地由 `(board_id, line_id, stage_id, release_list_id)` 識別，`release_list_id` 可空。`legacy_list_id` 辨識同步至既有 DEV、SIT 或 release 列表的位置。相容的預設階段沿用既有移卡、排序及重算流程。一張卡可同時保留一個舊列表位置與額外的新指派。來源卡從 local 加入多個位置時，其中第一個與舊環境和上游映射相符的預設階段採舊列表位置。異動紀錄存於 `deployment_line_assignment_changes`。
- `deployment_line_release_batches(board_id, list_id, line_id, stage_id, release_stage_id)` 綁定既有 release 列表 UUID 與驗收／正式發版階段。舊批次和舊入口新增的批次採 `default/uat/release`。新看板和既有看板沿用原始列表、來源卡、排序、封存與部署證據。發版封存時，有其他活動指派的來源卡可繼續收取 push。
- `deployment_line_rebuild_intents(board_id, line_id, stage_id, release_list_id, target_id, config_revision, source_revision, first_changed_at, last_changed_at, ready_at)` 依目的地合併，`target_id` 與 `config_revision` 固定該筆意圖的目標映射與拓撲，`source_revision` 是產生該筆意圖的部署線修訂版。`ready_at` 套用看板防抖設定。移卡、來源分支 push 或確認刪除，在同一交易為受影響的部署目的地更新意圖，包含移空的目的地。執行端從該版設定取實體環境，以 `(board_id, environment)` 共用目標鎖，取得意圖時固定設定版、基底及排序後的卡片 SHA。`orchestration_runs.config_revision` 保存新建舊式 run 的設定版。升級前的 run 保留 `NULL`。
- 既有 `rebuild_intents` 與正式發版流程繼續服務預設看板。目標感知 worker 的接管及新式 run／部署資料由 DL3 使用上列契約。
