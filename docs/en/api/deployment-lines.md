# Release lines API (DL1)

English | [繁體中文](../../api/deployment-lines.md)

`GET /api/v1/boards/{boardID}/lines` returns HTTP 200 with the data below. A successful PUT or PATCH returns the same structure. Empty arrays are always `[]`. Default names are stored in Chinese, for example 「預設」 (Default) and 「正式發版」 (Production release).

```json
{
  "boardId": "<board UUID>",
  "revision": 4,
  "configRevision": 1,
  "localListId": "<shared local list UUID>",
  "lines": [{"id":"default","name":"預設","stages":[
    {"id":"dev","name":"DEV","kind":"deploy","targetId":"dev","upstreamTargetId":"sit"},
    {"id":"sit","name":"SIT","kind":"deploy","targetId":"sit","upstreamTargetId":"uat"},
    {"id":"uat","name":"UAT","kind":"deploy","targetId":"uat"},
    {"id":"release","name":"正式發版","kind":"release"}
  ]}],
  "targets": [
    {"id":"dev","name":"DEV","environment":"DEV"},
    {"id":"sit","name":"SIT","environment":"SIT"},
    {"id":"uat","name":"UAT","environment":"UAT"}
  ],
  "releaseBatches": [{"id":"<list UUID>","releaseKey":"20261219","position":3,"lineId":"default","stageId":"uat","releaseStageId":"release"}],
  "assignments": [{"id":"<assignment UUID>","cardId":"<source card UUID>","lineId":"default","stageId":"uat","releaseListId":"<list UUID>","position":0}]
}
```

- `revision` is the release line revision shared by both write endpoints. It is separate from the older board `revision`. `configRevision` identifies an immutable settings snapshot. The order of the `lines` and `stages` arrays defines display and promotion order. `upstreamTargetId` names the target whose last successful version a build inherits. Without it, the build starts from the base branch.
- `targets[].environment` is the name of the real GitLab environment. Several stages can use the same target ID. A `tracking` stage has assignments and ordering. A `deploy` stage requires `targetId` and can have `upstreamTargetId`. A `release` stage covers the existing approval, fast-forward and archive operations. Its `targetId` is optional, and it uses the existing release API.
- Look up a source card’s branch and SHA by `cardId` in the board API. `localListId` identifies the shared local list. `releaseBatches` returns the active batches in list order, with the acceptance and release stages they are bound to. An assignment to `default/uat` requires `releaseListId`. An acceptance stage on a custom line can take regular builds or a matching batch. A production release batch is built from the base branch and the assignments in the batch. `position` starts at 0 in each destination.

## Update settings

`PUT /api/v1/boards/{boardID}/lines` takes `{"expectedRevision":4,"lines":[…],"targets":[…]}`. Both arrays replace everything. Keep at least one line, and at least one stage in each line. IDs match `[a-z0-9][a-z0-9_-]{0,63}`. Line and target IDs are unique in the board, stage IDs are unique in a line, and environment names are unique in one settings version. Names and environments can’t be blank. The graph of build dependencies between targets can’t have a cycle. A stage used by an active assignment or release batch must keep its purpose and ID, including the acceptance and release stages of the default batch. Breaking this rule returns `409 stage_in_use`. In the default line, `dev`, `sit` and `uat` stay reserved for deployment and `release` for production releases. To keep a target after you delete its stage, include it in the PUT. A real change creates the next `configRevision` and increments `revision`.

### CI settings of a target

`targets[].ci` is optional. An existing target keeps its stored CI settings by ID, and a new target uses the default for its purpose. If you send `ci`, include every field below.

```json
{
  "triggerMode": "manual",
  "deploymentJob": "deploy: sit",
  "artifactPaths": ["dist/release-manifest.json"]
}
```

- A regular target can use `after_merge` or `manual`. The default is `after_merge`. When you switch to `manual`, the same transaction removes automatic work waiting for the target. Assignments still control where cards are.
- A production target uses `approval_only`. A target is a production target if a release stage is bound to it, or if it is the board’s older production environment mapping.
- `deploymentJob` is the full name of the GitLab job, or `null` to use the original deployment check. `artifactPaths` requires a job. Paths are file paths relative to the repo. Duplicates are merged in the order they first appear, and an empty array means that nothing is collected.
- `ci:null`, a missing field, a trigger that doesn’t suit the target’s purpose or an invalid path returns `400 invalid_request`. To clear custom values, send the default trigger, `deploymentJob:null` and `artifactPaths:[]`. If another person saved first, the response is `409 revision_conflict` with `currentRevision`.

## Update assignments

`PATCH /api/v1/boards/{boardID}/lines/assignments` takes this object.

```json
{
  "expectedRevision": 4,
  "operation": "add",
  "cardId": "<source card UUID>",
  "destinations": [
    {"lineId":"default","stageId":"dev"},
    {"lineId":"internal","stageId":"qa","beforeAssignmentId":"<assignment UUID in the same destination>"}
  ]
}
```

- `add` takes one or more destinations. `move` also needs `assignmentId` and takes one destination. `move` with `destinations: []` removes the assignment and keeps the source card and its other assignments.
- Without `beforeAssignmentId`, the card goes to the end. Otherwise it must be the assignment UUID of another card in the destination. `move` can reorder within one destination. If the destination already has the card, `add` keeps that assignment, and a `move` from elsewhere keeps it too and removes the source. Destinations in one request must differ. A `release` stage advances through release operations, so assign only to deploy or tracking stages. A `releaseListId` must belong to the chosen line and acceptance stage. A batch that is being released returns `409 release_publishing`.
- Authorization follows the board’s workspace and repo visibility. PUT needs administrator rights. PATCH applies the existing move policy to the source and every destination. A hidden board, or a card, batch or assignment of another board, returns `404 not_found`. Format and topology errors return `400 invalid_request`. Removing a stage with assignments returns `409 stage_in_use`. An outdated revision returns `409` with `{"code":"revision_conflict","currentRevision":5}`. A valid request that changes nothing returns the current version.

## PostgreSQL and handoff to runs

- `boards.lines_revision` and `boards.lines_config_revision` store the current versions. In `deployment_line_configs(board_id, revision, topology, created_at)`, `topology` is JSONB `{lines,targets}`. Read it by `(board_id, revision)` to get the targets, topology and settings of that time.
- `deployment_line_assignments(id, board_id, card_id, line_id, stage_id, release_list_id, position, legacy_list_id)` has one row per card and destination. `(board_id, line_id, stage_id, release_list_id)` identifies the destination, and `release_list_id` can be null. `legacy_list_id` marks a position synced to an older DEV, SIT or release list. Compatible default stages use the existing move, ordering and rebuild flows. A card can have one older list position plus newer assignments. When a source card is added from local to several places, the first default stage that matches the older environment and upstream mapping takes the older list position. Changes are recorded in `deployment_line_assignment_changes`.
- `deployment_line_release_batches(board_id, list_id, line_id, stage_id, release_stage_id)` binds an existing release list UUID to its acceptance and release stages. Older batches, and batches created through the older endpoint, use `default/uat/release`. New and existing boards keep their original lists, source cards, order, archives and evidence. When a release is archived, a source card with other active assignments keeps receiving pushes.
- `deployment_line_rebuild_intents(board_id, line_id, stage_id, release_list_id, target_id, config_revision, source_revision, first_changed_at, last_changed_at, ready_at)` merges by destination. `target_id` and `config_revision` fix the intent’s target mapping and topology, and `source_revision` is the release line revision that created it. `ready_at` applies the board’s debounce setting. A move, a push to a source branch or a confirmed deletion updates the intents of the affected destinations in the same transaction, including destinations left empty. The runner of the intent reads the environment from that settings version, shares the target lock by `(board_id, environment)`, and fixes the settings version, base and ordered card SHAs when it claims the intent. `orchestration_runs.config_revision` stores the settings version of newly created older-style runs. Runs from before the upgrade keep `NULL`.
- The existing `rebuild_intents` and release flow still serve the default board. DL3 provides the target-aware worker, newer runs and deployment data on this contract.
