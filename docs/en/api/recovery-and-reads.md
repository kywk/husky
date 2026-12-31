# Release recovery and read contracts

English | [繁體中文](../../api/recovery-and-reads.md)

This page records the integrated interfaces for release recovery and reads. Paths omit `/api/v1`. For the progress of contract and live GitLab validation, see the [FR9 handoff](../../tracking/handoff/FR9.md) (Traditional Chinese).

| Interface | Input and success response | Errors and compatibility |
| --- | --- | --- |
| Production releases and retries | Uses the same release job, approval and queries. If GitLab clearly did not accept the request, the job returns to `retryable` with code `production_dispatch_rejected`. While unverified, it stays `publishing` with code `production_lookup_pending`. | Sending it again while unverified returns the original job. Clients can show the instructions in `reason` (Chinese) or translate them with `reasonCode`. |
| GET /boards/{id}/sync | Returns lastScanAt, lastSuccessfulScanAt, scanError and eventError. All are optional. | Without a success time, show that there has been no success yet. Distinguish a failed request from an empty state that was read successfully. |
| GET /boards/{id}/archives/page | limit defaults to 25, from 1 to 100. cursor is optional. Returns items and an optional nextCursor. Each item has id, releaseKey, runId and publishedAt, ordered by publishedAt descending, then id ascending. The cursor is bound to the board and the last item’s sort key. The server reads limit+1 to know whether there is a next page. | No data returns empty items. An invalid cursor or a limit out of range returns 400. The original GET /boards/{id}/archives still returns the full array. |
| GET /boards/{id}/archives/{archiveId} | Returns one snapshot in the same format as the full list, including the optional fields of older snapshots. | If it doesn’t exist, belongs to another board or the board isn’t visible, the response is `404 not_found`. |
| Success branch conflict | Saving or applying returns HTTP 400 with code success_branch_overlap, message and details. details has targetId, branch, otherTargetId and otherBranch. | Uses the existing error envelope, and other validation errors are unchanged. message is a complete Chinese sentence, and params carries its values for translation. |
| GET /workspaces/{id}/tickets/{key} | Returns active and archived data of the visible boards, with the existing JSON fields and order. | An invisible ticket and an unknown ticket both return `200` with `[]`. |
| GET /workspaces/{id}/gitlab/projects, POST /workspaces/{id}/boards | Project search uses `revision`, `search` and `cursor`. To connect a board through the workspace connection, send `workspaceGitLab.projectId` and `workspaceGitLab.revision`. | Before it creates a board, the server checks again that the project is visible and in the group. A project outside the scope returns `400 invalid_request`, and an outdated connection revision returns `409 workspace_gitlab_changed`. Neither creates a board. |

This is the response for the last page of archives.

```json
{"items":[{"id":"a047eb41-147b-416c-a110-4f3819ab4736","releaseKey":"20261205","runId":"8e1bccda-42ae-40cb-a785-967c8bd4c86c","publishedAt":"2026-12-05T08:00:00Z"}]}
```
