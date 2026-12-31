# PL: plugin API, YAML and data contract

English | [繁體中文](../../api/plugin-pipelines.md)

This is the target contract for v1. Before you integrate, read [how the integrated version differs](#how-the-integrated-version-differs). See also the [requirements](../../requirements/plugin-pipelines.md) and [execution semantics](../../architecture/plugin-pipelines.md) (both in Traditional Chinese). It builds on [sessions](session.md), [release lines](deployment-lines.md) and [release line runs](deployment-line-runtime.md), and doesn’t change the responses of existing runs, outbound webhooks or artifact endpoints.

## Paths and concurrency

In the table, W is `/api/v1/workspaces/{workspaceId}/plugins`, B is `/api/v1/boards/{boardId}/plugins` and P is `/api/v1/platform/plugins`. B finds its workspace from the authorized board, and full ownership is checked for every subresource. Reads and changes return 200, creation returns 201, and asynchronous commands return 202 with an operationId and where to look it up. Times are RFC 3339 UTC, identifiers are opaque strings and digests have an algorithm prefix. Lists use items, nextCursor and limit (25 by default, 100 at most), ordered by time and ID descending. A cursor is bound to its scope and filters.

| Resource | Method and path | Input and behavior |
| --- | --- | --- |
| Capabilities | GET W/capabilities, B/capabilities | Returns visible actions, roles and reasons for limits. Each command still checks permission |
| Grants | GET, PUT W/grants | Workspace administrators manage what members can do on given boards. No one can widen their own rights. The platform assigns the first administrator |
| Components | GET W/templates, POST W/templates, GET W/templates/{id}/versions | Search by name, category and state. Creation returns templateId, draftId and revision |
| Drafts | GET, PUT W/drafts/{id}; POST validate, test and publish under the same path | yaml and expectedRevision. Validation returns the schema, field errors and execution needs. A test returns testRunId, and publishing returns a fixed versionId |
| Versions | GET W/versions/{id}, GET W/versions/{id}/references, POST W/versions/{id}/disable | Lists visible references by board, line and stage. People without access see only permitted totals. Disabling needs a reason |
| Images | GET, POST W/images; GET W/images/{id}; POST W/images/{id}/approve | A registry image uses reference and pullCredentialId. A local image is uploaded as multipart with a file and name. After isolated verification, returns the digest, platform, size, state and references |
| Credentials | GET, POST W/credentials; PUT W/credentials/{id}; POST revoke under the same path | alias, secretRef, versionIds, destinations and actions. Secrets are write-only. Reads return a mask, state and rotation time |
| Runners | GET W/runners, PUT W/runner-bindings; GET, POST P/runners; POST P/runners/{id}/drain | The platform registers and drains runners. A workspace chooses an approved pool, capacity and concurrency limit, and sees heartbeats and compatibility |
| Defaults | GET, PUT B/defaults/{versionId} | Stores only overrides of open fields. Removing a key restores the default. Returns the affected instances |
| Flows | GET B/flows; GET, PUT B/flows/{lineId}/{stageId} | The list reads all summaries in one batch. Details include effective values and where they come from. PUT stores the complete settings and enabled atomically. Disabling keeps history |
| Checks | POST B/flows/{lineId}/{stageId}/validate, and test under the same path | Validates or test-runs unsaved content in isolation, without creating a live version |
| Runs | POST B/flows/{lineId}/{stageId}/runs | A manual run gives sourceRunId, attemptId, expectedRevision and reason. The ownership of the original evidence is checked |
| History | GET B/runs, B/runs/{id}, B/runs/{id}/logs | Filter by lineId, stageId, sourceRunId, status and kind. Details include groups, attempts, checks, sources and allowed operations. Logs are read incrementally with an after cursor |
| Commands | POST B/runs/{id}/retry, cancel, reconcile | Each belongs to the run in its path and takes expectedRevision and reason. Reconciling accepts only a confirmation with evidence, or abandonment under a name. A retry returns parentRunId and a new runId |
| Files | GET B/runs/{id}/outputs/{outputId}/download, PUT lock beside it | A download checks permission and digest. A lock takes locked and reason. W/images/{id}/lock works the same way |
| Capacity | GET W/usage, P/usage; GET, PUT W/retention | Bytes, reservations, categories, limits, workspace time zone, days to keep and versions to keep |
| Cleanup | POST W/cleanup/preview, W/cleanup/execute; GET W/cleanup/{id} | previewId is valid for 10 minutes. Returns included, excluded and reclaimableBytes. Execution is bound to the preview and policy version |
| Operations | GET W/operations/{id}, W/audit, W/tests/{id} | Asynchronous progress, filtered audit records and isolated test results. Never readable from another workspace |

Updates and state commands check expectedRevision, which is 0 for the first write. Commands with side effects, such as runs, publishing, imports, enabling, disabling and cleanup, require Idempotency-Key. It is unique by subject, resource, action and key. The same content returns the original result, and different content returns 409. Every replay checks the permission of that moment. Saving a flow also sends topologyRevision and defaultsRevision. If any of them is outdated, the whole save is refused and the client keeps its draft.

## Template example and form

The fields keep the meaning they had in the prototype. The real format uses named parameters, structured commands, explicit capabilities and an output schema. The inline JSON and array positions of the prototype were only a demonstration, and no real data was migrated.

```yaml
apiVersion: husky/v1
kind: Plugin
metadata:
  name: vulnerability-scan
  displayName: Vulnerability scan
  category: security
  version: "1.4.0"
runtime:
  imageId: img-scan
  command: ["/app/scan"]
  args: ["--level", "${parameters.severity}"]
  timeoutSeconds: 600
  cpuMillis: 1000
  memoryMiB: 512
  scratchMiB: 256
inputs:
  source: required
  artifacts: optional
  upstream: []
parameters:
  threshold:
    label: Suggested passing score
    type: integer
    default: 80
    min: 0
    max: 100
    overridable: true
  severity:
    label: Scan level
    type: select
    choices: [critical, high, medium]
    default: high
    overridable: true
completion:
  successExitCodes: [0]
  resultFile: result.json
  check: {metric: score, operator: gte, parameter: threshold}
outputs:
  - {name: report, path: scan.json, mediaType: application/json, required: true}
connections: []
```

- The YAML must be a single document with known fields, unique keys and safe scalars. Custom tags, aliases, cycles and anything over the limits are refused. metadata.name is unique in the workspace, and version is a semantic version that can’t be reused. Publishing resolves imageId to an approved, fixed digest. A workspace can’t supply arbitrary Docker flags.
- Types are string, integer, boolean and select. The server generates the form schema and checks types, ranges, choices, locks and required fields again. Commands run as argv. Only a whole parameter token is replaced, by a single argument, and nothing is joined into a shell command. Unbound capabilities, values over the platform limits, arbitrary paths and missing declarations are refused.
- source and artifacts are required, optional or none. An upstream item defines name, mediaType and required. `/husky/source`, `/husky/artifacts` and `/husky/upstream/{name}` are read-only. `/husky/output` and `/husky/tmp` are private to each instance. Relative paths start from output. connections lists only actions and aliases. Publishing checks their authorization, and credentials are bound to each version separately.
- Without a check, omit resultFile and check. The result then depends only on the exit code and required outputs. With a check, the exit code, result and outputs are verified first, then Husky evaluates the threshold. For example, `{"score":72,"summary":"Update the packages","reports":["report"]}` gives succeeded / advisory. A missing number, an unknown report or invalid JSON gives invalid_result. The frontend escapes text, and reports are downloaded as attachments.

## Stage flow example

```json
{
  "expectedRevision": 3,
  "topologyRevision": 8,
  "defaultsRevision": 2,
  "enabled": true,
  "trigger": "deployment.succeeded",
  "source": {"mode": "sha"},
  "artifacts": {"job": "package", "paths": ["app.jar"]},
  "groups": [
    {"id":"g1","steps":[
      {"id":"scan","versionId":"scan-14","enabled":true,"overrides":{"threshold":85},"onError":"continue"},
      {"id":"docs","versionId":"docs-21","enabled":true,"overrides":{},"onError":"continue"}
    ]},
    {"id":"g2","steps":[
      {"id":"mail","versionId":"mail-12","enabled":true,"overrides":{},"onError":"stop","bindings":[
        {"input":"attachment","stepId":"scan","output":"report"}
      ]}
    ]}
  ]
}
```

trigger can be deployment.succeeded, deployment.failed, pipeline.succeeded, pipeline.failed, pipeline.finished or manual. source.mode can be sha, prepared (which also needs an approved scriptVersionId) or none. Enabling needs at least one valid instance. Step IDs are unique in a flow. Groups wait for each other in array order, and a binding must refer to an earlier group with a compatible type. The response has the revision, each field’s effectiveValue and origin, reference errors and allowed operations. This is part of a run summary.

```json
{"id":"pr-1248","boardId":"cms","lineId":"normal","stageId":"sit","targetId":"sit-a","sourceRunId":"812","attemptId":"2","pipelineId":"3816","flowRevision":4,"kind":"automatic","execution":"succeeded","check":"advisory","steps":[{"id":"scan","execution":"succeeded","check":"advisory","score":72,"threshold":85}]}
```

## Failures and the machine contract

| HTTP | Stable error codes | Handling |
| --- | --- | --- |
| 400 / 422 | invalid_yaml, invalid_binding, locked_parameter, ambiguous_stage, source_mismatch | Returns field and reason. Nothing takes effect partially |
| 401 / 403 / 404 | unauthenticated, forbidden, not_found | Not signed in, no permission for the action, and resources that aren’t visible are kept apart |
| 409 | revision_conflict, idempotency_conflict, version_disabled, result_unknown, stale_lease, preview_expired | Includes the visible current revision or the check to perform |
| 410 / 413 | input_expired, output_expired, size_limit | An expired object keeps its digest. Oversized objects are refused |
| 429 / 503 | quota_exceeded, dispatch_paused, runner_unavailable | The original CI is not affected. The reason is stated. If there is temporarily no slot, work can queue |

The machine side has its own prefix, `/internal/v1/plugin-runner`, and doesn’t accept user sessions or the identity used for CI uploads. The platform registers a runner once. It uses a revocable identity and mutual TLS. POST /claims takes poolId, platform and capacity, and returns 204 if there is no work. Otherwise it returns attemptId, leaseGeneration, expiresAt, a fixed manifest and short-lived access to objects. POST heartbeat, started, logs, outputs and complete under /attempts/{id} renew the lease, report the start, upload masked logs in sequence, submit file digests and finish. Each call checks the machine, generation and ownership. Objects are verified before the attempt ends, platform time decides expiry, and a repeated report never queues the next group twice.

## Storage and ownership

| Logical set | Main indexes and constraints |
| --- | --- |
| grants, runner_pools, credentials, images, templates, versions | Composite foreign keys of workspace and resource. Names and versions are unique. Secrets never enter a snapshot |
| board_defaults, flow_revisions, bindings | Effective ranges for a board, line and stage don’t overlap. revision only increases. Deletion leaves a tombstone |
| events, cursors, snapshots, runs | Source event keys, pairs of event and binding, and manual request keys are unique. History is ordered by board, created_at and id descending |
| steps, attempts, receipts | Pairs of run and instance are unique, attempt numbers and lease generations only increase, and action keys are unique. Claimed by pool, state and available_at |
| objects, leases, pins, usage, cleanup_jobs, audit | workspace, digest, owner and category. Reference counts can’t be negative. Indexed by expiry and lease. Audit is queried by subject and time |

Tables start with plugin_. Deleting the original stage must not cascade to plugin history, and history must not block the deletion. Schema changes are added migrations that keep the existing API compatible. Large files and logs go to object storage in parts, and the database keeps digests and links.

## How the integrated version differs

The sections above are the target contract. For the integrated version, `internal/plugins` and `web/src/plugins/api.ts` are authoritative. For the deployment switches, see the [deployment guide](../../../deploy/README.md#optional-follow-up-flows-for-workspaces).

- `GET /capabilities` of W and B decides which entry points appear. `PUT W/grants` takes subject, role and an optional boardId, and revokes with revoke=true. The platform assigns a manager, developer covers the workspace, and reader and operator can be limited to a board. Management and flow editing are granted separately.
- Changes send Idempotency-Key, and POST requires it. Changing an existing document sends expectedRevision, and new revisions start at 0. Flows also send topologyRevision and defaultsRevision. Errors return code, and a revision conflict is 409. Tests and dispatches return 202 with testRunId or runId. Look them up at W/tests/{id} or B/runs/{id}. Cleanup finishes synchronously and returns id. Run history has 50 items per page, audit has the latest 100, and other lists return items.
- P/runners registers name, fingerprint, platform, poolId and capacity. The fingerprint and pool must be approved in advance. A drained runner can be registered again. P/usage returns items for each workspace. A workspace is bound with PUT W/runner-bindings, which takes poolId, capacity, concurrency and expectedRevision.
- An image is a single Docker save file, or a reference with a fixed digest. CPU is 10 to 4000 millicores, memory 16 to 4096 MiB and scratch space 2 to 1024 MiB. Files are stored in PostgreSQL as bytea. One step can output up to 64 MiB, and JSON on the machine channel can be up to 256 MiB. Logs contain only a structured result summary.
- The machine channel is separate from the browser API, under `/internal/v1/plugin-runner`. Events are read by polling. The outbound proxy sends only the workspace, family, run, step and version IDs, plus the approved alias and action. Containers have no access to outside networks.
