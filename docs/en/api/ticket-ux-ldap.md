# Tickets, interface and company LDAP API

English | [繁體中文](../../api/ticket-ux-ldap.md)

This contract covers `TW-AC01` to `TW-AC14` of the [product specification](../requirements/spec.md#tickets-interface-and-company-ldap-specification) and the [architecture](../../architecture/ticket-ux-ldap.md) (Traditional Chinese). For named authentication and sessions, see the [session contract](session.md).

## 1. PostgreSQL migration numbers

This phase uses `0034` to `0037`, after `0033_webhook_format.sql`:

| Number | File | Contents |
| --- | --- | --- |
| `0034` | `0034_workspace_tickets.sql` | Adds `ticket_url_template text NOT NULL DEFAULT ''` to `workspaces`, and `workspace_ticket_metadata(workspace_id, ticket_key, title, notes, external_source, external_synced_at, updated_by, updated_at)` with the primary key `(workspace_id, ticket_key)`. |
| `0035` | `0035_card_orphan_archive.sql` | Adds `archived_reason text NOT NULL DEFAULT ''` and `archived_by text NOT NULL DEFAULT ''` to `cards`, for archiving orphan cards by hand and tracing why. |
| `0036` | `0036_card_comment_edits.sql` | Adds `updated_at timestamptz`, `deleted_at timestamptz` and `deleted_by uuid REFERENCES users(id)` to `card_comments`. |
| `0037` | `0037_rollback_abandon.sql` | Allows `phase = 'abandoned'` in `release_rollbacks` and adds `abandoned_at timestamptz`, `abandoned_by text` and `abandoned_reason text`. The unique index for rollbacks in progress excludes `abandoned`. |

## 2. Workspace settings (external issue link template)

### `GET /api/v1/workspaces/{workspace}/settings`

```json
{
  "workspaceId": "ws-core",
  "ticketUrlTemplate": "https://jira.example.com/browse/{ticketKey}"
}
```

### `PUT /api/v1/workspaces/{workspace}/settings`

- Request: `{"ticketUrlTemplate": "https://jira.example.com/browse/{ticketKey}"}`. An empty string clears the template.
- Validation: a non-empty template must start with `http://` or `https://`, contain `{ticketKey}` and have at most 512 characters. Otherwise `400 {"code":"invalid_ticket_url_template"}`.
- Audit: records `workspace.settings_updated`.

## 3. Ticket metadata in a workspace

### `GET /api/v1/workspaces/{workspace}/tickets/{key}/metadata`

```json
{
  "workspaceId": "ws-core",
  "ticketKey": "COM-248",
  "title": "Redesign checkout with member points",
  "notes": "Release after the CRM field changes",
  "externalUrl": "https://jira.example.com/browse/COM-248",
  "updatedBy": "user-uuid",
  "updatedAt": "2026-12-12T03:30:00Z"
}
```

### `PUT /api/v1/workspaces/{workspace}/tickets/{key}/metadata`

- Request: `{"title": "Redesign checkout with member points", "notes": "Release after the CRM field changes"}`.
- Validation: `title` has at most 200 characters and `notes` at most 4000. An update refreshes the control center snapshot of the workspace.
- These existing responses now include `title` (`""` if empty) and `externalUrl` (`""` without a template):
  - `GET /api/v1/workspaces/{workspace}/overview` and `.../cells/{column}/tickets`
  - `GET /api/v1/workspaces/{workspace}/tickets` and `GET /api/v1/workspaces/{workspace}/tickets/{key}`
  - `GET /api/v1/boards/{board}` (`ticketTitle` and `externalUrl` of each card)
  - `GET /api/v1/boards/{board}/cards/{card}` (`card.title`, `card.notes`, `card.externalUrl`)
  - `GET /api/v1/releases/{release}/related-services`

## 4. Archive an orphan card

### `POST /api/v1/boards/{board}/cards/{card}/archive`

- Request:
```json
{
  "expectedRevision": 12,
  "reason": "The request was canceled and a developer deleted the remote branch"
}
```
- Rules:
  - `reason` is required, 1 to 500 characters, otherwise `400`.
  - `expectedRevision` is checked. If outdated, `409 {"code":"revision_conflict"}`.
  - Only a card with `branch_present = false` and `archived_at IS NULL` can be archived. If the remote branch still exists, `409 {"code":"branch_still_present"}`.
  - In one transaction, the card is archived, its active release line assignments are removed, the board revision increments and the audit event `card.orphan_archived` is recorded.
- Response: `200` with the new board revision and the result.

## 5. Recalculate ticket keys

### `POST /api/v1/boards/{board}/cards/reextract-ticket-keys`

- Request:
```json
{
  "dryRun": false
}
```
- Rules:
  - Extracts `ticket_key` again from the `branch_ref` of every **unarchived** card on the board, using the current `ticket_key_pattern`.
  - `dryRun: true` writes nothing and returns the cards that would change (`cardId`, `branchRef`, `oldTicketKey`, `newTicketKey`).
  - `dryRun: false` updates the changed cards in one transaction, refreshes the workspace overview snapshot and records the audit event `board.ticket_keys_reextracted` with the number of changes.
  - Archived cards and `release_archives` snapshots don’t change.

## 6. Edit and delete card comments

### `PATCH /api/v1/boards/{board}/cards/{card}/comments/{comment}`

- Request: `{"body": "Updated handover notes"}` (1 to 4000 characters).
- Rules: only the original author (`author_id`) can edit. Others get `403 {"code":"forbidden"}`, and a deleted comment returns `404`. Success updates `body` and `updated_at` and returns the comment.

### `DELETE /api/v1/boards/{board}/cards/{card}/comments/{comment}`

- Rules: only the original author (`author_id`) can delete. Others get `403 {"code":"forbidden"}`. The comment is soft-deleted (`deleted_at` and `deleted_by`) and lists leave it out. Returns `204 No Content`.

## 7. Abandon a rollback with an unknown result

### `POST /api/v1/rollbacks/{rollback}/abandon`

- Request:
```json
{
  "reason": "Confirmed by hand that production is unaffected. Releasing the lock for the next batch"
}
```
- Rules:
  - `reason` is required, 1 to 500 characters, otherwise `400`.
  - Only `phase = 'unknown'` can be abandoned. Other states return `409 {"code":"rollback_not_abandonable"}`.
  - In one transaction, `phase` becomes `'abandoned'`, the person and reason are recorded, the board’s rollback lock is released and the audit event `rollback.abandoned` is recorded. `main` and the evidence of the current version don’t change.
- Response: `200` with the updated rollback.

## 8. Audit events and `husky-config check`

- **Added audit actions**:
  - `workspace.settings_updated`
  - `card.orphan_archived`
  - `board.ticket_keys_reextracted`
  - `rollback.abandoned`
- **Added to `husky-config check`**:
  - With `HUSKY_AUTH_MODE=ldap`, it checks `HUSKY_PUBLIC_BASE_URL`, `HUSKY_LDAP_URL` (`ldaps://` or `HUSKY_LDAP_STARTTLS=true` is required), `HUSKY_LDAP_BASE_DN`, who may sign in (`REQUIRED_GROUP_DN` or `ALLOW_ANY_USER=true`), and that the `HUSKY_LDAP_BIND_PASSWORD_FILE` exists with the right mode. It also tests the TLS handshake with the LDAP server and the service account bind. It never prints the password.
