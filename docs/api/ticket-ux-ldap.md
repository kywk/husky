# 工單增強、介面精進與企業 LDAP API 契約

[English](../en/api/ticket-ux-ldap.md) | 繁體中文

本契約對應[產品規格](../requirements/spec.md#工單增強介面精進與企業-ldap-規格) `TW-AC01`～`TW-AC14` 與[架構](../architecture/ticket-ux-ldap.md)。具名認證與工作階段端點見[工作階段契約](session.md)。

## 1. PostgreSQL Migration 佔號

本波依序使用 `0034`～`0037`（接續 `0033_webhook_format.sql`）：

| 編號 | 檔名 | 內容摘要 |
| --- | --- | --- |
| `0034` | `0034_workspace_tickets.sql` | `workspaces` 新增 `ticket_url_template text NOT NULL DEFAULT ''`；新增 `workspace_ticket_metadata(workspace_id, ticket_key, title, notes, external_source, external_synced_at, updated_by, updated_at)`，主鍵 `(workspace_id, ticket_key)`。 |
| `0035` | `0035_card_orphan_archive.sql` | `cards` 新增 `archived_reason text NOT NULL DEFAULT ''`、`archived_by text NOT NULL DEFAULT ''`，支援手動封存缺失分支孤兒卡與追溯原因。 |
| `0036` | `0036_card_comment_edits.sql` | `card_comments` 新增 `updated_at timestamptz`、`deleted_at timestamptz`、`deleted_by uuid REFERENCES users(id)`。 |
| `0037` | `0037_rollback_abandon.sql` | `release_rollbacks` 允許 `phase = 'abandoned'`，新增 `abandoned_at timestamptz`、`abandoned_by text`、`abandoned_reason text`；調整「進行中退版唯一索引」排除 `abandoned`。 |

## 2. 工作區設定（外部議題連結範本）

### `GET /api/v1/workspaces/{workspace}/settings`

```json
{
  "workspaceId": "ws-core",
  "ticketUrlTemplate": "https://jira.example.com/browse/{ticketKey}"
}
```

### `PUT /api/v1/workspaces/{workspace}/settings`

- 請求：`{"ticketUrlTemplate": "https://jira.example.com/browse/{ticketKey}"}`（傳空字串代表清除範本）。
- 驗證：非空時必須以 `http://` 或 `https://` 開頭、須包含 `{ticketKey}` 佔位符、長度不超過 512 字元；違規回 `400 {"code":"invalid_ticket_url_template"}`。
- 稽核：寫入 `workspace.settings_updated`。

## 3. 工作區主單中繼資料

### `GET /api/v1/workspaces/{workspace}/tickets/{key}/metadata`

```json
{
  "workspaceId": "ws-core",
  "ticketKey": "COM-248",
  "title": "會員點數結帳改版",
  "notes": "需配合 CRM 欄位異動順序上線",
  "externalUrl": "https://jira.example.com/browse/COM-248",
  "updatedBy": "user-uuid",
  "updatedAt": "2026-12-12T03:30:00Z"
}
```

### `PUT /api/v1/workspaces/{workspace}/tickets/{key}/metadata`

- 請求：`{"title": "會員點數結帳改版", "notes": "需配合 CRM 欄位異動順序上線"}`。
- 驗證：`title` 最長 200 字元、`notes` 最長 4000 字元；更新後觸發工作區控制中心快照刷新。
- 讀取投影擴充：以下既有回應自動帶入 `title`（空值為 `""`）與 `externalUrl`（未設範本時為 `""`）：
  - `GET /api/v1/workspaces/{workspace}/overview` 與 `.../cells/{column}/tickets`
  - `GET /api/v1/workspaces/{workspace}/tickets` 與 `GET /api/v1/workspaces/{workspace}/tickets/{key}`
  - `GET /api/v1/boards/{board}`（每張卡片 `ticketTitle`、`externalUrl`）
  - `GET /api/v1/boards/{board}/cards/{card}`（`card.title`、`card.notes`、`card.externalUrl`）
  - `GET /api/v1/releases/{release}/related-services`

## 4. 孤兒卡手動封存

### `POST /api/v1/boards/{board}/cards/{card}/archive`

- 請求：
```json
{
  "expectedRevision": 12,
  "reason": "需求取消，遠端分支已由開發者刪除"
}
```
- 規則：
  - 須填寫 `reason`（1～500 字元），否則回 `400`。
  - 檢查 `expectedRevision`，修訂版過期回 `409 {"code":"revision_conflict"}`。
  - 僅允許 `branch_present = false` 且 `archived_at IS NULL` 的卡片執行；若遠端分支仍存在回 `409 {"code":"branch_still_present"}`。
  - 同一交易內將卡片設為已封存、移除其部署線活動指派、遞增看板修訂版，並記錄稽核事件 `card.orphan_archived`。
- 回應：`200`，回傳更新後的看板修訂版與封存結果。

## 5. 單號規則回溯重算

### `POST /api/v1/boards/{board}/cards/reextract-ticket-keys`

- 請求：
```json
{
  "dryRun": false
}
```
- 規則：
  - 依看板目前的 `ticket_key_pattern` 重新對該看板所有**未封存**活動卡片的 `branch_ref` 擷取 `ticket_key`。
  - `dryRun: true` 時不寫入資料庫，回傳預計變更的卡片清單（`cardId`、`branchRef`、`oldTicketKey`、`newTicketKey`）。
  - `dryRun: false` 時於單一交易更新有變動的卡片、刷新工作區總覽快照，並寫入稽核事件 `board.ticket_keys_reextracted`（記錄變更筆數）。
  - 不更動已封存卡片與 `release_archives` 快照。

## 6. 卡片留言編輯與刪除

### `PATCH /api/v1/boards/{board}/cards/{card}/comments/{comment}`

- 請求：`{"body": "更新後的交接說明"}`（1～4000 字元）。
- 規則：僅留言原 `author_id` 本人可編輯，他人呼叫回 `403 {"code":"forbidden"}`；已刪除留言回 `404`。成功更新 `body` 與 `updated_at` 並回傳更新後留言物件。

### `DELETE /api/v1/boards/{board}/cards/{card}/comments/{comment}`

- 規則：僅留言原 `author_id` 本人可刪除，他人呼叫回 `403 {"code":"forbidden"}`。軟刪除（寫入 `deleted_at`、`deleted_by`），清單查詢預設排除已刪除留言；回 `204 No Content`。

## 7. 未知狀態退版手動放棄

### `POST /api/v1/rollbacks/{rollback}/abandon`

- 請求：
```json
{
  "reason": "已人工確認正式環境未受影響，解除退版鎖定以進行新批次發版"
}
```
- 規則：
  - 須填寫 `reason`（1～500 字元），否則回 `400`。
  - 僅 `phase = 'unknown'` 允許放棄；其他狀態回 `409 {"code":"rollback_not_abandonable"}`。
  - 同一交易更新 `phase = 'abandoned'`、記錄操作者與原因、釋放看板退版鎖定，並寫入稽核事件 `rollback.abandoned`。不改動 `main` 與現行版本證據。
- 回應：`200`，回傳更新後的退版紀錄。

## 8. 稽核事件與 `husky-config check` 擴充

- **新增稽核動作**：
  - `workspace.settings_updated`
  - `card.orphan_archived`
  - `board.ticket_keys_reextracted`
  - `rollback.abandoned`
- **`husky-config check` 擴充**：
  - 當 `HUSKY_AUTH_MODE=ldap` 時，靜態檢查 `HUSKY_PUBLIC_BASE_URL`、`HUSKY_LDAP_URL`（強制 `ldaps://` 或 `HUSKY_LDAP_STARTTLS=true`）、`HUSKY_LDAP_BASE_DN`、准入設定（`REQUIRED_GROUP_DN` 或 `ALLOW_ANY_USER=true`）、`HUSKY_LDAP_BIND_PASSWORD_FILE` 檔案存在與權限，並測試至 LDAP 伺服器的 TLS 握手與服務帳號 Bind（絕不輸出密碼）。
