# Workspace deployment templates and repo branches

English | [繁體中文](../../api/deployment-templates.md)

## Manage templates

| Method and path | Success response |
| --- | --- |
| `GET /api/v1/workspaces/{workspaceId}/deployment-templates` | `200` with `defaultTemplateId` (can be `null`) and `templates` (the latest version of each) |
| `POST /api/v1/workspaces/{workspaceId}/deployment-templates` | `201`. Creates and returns version `1`. The first template becomes the default for new connections |
| `PUT /api/v1/workspaces/{workspaceId}/deployment-templates/{templateId}` | `200`. Checks the latest version with `expectedVersion`, then stores the full settings. Identical content returns the existing version |
| `GET /api/v1/workspaces/{workspaceId}/deployment-templates/{templateId}/versions` | `200` with all versions of the template, newest first |
| `PUT /api/v1/workspaces/{workspaceId}/deployment-templates/default` | `204`. `{"templateId":"<UUID>"}` sets the default, and `{"templateId":null}` clears it |

Create and update take the same full settings. An update also needs the current `expectedVersion`. The response adds `workspaceId`, `templateId`, `version`, `createdAt` and `createdBy` to the same fields. Stored versions stay available to read and apply. Saving a new version changes only the template.

```json
{
  "name": "Internal test",
  "baseBranch": "integration",
  "ticketBranchPatterns": ["ticket/*", "hotfix/*"],
  "lines": [{
    "id": "internal",
    "name": "Internal",
    "stages": [{"id": "staging", "name": "Staging", "kind": "deploy", "targetId": "staging"}]
  }],
  "targets": [{"id": "staging", "name": "Staging", "environment": "staging", "successBranch": "deploy/staging"}]
}
```

Lines and targets follow the [release line contract](deployment-lines.md). `environment` is the real GitLab environment, and `name` is for display. `successBranch` is a valid short Git branch name. Empty means the target’s default success branch. Production targets use the approval flow. `baseBranch` is the short name of the branch that builds start from. `ticketBranchPatterns` needs at least one Go `path.Match` glob, and a branch qualifies if it matches any of them. Older requests can still use the single `ticketBranchPattern`, and reads return the first pattern there. A write is refused if the topology or a branch name is invalid, or if a success branch conflicts with a ticket pattern.

## Connect a new repo

`POST /api/v1/workspaces/{workspaceId}/boards` copies the latest version of the workspace’s default template and, in the transaction that creates the board, stores independent settings and the template version they came from. Without a default, it uses Husky’s built-in settings. `skipWorkspaceTemplate: true` uses the built-in settings directly. An explicit `settings.baseBranch` or `settings.ticketBranchPatterns` takes priority over the template, and the merged settings must pass branch validation. You can also send `topology` with `lines` and `targets`. Husky then creates the custom release lines and environments in the same transaction, with the connection settings in the request. GitLab credential references, ticket key extraction and scheduling keep their existing contract.

## Apply to an existing board

`GET /api/v1/boards/{boardId}/deployment-template` returns `boardId`, the current release line `revision` and `configRevision`, and `source` if there is one. `source` has the `templateId`, `name`, `version`, `configRevision`, `appliedBy` and `appliedAt` of the last application. Each repo can change its settings afterwards, and the template source stays for reference.

`POST /api/v1/boards/{boardId}/deployment-template` takes `{"templateId":"<UUID>","version":1,"expectedRevision":4}` and returns `200` with the same information. It updates the release lines, targets, success branches, base branch and ticket branch patterns in one transaction, then stores the source version. `expectedRevision` is the release line revision, from this endpoint or from `GET /api/v1/boards/{boardId}/lines`. The revision can increase when tickets are assigned or when settings or branch patterns change.

Reading and writing templates, reading versions, choosing the default and applying to a board all need workspace management rights. Applying, or changing one board’s release lines or connection settings, also needs access to the repo. `GET /api/v1/workspaces` returns `canManageDeploymentTemplates` under the same policy, which decides whether the interface shows “Deployment templates”. Members in named mode and an enabled development administrator have global rights. Under a restrictive policy, managing templates requires `workspace_memberships.role = 'admin'`. Existing memberships start as `member`.

Errors use `401 unauthenticated`, `403 forbidden` and `404 not_found`. Template IDs and versions of another workspace return `404`. Invalid settings return `400 invalid_request`. An outdated template write returns `409` with `{"code":"version_conflict","currentVersion":2}`, and an outdated application returns `409` with `{"code":"revision_conflict","currentRevision":5}`. Removing or changing a stage with active assignments or batches returns `409 stage_in_use`.

## Successful deployment branch

`targets` in workspace templates and repos can use the field below. For a repo, `PUT /api/v1/boards/{boardID}/lines` saves it with the whole topology. An empty or missing `successBranch` uses the default.

```json
{"id":"staging","name":"Staging","environment":"staging/internal","successBranch":"deploy/staging"}
```

It must be a short Git branch name, and can’t be `main`, the repo’s base, a match of a ticket pattern, a tracked ticket, or in the `preview`, `husky` or `refs` namespaces. Paths of different targets can’t overlap. For example, `deploy` and `deploy/staging` collide. Settings that conflict with a running snapshot, or a custom branch on a production target, return `400 invalid_request`.

A run’s `successRef` is the full ref fixed when it was created. The default DEV, SIT and UAT batches use `husky/dev`, `husky/sit` and `husky/release/<batch>`. Other targets default to `husky/targets/<targetId>`. After a deployment is verified, the worker writes the deployed SHA with a Git CAS. A run in `ref_sync_pending` can be retried by its ID, and existing records and refs are kept. Custom branches in use now, and any that were ever fixed in a run, are excluded from ticket webhooks and scans.
