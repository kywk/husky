# Release lines and release batches

English | [繁體中文](../../api/release-batch-scope.md)

Batches on a board use the UUID and release key of a release list in board_lists. A new batch on a custom line is bound to a lineId, the deploy stageId where it is accepted, and the releaseStageId that runs the approval, fast-forward and archive. Older batches always belong to uat and release of the default line. A second line can’t take over the same UUID.

| Module | Responsibility |
| --- | --- |
| DL1 settings and assignments | Accept a releaseListId that matches the destination line and acceptance stage, and write the assignment and the intent to rebuild. Prevent batches from being used across boards or stages. Show each batch’s line and stage. |
| DL3 runs | Store the exact batch UUID, release key, line, stage, target and config revision in each run. Build different batches on one line separately. Identify the accepted candidate from successful deployment evidence. |
| DL4 releases | Create the batch binding. On approval, check the acceptance target’s current version and the matching cards, candidate SHA, artifact and batch. Production releases use the single release worker, main fast-forward and archive flow. |
| DL2 frontend | On custom lines, let people choose an acceptance batch, create a batch and open the release page. The default line keeps its original entry points. |

For settings and runs, see [release lines](deployment-lines.md) and [release line runs](deployment-line-runtime.md). An actual traffic weight, if there is one, is in `routing` of the deployment evidence. The product shows only data from deployment time that a trusted CI job read back from the controller and that matches the candidate and target.

Batches are created with `POST /api/v1/boards/{id}/releases`. A custom line sends `{releaseKey,lineId,stageId,releaseStageId,expectedRevision}` and gets a Board. The revision check uses the revision of release line writes. The older format sends only `releaseKey` and uses `uat` and `release` of the default line. If the current topology lacks either stage, creating a default batch returns `400 invalid_release_scope`. In 0007, DL1 creates `deployment_line_release_batches(board_id,list_id,line_id,stage_id,release_stage_id)` and removes the check that limited assignments and intents to default/uat. DL4 provides the endpoint above and approval. A batch, line and stage that don’t match must be refused. An acceptance stage on a custom line can have regular builds and named batches. Production approval accepts only builds of a named batch, made from main and that batch’s reviewed cards.
