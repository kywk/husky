# Build summary and history API

English | [繁體中文](../../api/run-queries.md)

All paths start with `/api/v1`. The server resolves the resource in the path and checks workspace membership and read access to the repo before it queries data. Requests without sign-in return `401`. Resources that can’t be read or don’t exist return `404`. Empty collections are `[]`.

| Method and path | Purpose |
| --- | --- |
| `GET /boards/{boardId}/runs/summary` | Polled by the board for the build status of active legacy lists and cards. |
| `GET /boards/{boardId}/runs/history?limit=25&cursor=…&targetId=…` | Builds of legacy lists and configured release lines, page by page. Can be filtered by a stable target ID. |
| `GET /boards/{boardId}/deployment-lines/runs/{runId}` | Full details of one build, with the snapshot, merge steps and the evidence of each deployment. |
| `GET /boards/{boardId}/environments/{env}/run-failure` | The latest deployment failure, for the dialog of a legacy target. |
| `GET /releases/{releaseListId}/legacy-candidates` | UAT candidates for the current revision of a legacy release column. |

## Board summary

The response is `{ "boardId": "…", "lists": […] }`. Every DEV, SIT or release list that is not archived and has had a legacy build has one item, in board order. Each has `id` (the build ID), `listId`, `status` and `steps`. The server picks the latest build of each list by `createdAt DESC, id DESC`, so an older list keeps its own latest result however many runs other lists add.

`steps` is in merge order, and includes only steps whose card is still assigned to the column with the same input SHA. Each has `cardId`, `inputSha` and `status`. The board compares them with the SHA of the card on screen, in case something changed between the board and summary requests.

## Paged history

The response is `{ "boardId": "…", "items": […], "nextCursor": "…" }`. Each item has `id`, `createdAt`, `status`, `environment`, `lineId`, `stageId`, `targetId` and `targetEnvironment`, and, when available, `listId`, `releaseKey`, `candidateSha`, `deploymentStatus` and `pipeline`. The source and target are those recorded for the build. Legacy builds use the default release line. The deployment status and pipeline come from the last deployment attempt that was not a production release.

- `limit` defaults to 25 and accepts integers from 1 to 100. Anything else returns `400 invalid_limit`.
- Omit `cursor` for the first page, then pass the previous `nextCursor` unchanged. The cursor is bound to the board and the optional `targetId`. A malformed cursor or a different scope returns `400 invalid_cursor`.
- Items are ordered by `createdAt DESC, id DESC`, and the next page starts after the last item. IDs separate records created at the same time. To return to the latest records, read the first page again. The last page has no `nextCursor`.
- The details path has the snapshot, merge steps, all attempts and evidence. The details and retry paths check both the board and the build ID.

## Legacy deployments and releases

- `env` accepts `DEV`, `SIT` and `UAT`. Other values return `400 invalid_environment`. The response has `boardId`, `environment` and an optional `failure`. The latest failure can come from an older batch or an archived list. It is chosen by the attempt’s end time (or start time if missing) and number. It has `runId`, `status` and `at`, and, when available, `reason` and `pipeline`. The interface compares the time with the last successful version and shows only a newer failure. Configured targets use the runtime of the [release line runs API](deployment-line-runtime.md).
- The candidates of an active legacy release come with `boardId`, `releaseListId`, `listRevision` and `candidates`. Each candidate has `runId`, `artifactId` and `sha`, newest first by build time and ID. The interface shows them only when the board’s revision matches the revision of the candidates’ column. Releases and approvals still validate the candidate as described in the [release API](releases.md).

## Compatible endpoints

`GET /boards/{boardId}/runs` returns the full `Run[]` of legacy builds, newest first by time and ID. `GET /boards/{boardId}/deployment-lines/runs` returns the full `Run[]` with the original filters. `GET /runs/{runId}` is authorized by the build’s board and returns the full `Run`.
