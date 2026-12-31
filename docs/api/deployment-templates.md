# Workspace 部署樣板與 repo 分支

[English](../en/api/deployment-templates.md) | 繁體中文

## 管理樣板

| 方法與路徑 | 成功回應 |
| --- | --- |
| `GET /api/v1/workspaces/{workspaceId}/deployment-templates` | `200`，包含 `defaultTemplateId`（可為 `null`）與 `templates`（每份樣板的最新版） |
| `POST /api/v1/workspaces/{workspaceId}/deployment-templates` | `201`，建立並回傳版本 `1`。第一份樣板成為接入預設 |
| `PUT /api/v1/workspaces/{workspaceId}/deployment-templates/{templateId}` | `200`，以 `expectedVersion` 檢查最新版，再儲存完整設定。內容相同時回傳原版本 |
| `GET /api/v1/workspaces/{workspaceId}/deployment-templates/{templateId}/versions` | `200`，回傳該樣板由新到舊的完整版本陣列 |
| `PUT /api/v1/workspaces/{workspaceId}/deployment-templates/default` | `204`，用 `{"templateId":"<UUID>"}` 指定接入預設，使用 `{"templateId":null}` 清除 |

建立與更新使用同一份完整設定。更新另外填入目前的 `expectedVersion`。回應在相同欄位外包含 `workspaceId`、`templateId`、`version`、`createdAt` 與 `createdBy`。已保留的版本可供查閱及套用。每次儲存新版只會更新樣板。

```json
{
  "name": "內測部署",
  "baseBranch": "integration",
  "ticketBranchPatterns": ["ticket/*", "hotfix/*"],
  "lines": [{
    "id": "internal",
    "name": "內測",
    "stages": [{"id": "staging", "name": "Staging", "kind": "deploy", "targetId": "staging"}]
  }],
  "targets": [{"id": "staging", "name": "Staging", "environment": "staging", "successBranch": "deploy/staging"}]
}
```

部署線與目標使用[部署線設定契約](deployment-lines.md)。`environment` 是 GitLab 實體環境，`name` 是顯示名稱。`successBranch` 可填合法的 Git 短分支名，空值使用該目標的預設成功分支。正式發版目標沿用核准流程。`baseBranch` 是組版基底短分支名。`ticketBranchPatterns` 至少須有一筆 Go `path.Match` glob，符合任一筆即可。單筆欄位 `ticketBranchPattern` 仍可用於舊版請求，讀取時回傳第一筆。寫入會拒絕無效拓撲、無效分支名稱及和任一工單規則衝突的成功部署分支。

## 接入新 repo

`POST /api/v1/workspaces/{workspaceId}/boards` 會從同一工作區的接入預設複製最新版，在建立看板的同一筆交易中保存獨立設定與樣板版本來源。如果沒有接入預設，使用 Husky 內建設定。請求可用 `skipWorkspaceTemplate: true` 直接採用內建設定。明確傳入的 `settings.baseBranch` 或 `settings.ticketBranchPatterns` 優先於樣板預設，合併後的設定須通過分支驗證。接入可傳入 `topology` 物件，包含 `lines` 與 `targets`。Husky 會在同一筆交易建立自訂部署線與環境，並使用請求提供的接入設定。接入的 GitLab 憑證參照、工單編號擷取規則及排程設定維持原有的請求契約。

## 套用既有看板

`GET /api/v1/boards/{boardId}/deployment-template` 回傳 `boardId`、目前的部署線 `revision` 與 `configRevision`，以及存在時的 `source`。`source` 包含最後一次套用的 `templateId`、`name`、`version`、`configRevision`、`appliedBy` 與 `appliedAt`。各 repo 後續可獨立修改設定，樣板來源繼續保留供追溯。

`POST /api/v1/boards/{boardId}/deployment-template` 傳入 `{"templateId":"<UUID>","version":1,"expectedRevision":4}`，成功回傳 `200` 與上述資訊。套用會在同一個交易更新部署線、實體目標、成功部署分支、基底分支及工單分支比對規則，再保存指定版本的來源。`expectedRevision` 使用部署線修訂，來源可為此端點或 `GET /api/v1/boards/{boardId}/lines`。修訂可能因工單指派、設定或分支規則變更而增加。

樣板讀寫、版本歷史、預設選擇與既有看板套用皆需工作區管理權。套用及個別修改看板的部署線或接入設定另需 repo 可見權。`GET /api/v1/workspaces` 以相同政策回傳 `canManageDeploymentTemplates`，供畫面顯示「部署樣板」入口。具名模式的成員及已啟用的開發管理員具備全域權限。使用限制策略時，樣板管理仍要求 `workspace_memberships.role = 'admin'`，舊 membership 的初始值為 `member`。

錯誤回應沿用 `401 unauthenticated`、`403 forbidden` 及 `404 not_found`。跨工作區的樣板識別碼與版本回 `404`。無效設定回 `400 invalid_request`。過期的樣板寫入回 `409` 與 `{"code":"version_conflict","currentVersion":2}`，過期的看板套用回 `409` 與 `{"code":"revision_conflict","currentRevision":5}`。若移除或變更仍有活動指派或發版批次的階段，回 `409 stage_in_use`。


## 成功部署分支

工作區樣板與 repo 的 `targets` 均可使用下列欄位。repo 的 `PUT /api/v1/boards/{boardID}/lines` 隨完整拓撲儲存，清空或省略 `successBranch` 即使用預設值。

```json
{"id":"staging","name":"Staging","environment":"staging/internal","successBranch":"deploy/staging"}
```

分支須為 Git 短分支名，避開 `main`、repo 基底、工單規則與已追蹤工單，以及 `preview`、`husky`、`refs` 命名空間。不同目標須使用互不重疊的路徑，例如 `deploy` 與 `deploy/staging` 會相撞。與執行中快照衝突的設定以及正式發版目標自訂分支會回 `400 invalid_request`。

run 的 `successRef` 為建立當時固定的完整 ref。預設 DEV、SIT 與 UAT 批次沿用 `husky/dev`、`husky/sit` 與 `husky/release/<批次>`，其餘新式目標的預設是 `husky/targets/<targetId>`。核對部署成功後，worker 用 Git CAS 寫入原部署 SHA。`ref_sync_pending` 可依 run ID 重試，既有部署紀錄及其 ref 會保留。當前自訂分支與曾固定到 run 的自訂分支均排除於工單 webhook 和巡檢。
