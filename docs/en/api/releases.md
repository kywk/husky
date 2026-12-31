# UAT, production release and archive API

English | [繁體中文](../../api/releases.md)

All paths start with `/api/v1`. `{releaseListId}` is the `id` of a release list in the board response. Release commands need [global management rights](session.md), and release and archive queries use the visibility of the board.

On a custom line, create a batch with `POST /boards/{boardId}/releases` and send `releaseKey`, `lineId`, `stageId`, `releaseStageId` and the release line `expectedRevision`. `stageId` is an acceptance stage of the same line that comes before the release stage. The response is the usual Board, and configured batches have `releaseScope`. On the default line, `releaseKey` alone is enough.

| Method and path | Request | Response |
| --- | --- | --- |
| `POST /releases/{releaseListId}/approvals` | `{"runId":"…","artifactId":"…"}` | `201` with the approval. Accepts only a run and artifact confirmed in UAT. |
| `POST /releases/{releaseListId}/publish` | `{"runId":"…","artifactId":"…","approvalId":"…"}` | `202` with the release job. Without `approvalId`, it uses the latest approval of that candidate and artifact. |
| `GET /releases/{releaseListId}/candidates` | | `boardId`, `releaseListId`, `batch` and the `candidates` that match the batch’s current contents. `current` appears when evidence on the acceptance target matches a candidate. |
| `GET /publishes/{id}` | | `200` with the release job. Use the `id` from the release response. |
| `GET /boards/{boardId}/archives` | | All archived snapshots of the board. |
| `GET /boards/{boardId}/archives/page` | Optional `limit` and `cursor` | Archive summaries in `items`, and `nextCursor` if there is another page. |
| `GET /boards/{boardId}/archives/{archiveId}` | | One snapshot in the same format as the full list. |

An approval has `id`, `boardId`, `releaseListId`, `releaseKey`, `runId`, `sha`, `artifactId`, `actorId` and `approvedAt`. Earlier approvals stay when UAT moves to another version. A release compares the list contents, base and approval evidence of the same release.

An approval of a configured batch also has `batch`, which stores the line, acceptance and release stage IDs, settings revision, acceptance target and optional production target. The production deployment uses the same candidate and artifact, and the target fixed in the release job. `approval.batch` in the archive keeps the settings of the time of approval.

A new approval stores the target and CI snapshot in `targetConfigs.verification` and the optional `targetConfigs.production`. A default batch also uses the production target bound to its release stage. If the stage has none, the board’s production environment mapping applies. The effective settings of both targets are compared when the release job is created and again before the fast-forward. If they change incompatibly before the fast-forward, a request returns `409 candidate_changed`, and a scheduled job becomes `revalidation_required`. After the fast-forward, checks and resumed work use the original approval and snapshot, and the archive stores that approval.

A release job has `id`, `boardId`, `releaseListId`, `runId`, `artifactId`, `approvalId`, `status`, `requestedBy` and `requestedAt`. While waiting or after a failure it can have `code` and `reason`. `mainSha` appears after the fast-forward, `pipeline` when the production pipeline is found and `archiveId` after archiving.

| Status | Next step |
| --- | --- |
| `queued`, `publishing` | Poll the job. While an external result is unverified, the worker keeps checking with the same operation ID. |
| `retryable` | Fix the problem in `reason`, then send the original `runId` and `artifactId` again for the same release. |
| `revalidation_required` | Check what changed with `code`. `main_changed` means that the base moved, and `candidate_changed` that the list contents or release settings changed. Deploy a new candidate to UAT and approve again. |
| `succeeded` | Use `archiveId` to open the release in the board’s archive. |

If GitLab clearly refuses to create the production pipeline, the job returns to `retryable` with `code` `production_dispatch_rejected`. Sending it again keeps the approval, the fast-forwarded SHA and the artifact, and adds an attempt to the same job. `publishing` with `production_lookup_pending` means that the original operation is still being checked and the target stays reserved. Sending it again then only returns the existing job.

On `409`, act on the error code. `uat_not_current`: the candidate and artifact can’t be confirmed in the current UAT. `approval_required`: no matching approval was found. `candidate_changed`: the candidate is outdated. `release_publishing`: the repo already has another release job. `release_archived`: the list is archived. Changes found only after a job is scheduled are reported in the job’s status. Sending a finished release again for the same candidate returns the same job and archive ID.

An archive stores `cards` in the build order of the approval, with `baseSha`, `candidateSha`, `mainSha`, `artifactId`, `approval`, `publishedBy`, `publishedAt`, `uatDeployment`, and `productionDeployment` when a production deployment is configured. The top-level `pipeline` and `deploymentId` point to the production evidence, or to the UAT evidence in a repo that only fast-forwards.

## Page through archives

A summary has `id`, `releaseKey`, `runId` and `publishedAt`, newest first. Items published at the same time are ordered by ascending `id`. `limit` defaults to 25 and can be 1 to 100. Pass `nextCursor` unchanged as `cursor` in the next request for the same board. No data returns `{"items":[]}`, and the last page has no `nextCursor`.

To expand or open one archive, query the full snapshot by the `archiveId` from a summary or ticket link. The details keep the fields of the time it was archived. All three queries use the board’s visibility. An invalid `limit` or `cursor` returns `400 invalid_limit` or `400 invalid_cursor`. A snapshot that doesn’t exist, belongs to another board or is on a board that isn’t visible returns `404 not_found`.
