# Husky v1 API

English | [繁體中文](README.zh-TW.md)

[Control center screens and data sources](../en/api/control-center.md) · [Tickets and LDAP](../en/api/ticket-ux-ldap.md) · [Plugin API and YAML](../en/api/plugin-pipelines.md) · [High availability and the machine channel](../en/api/service-ha.md)

Paths start with `/api/v1`. IDs and Git refs are strings, refs use their full names, revisions are positive integers and times follow RFC 3339.

[Build summary and history](../en/api/run-queries.md) · [UAT, production releases and archives](../en/api/releases.md) · [Release line settings and assignments](../en/api/deployment-lines.md) · [Deployment templates](../en/api/deployment-templates.md) · [Hardening and release governance](../en/api/governance.md)

| Request | HTTP | JSON example |
| --- | --- | --- |
| `GET /api/v1/session` | 200 / 401 | [Named session contract](../en/api/session.md) · [Sign-in response](session.json) |
| `GET /api/v1/boards/payments` | 200 | [UAT deploying](board-uat-deploying.json) · [UAT unverified](board-uat-unknown.json) |
| `POST /api/v1/boards/payments/releases` | 201 | Send `{"releaseKey":"20261219"}`. Returns the updated Board |
| `GET /api/v1/boards/payments/runs/summary` | 200 | The latest build of each active legacy list, with the steps that match its cards. |
| `GET /api/v1/boards/payments/runs/history` | 200 | Build summaries for legacy lists and configured release lines, paged by cursor. |
| `GET /api/v1/boards/payments/runs` | 200 | Kept for compatibility. Returns the full Run array of legacy builds, ordered by time. |
| `GET /api/v1/runs/2` | 200 | [Merge conflict on the second card](run-conflict.json) |
| `PATCH /api/v1/boards/payments/cards/card-pay-124` | 409 | [Move request](move-card.json) · [Revision conflict response](revision-conflict.json) |
| `GET /api/v1/workspaces/commerce/tickets/PAY-123` | 200 | Array of ticket summary rows |
| `GET /api/v1/boards/payments/archives` | 200 | Array of archived snapshots, latest release first |

## Workspace GitLab

- `GET /api/v1/workspaces/{id}/gitlab` returns the workspace’s connection. Initially `revision` is 0 and `baseUrl` is empty. The response shows the authentication method and references. The access token can only be written.
- `PUT /api/v1/workspaces/{id}/gitlab` saves the settings, for example `{"expectedRevision":0,"baseUrl":"https://gitlab.example","groupIdentifier":"team/platform","includeSubgroups":true,"authentication":"environment","credentialRef":"env:GITLAB_TOKEN","webhookSecretRef":"env:GITLAB_HOOK"}`. The method can also be `none` (public access) or `token`, which takes `accessToken`. Omit `accessToken` to keep the token already stored for the same instance. The response has the new `revision`.
- When you save workspace settings or connect a board by hand, the GitLab host and the `env:` references must be on the deployment’s allowlists. Otherwise the API returns 400 `gitlab_host_not_allowed` or `secret_ref_not_allowed` and saves nothing. Listing projects checks them again. See [startup settings](../en/api/governance.md#startup-settings).
- `skipTlsVerify` defaults to `false` for HTTPS GitLab connections. `true` skips certificate and host name verification for that connection. If you update the same URL without this field, its value is kept.
- `GET /api/v1/workspaces/{id}/gitlab/projects?revision=1` returns `items` and an optional `nextCursor`. You can pass `search`, and `cursor` for the next page. A project’s `id` is a string, and `registered` means that it is already connected. `boardId` appears only when the board belongs to the current workspace.
- `GET /api/v1/workspaces/{id}/boards` returns summaries of the visible boards in the workspace.
- `POST /api/v1/workspaces/{id}/boards` with `{"name":"Payments","workspaceGitLab":{"projectId":"123","revision":1}}` creates a board on the workspace connection. The older manual `gitlab` format still works. An outdated revision returns 409 `workspace_gitlab_changed`, and a project that is already connected returns 409 `repository_already_registered`.
- When you connect a repo, `settings.ticketBranchPatterns` sets one or more globs and `topology` sets custom release lines and GitLab environments. GET on the board settings returns all patterns, and PATCH with an array replaces the whole set. The compatible `ticketBranchPattern` reads and writes the first one. See [topology and templates for a new repo](../en/api/deployment-templates.md#connect-a-new-repo).

## Boards and moving cards

- `GET /api/v1/boards/{id}`, `GET /api/v1/boards/{id}/lines` and `GET /api/v1/boards/{id}/runs/summary` return a weak `ETag`. Send it back in `If-None-Match` to get 304 without a body when nothing has changed. Authorization is checked every time. Responses still have `Cache-Control: no-store`, so the client keeps the tag and content itself.
- With `Accept-Encoding: gzip`, JSON and text responses of 1 KiB or more are compressed. File downloads are sent as they are.
- `lists` is ordered local, dev, sit, release, and each list’s `cards` are in display order. Only release lists have `releaseKey`. A repo is identified by `provider`, `instance` and `projectId`. `path` is for display.
- `revision` is the optimistic lock for the board’s lists and card positions. `lists[].revision` is the version of a list’s build contents. It also increases when a source SHA changes or a branch appears or disappears. A move updates the revisions of the affected lists and the intent to rebuild in one transaction.
- `beforeCardId` names the card that should follow in the destination list. A move takes the card out of its old position first, then looks up the neighbor. Without a position, the card goes to the end. Success returns HTTP 200 with the updated board. On `revision_conflict`, read the board again.
- A new release is added after the existing lists. Its `releaseKey` must be usable as a single segment of a Git ref path. Reusing a registered key on the same board returns HTTP 409 `release_exists`.
- The server finds the workspace of a board or run from the resource itself and authorizes by its own policy. Named sign-in currently uses the global management policy, while workspace and repo still limit what a query returns. See the [session contract](../en/api/session.md).

## Builds and deployments

- A run fixes its input with `snapshot.listRevision`, `baseSha`, the upstream’s successful deployment and the ordered card SHAs. A release starts from the base. SIT and DEV may omit `upstream` only when the upstream is confirmed never to have been deployed. On a conflict the run is `blocked`, the step lists `conflictFiles` and later steps stay `pending`. An empty `deployments` means that no deployment has been attempted.
- `environments` is keyed by DEV, SIT and UAT. The two board examples describe the same deployment of B. While it is deploying, A stays `current` and B is `active`. When the result of B is unverified, `current` is `null`, `lastSuccessful` still points to A, and B and the queue are kept. After a confirmed rollback, `current` can point to an older version than `lastSuccessful`.
- `queue` lists the lists waiting to build and their revisions, in schedule order. `readyAt` is the earliest time a build can be scheduled. The upstream and the target environment can still hold it back. Empty collections are always the JSON array `[]`.
- A deployment attempt stores `operationId`. Recovery first looks up the external operation by this ID, and updates the successful record only after it has checked the SHA, environment and artifact. When a run is `ref_sync_pending`, the evidence of success is already stored and a retry only writes the fixed ref. An older report must pass the ordering check before it can change the current version.

- `POST /api/v1/boards/{id}/environments/{env}/reconcile` asks for an immediate check of the environment. `env` is `DEV`, `SIT` or `UAT`, and there is no body. It returns 202. The worker does the check and never dispatches again. Other environment names return 400.

## Upload CI artifacts

A deployment job uploads a file with `PUT /api/v1/internal/deployments/{operationId}/artifacts/{uploadId}?path=<relative path>`. This doesn’t use a browser session. `uploadId` is a UUID that the job generates and reuses when it sends the file again.

| Item | Rule |
| --- | --- |
| Headers | `Authorization: Bearer <GitLab ID token>`, `Content-Type: application/octet-stream`, `X-Artifact-SHA256` (64 lowercase hex digits) and `Content-Length` |
| Identity | The project, ref, SHA, environment and pipeline in the ID token must match the deployment, and the job must be the target’s deployment job |
| Path | Must be identical to one entry of the target’s `ci.artifactPaths`. Absolute paths, `..`, backslashes and control characters are refused |
| Success | 201 the first time, 200 when the same `uploadId` and content are sent again. Returns the file record |

| Error | Meaning and what to do |
| --- | --- |
| 409 `artifact_operation_pending` | The deployment has no registered pipeline yet. Retry after `Retry-After` |
| 409 `artifact_content_conflict` | Different content was already received |
| 413 `artifact_too_large`, 422 `artifact_checksum_mismatch` | The file exceeds `HUSKY_ARTIFACT_MAX_BYTES`, or its length or digest doesn’t match |
| 503 `artifact_storage_unavailable`, `artifact_platform_unavailable` | Storage or GitLab is temporarily unavailable. Retry |

Users list files with `GET /api/v1/boards/{id}/runs/{runId}/artifacts` (optional `targetId`, `limit` and `cursor`) and download them from `…/artifacts/{artifactId}/download`. Authorization is checked on every download. An expired file returns 410 `artifact_expired`.

## Codes for interface text

Fixed Chinese sentences also carry a code and parameters so that other languages can translate them. The Chinese fields, HTTP status and existing codes stay the same. The new fields appear only when they have a value.

| Where | Existing fields | Added fields |
| --- | --- | --- |
| Error responses | `code`, `message`, `details` | `reason` (a more specific code for the sentence than `code`), `params` |
| Builds, deployment attempts, releases, rollbacks and failure summaries | `reason` | `reasonCode`, `reasonParams` |
| Why an environment is waiting | `waitingReason` | `waitingReasonCode`, `waitingReasonParams` |
| Fixed target names in the cross-service overview | `name` | `nameCode` |

- Values in `params` are always strings, and contain only what the Chinese sentence already says.
- For an error, look up `reason` first, then `code`, then show `message`. Sign-in and permission errors have only `code`.
- Data stored before the upgrade and text from external systems have no code. Show the original text.
- For all codes, see [server-codes.json](../../web/tests/contracts/server-codes.json). Chat notifications, the CLI and logs have no codes.

## Ticket summaries and archives

- A ticket summary has one row for each readable repo and branch. Each row has `boardId`, `repository`, `branchRef` and `archives` (`id`, `releaseKey`). With an active card it also has `cardId` and `listKind`, plus `releaseKey` for a release card. The latest run that includes the card can supply `runId`, `runStatus`, `stepStatus`, `failedStep`, `deploymentStatus`, `pipeline` and `reason`. Branches that exist only in archives are listed too.
- `assignments` lists every assignment by release line and stage, with `id`, `lineId`, `lineName`, `stageId` and `stageName`, plus the target and batch when they are set. `latestRun` has the assignment’s latest build, merge steps, failure reason and pipeline. `current` has the evidence on the target that is confirmed to belong to this assignment: `runId`, the ticket’s `cardSha`, the candidate `sha`, the immutable `artifactId`, and the deployment and pipeline IDs. When the state is unverified or the target has moved on, `lastConfirmed` still has this assignment’s own last confirmed record.
- The archive array returns the immutable snapshot of each release: `id`, `releaseKey`, `runId`, the ordered `cards`, `baseSha`, `candidateSha`, `mainSha`, `artifactId`, `approval`, `publishedBy`, `publishedAt` and any deployment evidence that can be found.
- When nothing readable matches, the response is `[]`. Summaries and direct lookups both follow the workspace and repo permissions that the server resolves.

### Observe A/B routing

If a deployment job can read the applied routing back from the traffic controller, it can add the optional `routing` to the verified `husky-deployment.json`. This example says that the controller reported a configured weight of 12.5% for the slot at deployment time. Keep the controller’s receipt or configuration version for later investigation.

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

Husky checks the deployment target, candidate SHA, pipeline time range and weight (0 to 10000 basis points). If they are valid, the deployment evidence includes `routing.controller`, `receiptId`, `observedAt` and `weightBps`. The source is the artifact of that GitLab job, and the CI integration is responsible for reading the data back from the controller. The value describes the routing settings at the observation time. For later changes and actual request volume, ask the controller or your monitoring system.

For release recovery reason codes, archive paging and details, settings errors and workspace queries, see [release recovery and read contracts](../en/api/recovery-and-reads.md).
