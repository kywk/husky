# Hardening and release governance contract

English | [繁體中文](../../api/governance.md)

This page covers the settings, endpoints and fields added or changed in the HD phase. All are implemented, and the code defines current behavior. For what still needs live validation, see the [integration handoff](../../tracking/handoff/HD-integration.md). For behavior, see the [product specification](../requirements/spec.md#hardening-and-release-governance-specification), and for mechanisms, the [architecture](../../architecture/hardening-and-governance.md). Both the handoff and the architecture are in Traditional Chinese. The common format follows the [API overview](../../api/README.md): the `/api/v1` prefix, errors as `{code,message?}`, and `currentRevision` on conflicts.

## Startup settings

| Variable | Used by | When not set | Task |
| --- | --- | --- | --- |
| `HUSKY_ALLOWED_SECRET_REFS` | api, worker | Refuses all `env:` credential and webhook references. A list of environment variable names separated by commas. | HD01 |
| `HUSKY_GITLAB_ALLOWED_HOSTS` | api, worker | Refuses all GitLab connections. A list of `host[:port]` separated by commas. Without a port, only 80 and 443 match. | HD01 |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` | api | The LDAP group that may sign in. Set this, or explicitly turn on the next setting. | [TW](session.md) |
| `HUSKY_LDAP_ALLOW_ANY_USER` | api | Off. When on, every account that authenticates against the directory is admitted. | [TW](session.md) |
| `HUSKY_EMBEDDED_WORKER` | api | Off. Start `worker` separately. | HD06 |
| `HUSKY_METRICS_ADDR` | api, worker | No management port. | HD06 |
| `HUSKY_GIT_CACHE_DIR` | worker (and a worker embedded in the API) | No cache. Must be an absolute path to a private directory (0700) owned by the service account. It is created if missing. Startup fails if it doesn’t qualify. | HD07 |
| `HUSKY_RELEASE_WORKERS` | worker | `4`. | HD08 |
| `HUSKY_RELEASE_STEP_TIMEOUT` | worker | `3m`. The lease is always one minute longer than the timeout. | HD08 |
| `HUSKY_REQUIRE_SECOND_APPROVER` | api, worker | `false`. `true` enforces the rule on every board. | HD11 |
| `HUSKY_ROLLBACK_ENABLED` | api, worker | `false`. Set it to `true` only after the HD00 platform conditions are confirmed. While it is off, creating a rollback returns 409 `rollback_disabled`. | HD14 |

These names are reserved and refused even if allowlisted: `HUSKY_DATABASE_URL`, `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`, `HUSKY_DEV_ADMIN_TOKEN`, and the variables that `HUSKY_RUNNER_TOKEN_REFS` points to.

`husky-config check` reads the database and current settings, lists the reference names and GitLab hosts in use, and says whether each is allowlisted. If any is missing, it exits with a non-zero code. It prints names only, never values.

## Management port

`HUSKY_METRICS_ADDR` (for example `127.0.0.1:9090`) opens a separate listener without authentication. Expose it only to your monitoring network. The public API port doesn’t serve `/metrics`, and its `GET /healthz` is unchanged. Startup fails if the address can’t be used. If the api and worker share a host, give them different ports.

| Path | Response |
| --- | --- |
| `GET /healthz` | 200 `{"status":"ok"}`. On 503, `code` is `database_unavailable` or `worker_stalled` (with `staleJobs`). Only processes that run background work check heartbeats. |
| `GET /metrics` | Prometheus text format. |

| Metric | Labels | Meaning |
| --- | --- | --- |
| `husky_worker_loop_healthy`, `husky_worker_loop_last_completion_age_seconds`, `husky_worker_loop_errors_total` | `job` | Only on processes that run background work. When a job has several loops, the one that has gone longest without finishing counts. |
| `husky_queue_due_jobs`, `husky_queue_oldest_due_age_seconds` | `queue`: `gitlab_scan`, `gitlab_events`, `deployment_schedule`, `deployment_runs`, `release`, `webhook_deliveries` | Work that is due and has no valid lease. |
| `husky_release_jobs`, `husky_release_jobs_paused` | `phase` | Release jobs in each phase. Paused jobs have stopped and wait for a person. |
| `husky_webhook_deliveries` | `state`: `pending`, `sending`, `retrying`, `failed` | Delivery backlog. |
| `husky_gitlab_request_errors_total` | `kind`: `transport`, `auth`, `rate_limited`, `server` | Each process counts its own API calls. Git commands are not included. |
| `husky_metrics_database_up` | — | `0` means that this scrape has no database metrics. |

Queue, release and delivery metrics are read from the shared database, so every process reports the same values. Aggregate them with `max`, not `sum`.

## Error codes

| HTTP | code | When |
| --- | --- | --- |
| 400 | `secret_ref_not_allowed` | The reference is not allowlisted, or its name is reserved |
| 400 | `gitlab_host_not_allowed` | The GitLab host is not allowlisted |
| 409 | `second_approver_required` | There is no valid approval by someone other than the releaser |
| 409 | `second_approver_forced` | Someone tries to turn off the board’s switch while the deployment enforces the two-person rule |
| 409 | `release_frozen` | A freeze is in effect. `details` has `freezeId,endsAt,reason` |
| 409 | `rollback_disabled` | Rollback isn’t enabled for the deployment |
| 409 | `rollback_in_progress` | The board has an unfinished rollback |
| 409 | `rollback_acknowledgement_required` | A rollback hold has not been acknowledged. `details` has `holdId` |
| 409 | `approval_predates_rollback` | The approval is older than the rollback hold |
| 409 | `publish_not_abandonable` | The release job is not in a state that can be abandoned |
| 409 | `rollback_version_unavailable` | The archive doesn’t qualify for a rollback |
| 409 | `rollback_target_busy` | The production target has a dispatch that is running or unverified |
| 409 | `rollback_not_retryable` | The rollback is not the most recent failure |

## Board governance policy and audit

| Request | Response |
| --- | --- |
| `GET /boards/{b}/governance` | `{boardId,revision,requireSecondApprover,secondApproverForced,activeFreeze?,rollbackHold?}` |
| `PUT /boards/{b}/governance` `{expectedRevision,requireSecondApprover}` | 200 with the same data. 409 `revision_conflict` if outdated |
| `GET /boards/{b}/governance/events?cursor=&limit=25` | `{items:[{id,at,actorId,actorName,action,subjectId,detail}],nextCursor?}`, newest first |

Two-person rule (HD11):

- Anyone who can read the board can `GET`. `PUT` needs board management rights. `activeFreeze` is the freeze in effect now (see [Release freezes](#release-freezes)) and is omitted if there is none. For `rollbackHold`, see [Rollbacks](#rollbacks).
- `requireSecondApprover` is the board’s switch, and `secondApproverForced` is `HUSKY_REQUIRE_SECOND_APPROVER`. The rule applies if either is true. Sending `false` while it is forced returns 409 `second_approver_forced`. An unchanged value doesn’t increment `revision` or record an event.
- The API checks releases and resumed jobs. A resumed job uses the stricter of the current policy and the policy at release time. The worker uses the snapshot fixed in the job.
- If a release has no `approvalId` and the rule applies, the latest approval by someone else is preferred.
- `policy` is omitted on release jobs and archives created before the upgrade.

Audit events (HD10):

- Anyone who can read the board can query them. `limit` is 1 to 100. An invalid value returns 400 `invalid_limit`, and an invalid cursor `invalid_cursor`.
- The response has the board’s events and those of its workspace. Workspace events also have `workspaceWide:true`.
- `gitlab.*` events are returned only to board administrators.
- `actorName` is the display name at the time of writing, and an empty string for an identity without a name. The reason a person entered is in `detail.reason`.

| action | subjectId | detail |
| --- | --- | --- |
| `release.approved` | Approval ID | `releaseKey,releaseListId,approvalId,runId,sha,artifactId` |
| `release.publish_requested` | Release job ID | Same |
| `release.publish_resumed` | Release job ID | Same, plus `previousCode` |
| `release.publish_abandoned` | Release job ID | Same, plus `previousCode,mainSha,reason` |
| `release.priority_updated` | List ID | `releaseKey,releaseListId,priority` |
| `policy.updated` | Board ID | `requireSecondApprover,revision` |
| `freeze.created`, `freeze.cancelled` | Freeze ID | `startsAt,endsAt,reason` (for a cancellation, `reason` is why it was canceled) |
| `gitlab.connection_saved` | Connection ID | `baseUrl,groupIdentifier,includeSubgroups,skipTlsVerify,authentication,tokenReplaced,credentialRef,webhookSecretRef,revision` |
| `gitlab.board_connected` | Board ID | `baseUrl,projectPath,credentialRef,webhookSecretRef` (only when the connection was entered by hand) |

## Release freezes

| Request | Description |
| --- | --- |
| `GET /workspaces/{w}/freezes` | Current and future freezes. `includePast=true` includes past ones |
| `POST /workspaces/{w}/freezes` `{boardId?,startsAt,endsAt,reason}` | Without `boardId`, the freeze covers the whole workspace. `endsAt` must be later than `startsAt` and now. 201 |
| `POST /workspaces/{w}/freezes/{id}/cancel` `{reason}` | Cancels and keeps the record. 200. If it has ended or was canceled, 409 `freeze_not_cancellable` |

- The list is `{items:[Freeze]}`, earliest start first. With `includePast=true` it is newest first, up to 200 items. `Freeze` is `{id,boardId?,startsAt,endsAt,reason,createdBy,createdAt,cancelledAt?,cancelledBy?,cancelReason?}`.
- Anyone who can read the workspace can query. The list has only workspace-wide freezes and those of boards the person can see. Creating and canceling need workspace management rights and, for one board, access to that board.
- `reason` is required, up to 500 characters. Times are RFC 3339.
- A freeze includes its start and excludes its end. It blocks only new release jobs, not resumed ones. If freezes overlap, `activeFreeze` and `release_frozen` use the one that ends last.

## Releases

`POST /releases/{listId}/publish` has new optional fields. Without a freeze, hold or two-person rule, existing calls behave as before.

```json
{"runId":"…","artifactId":"…","approvalId":"…",
 "rollbackAcknowledgement":{"holdId":"…","note":"This batch includes the fix in PAY-130"},
 "freezeOverride":{"reason":"Payments fail in production"}}
```

- `freezeOverride` works only for hotfix batches. Others return `release_frozen`. `reason` must have 1 to 500 characters after trimming, otherwise 400. An override enforces the two-person rule (`second_approver_required`), also when the job is resumed. Outside a freeze the field is ignored.
- `policy.freezeOverride` is `{freezeId,reason}`, and the `release.publish_requested` event also has `freezeId,reason`.
- Release and archive responses add `policy:{secondApproverRequired,freezeOverride?,rollbackAcknowledgement?}`.

| Request | Description |
| --- | --- |
| `POST /publishes/{id}/abandon` `{reason}` | 200 `PublishJob` with `status:"abandoned"` |
| `PUT /releases/{listId}/priority` `{expectedRevision,priority:"normal"\|"hotfix"}` | Compares the board revision. A batch that is archived or being released returns 409 |

Batch priority (HD16):

- Needs the same permission as a release. 200 returns the board, in the format of `GET /boards/{b}`.
- 409: `release_archived`, `release_publishing` (there is an unfinished release job) or `revision_conflict`. An unchanged value doesn’t increment the revision or record an event.
- It changes only the queue order and whether a freeze can be overridden. The list revision stays the same, and existing candidates and approvals stay valid.
- `lists[]` of the board and `releaseBatches[]` of the release lines have `priority:"hotfix"` for hotfix batches. Regular batches omit it.

Abandon a production deployment (HD13):

- Needs the same permission as a release. `reason` is required, 1 to 500 characters after trimming, otherwise 400.
- Only a job in `main_applied` that waits for a person to resume it. `PublishJob` marks it with `abandonable:true`. A job that is deploying, has an unknown result, is archiving or is finished returns 409 `publish_not_abandonable`.
- `code` and `reason` keep the last failure. The reason for abandoning goes to the audit event. No archive is created, the list can be built again, and the worker removes the temporary branch.
- Sending `publish` again with the same `runId` and `artifactId` returns the original job with `status:"abandoned"`.

## Rollbacks

| Request | Response |
| --- | --- |
| `GET /boards/{b}/rollback-versions?cursor=` | `{enabled,current?,targets:[{targetEnvironment,current?}],items:[{archiveId,releaseKey,sha,artifactId,publishedAt,publishedBy,targetEnvironment}],nextCursor?}` |
| `POST /boards/{b}/rollbacks` `{archiveId,reason,dataCompatibilityAcknowledged:true,abandonPublishId?}` | 202 `Rollback`. `abandonPublishId` abandons a stuck release in the same transaction |
| `GET /boards/{b}/rollbacks/{id}` | `Rollback` |
| `GET /boards/{b}/rollbacks?cursor=` | `{items:[Rollback],nextCursor?}`, newest first, 25 per page |
| `POST /boards/{b}/rollbacks/{id}/retry` | 202. Only for `failed` |

```json
{"id":"…","boardId":"…","archiveId":"…","releaseKey":"…","targetEnvironment":"production","sha":"…","artifactId":"sha256:…",
 "status":"queued|preparing|deploying|succeeded|failed","code":"","reason":"","pipeline":{"id":"","url":""},
 "requestedBy":"…","requestedAt":"…","requestReason":"…","retryable":false}
```

CI gets the variables of the existing deployment contract plus `HUSKY_DEPLOY_INTENT=rollback`. The job deploys the existing artifact in `HUSKY_ARTIFACT_ID` and doesn’t build again.

- Queries need read access to the board. Creating and retrying need the same permission as a release, and return 409 `rollback_disabled` while rollback is off. Queries work either way, and `enabled` tells the interface which.
- `reason` must have 1 to 500 characters after trimming, and `dataCompatibilityAcknowledged` must be `true`, otherwise 400. An invalid cursor returns 400 `invalid_cursor`.
- `current` is `{targetEnvironment,releaseKey,sha,artifactId,deployedAt}`. It is omitted if the production version can’t be confirmed, and the last successful version is then also in `items`. The top-level `current` appears only when the board has exactly one production target.
- Creation checks, in order: `rollback_in_progress`, `abandonPublishId` (`publish_not_abandonable`), `release_publishing`, `rollback_version_unavailable` and `rollback_target_busy`. Freezes and the two-person rule are not checked.
- `retryable:true` only for `failed` with no later release or rollback. Otherwise a retry returns 409 `rollback_not_retryable`. A retry keeps the ID and increments the operation ID.
- `code`: `production_ref_pending`, `production_ref_changed`, `rollback_target_busy`, `production_lookup_pending`, `production_dispatch_rejected`, `production_failed`, `production_evidence_mismatch` or `rollback_disabled`. An item in progress has the reason it is waiting.
- Rollback holds are per production target. `rollbackHold` in `GET /boards/{b}/governance` is the latest, and `rollbackHolds` lists them all: `{id,rollbackId,archiveId,releaseKey,targetEnvironment,sha,artifactId,rollbackStatus,requestReason,createdAt}`.
- A release during a hold must include `rollbackAcknowledgement` (`note` of 1 to 500 characters). Use the `details.holdId` of the 409 response as `holdId`. If the same person approves the same candidate again, the time of the existing approval is updated.
- Audit events `release.rollback_requested` and `release.rollback_retried`: `subjectId` is the rollback ID, and `detail` has `releaseKey,archiveId,sha,artifactId,targetEnvironment,reason`.
- When the switch is turned off, rollbacks not yet dispatched become `failed`. Those already dispatched are still checked.
- Notifications use `deploy_succeeded` and `deploy_failed`, with `intent:"rollback"` in the payload.

## Related services

`GET /releases/{listId}/related-services` returns `{items:[{ticketKey,boardId,boardName,highestEnvironment?,state:"deployed"|"not_deployed"|"unknown"}]}`, with only the boards the caller can see.

- It looks up other services in the workspace by the ticket keys of the batch. The board itself is not listed. No items returns an empty array. If `listId` doesn’t exist or its board can’t be read, the response is 404.
- `deployed`: `highestEnvironment` is `DEV`, `SIT`, `UAT` or `PROD`, or the name of an environment without a role, which ranks below every role. `not_deployed`: only in local. `unknown`: the records can’t confirm the current position.
- If a service still has active cards, only those count. Otherwise an archive with production evidence counts as `PROD`.
- The frontend shows a notice for anything other than `UAT` and `PROD`. This API doesn’t affect approvals or releases.

## Outbound endpoints

Endpoints have `format:"husky"|"slack"|"teams"`, `husky` by default. Omit it in an update to keep the value. Formats other than `husky` use `urlRef:"ref:NAME"` instead of `url`. The file is in `HUSKY_WEBHOOK_SIGNING_KEY_DIR`, and responses don’t contain the URL. The destination host must still be in `HUSKY_WEBHOOK_ALLOWED_HOSTS`.

- Chat formats don’t accept `url` or `signingKeyRef`, and are sent without a signature. Responses omit `url` and `urlRef`. In an update, an omitted or blank `urlRef` keeps the value.
- A reference must point to a regular file in the secrets directory that contains a full HTTPS URL. Surrounding whitespace is ignored. It is verified when you save an enabled endpoint or change the reference, and read again on every delivery, so you can rotate the URL by replacing the file.
- The message is made from the stored event: result, service name, target environment, version, time and run number, in Chinese. `intent:"rollback"` is shown as a rollback. `slack` sends `{text}`, and `teams` sends an Adaptive Card (Workflows webhook).
- Delivery error codes add `url_ref_unavailable`, which can be retried.

## Migration numbers

Numbers are reserved in advance to avoid conflicts in parallel work.

| Number | Contents | Task |
| --- | --- | --- |
| `0027_governance_events.sql` | Audit events | HD10 |
| `0028_board_policy.sql` | Board governance policy | HD11 |
| `0029_release_freezes.sql` | Release freezes | HD12 |
| `0030_publish_abandon.sql` | The `abandoned` phase with its constraints and indexes | HD13 |
| `0031_rollbacks.sql` | Rollback jobs and holds | HD14 |
| `0032_release_priority.sql` | Batch priority and the queue view | HD16 |
| `0033_webhook_format.sql` | Endpoint format and URL reference | HD18 |

The program applies files it hasn’t run yet in name order. If work is merged out of order, the later one must not depend on objects that don’t exist yet.
