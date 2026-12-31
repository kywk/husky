# Release line runs API (DL3 and DL4)

English | [繁體中文](../../api/deployment-line-runtime.md)

Paths start with `/api/v1/boards/{boardID}/deployment-lines`. Reads use the access rights of the board and repo, and writes need [global management rights](session.md). An ID from another board returns `404`. A conflict of settings revision or run state returns `409`. `expectedRevision` is the `revision` in the DL1 response.

The build history in the interface uses the [paged API](run-queries.md). `GET /runs` on this page returns the full array with the original filters.

| Method | Path | Response |
| --- | --- | --- |
| GET | `/runs?lineId=&stageId=&targetId=&releaseListId=&cardId=` | `Run[]`, newest first. Every filter is optional |
| GET | `/runs/{runID}` | `Run` |
| GET | `/targets/{targetID}/runtime` | `TargetRuntime`. All lines on the same target share one result |
| POST | `/candidates/{candidateID}/deployments` | `202` with `{"runs":[…]}`. Send `{"expectedRevision":4,"targetIds":["uat-internal","qa-internal"]}` |
| POST | `/runs/{runID}/retry` | `202`. Retries the target of that run |

`Run` keeps the existing fields and adds `lineId`, `stageId`, `targetId`, `targetEnvironment`, `configurationRevision`, `candidateId` and `artifactId`. One run belongs to one target, and `deployments` records each operation in the order it was attempted. `snapshot.upstream` fixes the successful version that the build used. `candidateId` is the ID of the original build run, and stays the same when the candidate goes to other targets. `artifactId` appears after a verified success, and retries and further dispatches use the same fixed ID. `lineId` and `stageId` say where the candidate came from, and `targetId` says where this dispatch goes. A dispatch can be `queued`, `merging`, `deploying`, `awaiting_reconciliation`, `ref_sync_pending`, `succeeded`, `blocked`, `failed` or `superseded`. See the [existing fields](../../api/README.md#builds-and-deployments).

`TargetRuntime` has `targetId`, `targetEnvironment`, `state`, `current`, `active`, `latest` and `queue`. `current` is optional. When present, it has `runId`, `candidateId`, `sha`, `artifactId`, `pipeline`, `deploymentId`, `deployedAt` and the source `lineId` and `stageId`. `active` summarizes the run of the current operation, `latest` summarizes the most recent run, and `queue` lists waiting runs by priority. `current` is replaced only after a success is verified.

A dispatch to several targets checks the settings revision, the targets and the candidate’s successful deployment evidence in one transaction. Each pair of candidate and target gets one dispatch run, and sending the same target again returns the existing run. A dispatch that is confirmed to have failed is retried with its own run ID, which adds an attempt with the same candidate and artifact. Retrying a dispatch with no definite result wakes the check instead. Production release targets go through the approval, fast-forward and archive flow.

## CI settings snapshot

For new builds and candidate dispatches, `Run.targetConfig` stores `targetId`, `environment`, `successRef`, `configurationRevision` and the effective `ci`. The original candidate and each later destination have their own settings revision. Runs created before migration 0024 may lack this field and use the older deployment protocol. After a production deployment is archived, `current.archiveId` of its target links to that archive.

When Husky triggers a GitLab pipeline, it passes the same JSON in `HUSKY_TARGET_CONFIG`. If a deployment job is named, it also passes `HUSKY_DEPLOYMENT_JOB` so that CI `rules` can select it. The job can read its paths from `ci.artifactPaths` in the JSON. A verified success needs the GitLab deployment of that job, the candidate SHA, the real environment, the pipeline and `husky-deployment.json` to match. If GitLab reports a failure and the named job never started, Husky can conclude that CI failed before deployment. If the pipeline reports success but the deployment job was skipped, and no related job, including retries, ever started before being skipped or canceled, the run is also `ci_failed`. The target is then released to the next run in the queue. [Deployments API](https://docs.gitlab.com/api/deployments/) · [Jobs API](https://docs.gitlab.com/api/jobs/)

## How DL1, DL2 and DL4 work together

DL3 reuses `orchestration_runs`, merge steps, the dispatch guard and deployment evidence. In the same board transaction, DL4 can use `orchestration.NewQueries(tx).TargetRuntime(ctx, boardID, targetID)`, `GetRun` and `ListLineRuns(ctx, boardID, orchestration.LineRunFilter{…})`. `domain.Run` has the fields above. For a custom acceptance batch, `run.ListID` stores the batch UUID, and `run.ReleaseKey` identifies the batch as before.

## Fixed branches (DL7)

Older runs, newer runs and candidate dispatches share the same Git CAS after a successful deployment. Each run stores its full `successRef` when it is created, and enters `ref_sync_pending` after the deployment is verified. While the fixed branch waits to sync, a retry wakes the same sync with the original branch and deployed SHA. When it finishes, the target is released and the downstream wakes. Newer candidates keep their preview ref for later dispatches. See [success branch settings and defaults](deployment-templates.md#successful-deployment-branch).
