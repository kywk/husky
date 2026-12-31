# HA: service, data and machine channel contract

English | [繁體中文](../../api/service-ha.md)

[Requirements](../../requirements/service-ha.md) · [Flow diagrams](../../architecture/service-ha.md) (both in Traditional Chinese) · [Integrated plugin version](plugin-pipelines.md#how-the-integrated-version-differs)

The inventory is based on `59d1ed1`. HA02 to HA09 implemented everything marked as added here. For the evidence, see each batch’s record and the [integration handoff](../../tracking/handoff/HA-integration.md) (Traditional Chinese). For deployment settings, see the [deployment guide](../../../deploy/README.md#optional-high-availability-ha). Browser paths, permissions, machine messages and single-host defaults stay as they are.

## Existing events and identifiers

| Layer | Scope of deduplication and linking |
| --- | --- |
| Receiving | `POST /api/v1/hooks/gitlab/{connection}` checks the connection, project and 2 MiB limit. `gitlab_event_inbox` deduplicates by repository_id and event_id and stores only normalized data. A valid new event returns 204 after it is committed. Duplicates and events ignored by rule also return 204. 400, 401, 413 and 503 (temporarily not writable) are kept. |
| Observation | Uses the start time, overlapping queries and full catch-ups to verify evidence of success. Observation mode keeps shadow records, which are not replayed after it is turned on. Missing evidence waits for the next round. Conflicting ownership blocks dispatch. |
| Business events | `plugin_events` is unique by workspace_id, board_scope and event_key. The key uses the pipeline’s kind, instance, project, pipeline, source attempt and UTC finish time, or the deployment’s kind, board, source run, target and source attempt. The line and stage are verified, and several valid targets are kept. The workspace is locked, and the event with its plan, input, evidence and history is committed in one transaction. |
| Runs | The source `attemptId` identifies the original job. A plugin `runId` is `plugin_jobs.id` and the runner’s `Plan.AttemptID`. Claiming again only increments generation. A manual retry creates a new runId, and keeps the family, parentRunId and the complete fixed plan. |
| Queries | `GET /api/v1/boards/{boardId}/plugins/runs/{id}` and existing output downloads check ownership every time. Operations use Idempotency-Key, expectedRevision and reason. A receipt ID can never stand in for a runId. |

Added structured records link replicas by service role, replica, scope, source ID, event key digest, runId, machine ID, generation and result. Fields are filled with what is available at the time, and a poll can form its own entry. Authorized operators can query why work is queued, the oldest pending time, and how many nodes are out of contact or results unverified. Raw payloads, secrets, sessions and complete credentials are never logged.

Implementation: every call on the machine channel logs `plugin machine call` (role, replica, action, runId, generation, runner fingerprint prefix, status and ms; routine renewals are debug). With platform permission, `GET /api/v1/platform/plugins/queue` returns `items[]` (runId, workspaceId, boardId, queuedSince, generation, reason) and `summary` (queued, oldestQueuedAt, active, unknown, pendingReceipts, offlineNodes, drainingNodes).

## Machine channel

Uses POST under `/internal/v1/plugin-runner`. Only a registered, unique host identity verified by mTLS can operate. Every transaction locks and checks the run, identity, generation, state and expiry by the database clock. After completion, the only exception is replaying the same report with the original identity and generation.

| Operation | Intended semantics |
| --- | --- |
| `/claims` | Picks work by pool, platform, workspace binding, capacity and drain state, with a mutex and SKIP LOCKED. Each host has one plan at a time, and capacity limits how many steps run in parallel. Claiming moves to preparing, increments the generation and gives a 60-second lease. If the response is lost, no container starts. |
| `/attempts/{id}/started` | Sent only when preparation is done. A container starts only after running is committed and confirmed. A valid running attempt of the same generation can ask again for the confirmation, and the runner starts it only once. An expired lease, another identity or another generation is refused. |
| `/attempts/{id}/heartbeat` | Only a successful confirmation extends the deadline. The next section adds limited reconnection. If two reclaimers run at the same time, the state still changes once. The first two expiries in preparing can be claimed again after 15 and 60 seconds, and the third becomes failed. An expiry in running becomes unknown. |
| `/attempts/{id}/deliver` | Only a valid running attempt can send, under the existing receipts for family, step and action. It first takes the sole right to deliver. An existing successful receipt returns the earlier result. If a delivery was sent but its outcome is uncertain, the evidence is kept as unverified and nothing is resent automatically. X-Husky-Delivery-Id of regular outbound webhooks is managed separately. |
| `/attempts/{id}/complete` | The same report digest in the same generation can be replayed. Different content is refused. The result, outputs and receipts must agree, and a replay doesn’t count capacity twice. Nothing can be written after the right to run is lost. |

### Added: limited reconnection

The earlier machine server returned 409 for every backend error, and the client canceled after a single failed renewal. Now a brief disconnection, a timeout and an explicit temporary 503 are treated as temporary. Any other refusal, failed authentication, malformed message or stale generation stops at once. If the server can’t tell, it refuses. Never put a proxy that resends POST requests unconditionally in front of the machine endpoint.

- Using a local monotonic clock, count 60 seconds from **when the successful request was sent** and subtract a 10-second safety margin. Compare it with the returned expiresAt minus the margin, and use the earlier one. The first claim follows the same rule, and a response that has already expired is refused. If the clock is off by more than the deployment allows, the host must not take work.
- Renew every 15 seconds. After a temporary error, back off 1, 2 and 4 seconds, then at most 4 seconds. Each renewal request takes at most 5 seconds. All waits and requests stay within the last confirmed deadline. Renewals run one at a time, late responses are discarded, and a retry never extends the deadline by itself. The start confirmation and completion resend only identical content. This policy doesn’t apply to outbound deliveries.
- On lost contact, first pause new steps and deliveries. When the deadline passes or the server refuses, cancel the work, terminate local containers and clean up. If the cleanup can’t be confirmed, isolate the node. The server reclaims work by the database’s expiry time. Never revive an old plan by restarting the runner.
- Canceling queued or preparing work gives canceled, and canceling running work gives unknown. Unknown can only be confirmed as succeeded with evidence, or abandoned under a name as canceled. Only failed or timed_out runs that are not tests can be retried by hand. If the external effect is unclear, check it first. A retry still respects existing receipts.

## Added: HA mode and deployment conditions

1. `HUSKY_HA_ENABLED` is false by default. When it is on, the API has no embedded worker, and services share the database, identity and authorization settings, encryption material and plugin policy. Sessions stay in PostgreSQL. Each role’s readiness check covers the schema, database, settings and required mounts. A plugin outage must not take the regular API down. Being alive and being able to take work are separate, and a replica that leaves stops taking work first and waits for operations in progress.
2. Sign-in limits stay at 30 per source and 5 per normalized account in a rolling minute, with 429. They use the shared database time, lock both keys in a fixed order, and check and count atomically. Expired records are indexed and removed in batches. If this isn’t available, return 503 and never fall back to counters in the process. The TCP peer is used by default, and only trusted proxies can supply a sanitized source chain. Avoid storing account names in plain text.
3. `HUSKY_ARTIFACT_DIRECTORY` for regular artifacts points to the same POSIX storage. Operators create a unique marker in the root directory, which is compared with the expected value on startup, reads, writes and cleanup, and a cross-host write and read probe confirms visibility. Operations use a verified directory handle and never follow links outside it. Files are staged, verified by digest and published atomically on the same file system before the data can be queried. Cleanup is exclusive and rechecks retention. If the root is wrong or a file disappears without explanation, the record is kept as unverified. Plugin outputs stay in PostgreSQL, and the runner’s private scratch space and rebuildable caches are not shared.
4. Check the latest migration first, then add the fields needed for rate limits, deduplication and recovery. One replica owns migrations, the old version can still read the schema, and existing event keys don’t change. Keep HA off while versions are mixed. For the switch and the way back, see the [implementation plan](../../tracking/implementation-plan.md#ha-實作計畫) (Traditional Chinese).
