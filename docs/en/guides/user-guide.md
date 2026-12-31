# Husky user guide

English | [繁體中文](../../guides/user-guide.md)

## Online demo

The [full demo](https://kywk.github.io/husky/demo/) needs no account or password. Don’t enter real data. Choose “Viewer” to look at deployment evidence. Choose “Developer” to edit tickets, move cards, create release batches or edit plugin flows. Choose “Admin” to see the management pages. To go back to the identity choice, use “Switch identity” at the top or “Sign out” under “More”. Reloading keeps the identity and address of the current tab and clears every synthetic change.

The preview on the website opens directly as a developer. In “Cross-service progress”, try selecting CMS for COM-248, or search the Staff board for COM-246 to see a merge conflict. The demo doesn’t connect to LDAP, the Husky API or GitLab, and runs no deployments or plugins. Some settings and writes are preview only, and submitting them shows the limitation.

## Your workspace

This guide is for development and acceptance environments with a self-managed GitLab. For named sign-in, the Go API verifies people against the company directory, and admitted members manage workspaces and deployments under their own identity. The development admin token is only for local development environments that explicitly turn it on. For the entry points, credential locations and maintenance commands of the isolated local environment, see the [GitLab and runner manual](../../../lab/README.md).

When Husky is deployed under a subpath, sign in from that path. With `/husky/`, for example, the health check is `GET /husky/healthz`, and every `/api/v1/` path below needs the `/husky` prefix. The board settings show the webhook path with the prefix.

Select the Husky icon or name to return to the home page of the current workspace. On a desktop, open service boards and “Service progress” from the sidebar. The button at the left of the top bar collapses or expands the sidebar, and the browser remembers your choice. When it is collapsed, hover over an icon or focus it with Tab to see its name, and select “Service boards” to expand the list. On a phone, first select “Open navigation” at the top left. The service tabs scroll sideways. When a link opens a service directly, the current tab scrolls into view.

“More” at the bottom left lists the workspaces you can switch to, with a check mark on the current one. After you select one, its home page opens. In the same menu, “Theme” offers System, Light and Dark, and “Language” offers 繁體中文 and English. The browser remembers both, and switching keeps input you haven’t saved. Before signing in, use “Display” at the top right of the sign-in page. If a language fails to download, a message appears with “Retry”. Names of environments, branches and plugins, and anything people typed, are shown as written. Instructions stored before the upgrade stay in Chinese. A long menu scrolls. Select outside to close it, or press Esc to close it and return to the menu button. On a phone, “Back to top” at the bottom of the navigation drawer returns to the start of the page.

On a phone, the board has “Hide empty” selected by default. To work with an empty column, clear it, or open “Go to column” and choose a destination by column name and ticket count. Deployment templates can be chosen by name. Long names are shortened with an ellipsis in the navigation and in the title of a service page.

On a board, “Clear filters” clears the keyword, turns off “Issues only” and returns the focus to the search field. After you change a position with “Move card” and save, you can continue with the keyboard from the card’s move button if the card is still visible.

## Start a development environment and manage the API

1. Prepare Go 1.27 or later and PostgreSQL. Set `HUSKY_DATABASE_URL` in the environment of the API and worker, with a database account that can create tables in the target schema. Both programs apply migrations when they start.
2. In the API environment, set `HUSKY_DEV_ADMIN_ENABLED=true` and a randomly generated `HUSKY_DEV_ADMIN_TOKEN`. The API listens on `127.0.0.1:8080` by default. Change it with `HUSKY_API_ADDR`. Management requests use `Authorization: Bearer <token>`.
3. Set the same [server references and GitLab host allowlist](#server-references-and-gitlab-host-allowlist) for the API and worker. Without them, GitLab can’t be connected. Run `go run ./cmd/api` and `go run ./cmd/worker` in separate terminals. Check with `GET /healthz` that the API can reach the database.
4. Create a workspace by sending `{"name":"Payments"}` to `POST /api/v1/workspaces`, then call `POST /api/v1/workspaces/{id}/boards` with the returned `id`. `GET` on the same path lists the visible boards of the workspace.

Example request to connect a GitLab board by hand:

```json
{
  "name": "Payments API",
  "gitlab": {
    "baseUrl": "https://gitlab.example",
    "projectId": "123",
    "projectPath": "team/payments-api",
    "credentialRef": "env:PAYMENTS_GITLAB_TOKEN",
    "webhookSecretRef": "env:PAYMENTS_GITLAB_HOOK_SECRET"
  }
}
```

`projectId` is the numeric GitLab project ID, sent as a string. Put the values that the two `env:` references point to in the process environment of the API and worker. An administrator can read the settings and `connection.id` with `GET /api/v1/boards/{id}/settings`. For the GitLab webhook, use `/api/v1/hooks/gitlab/{connection.id}`.

Send the fields to change with `PATCH /api/v1/boards/{id}/settings`. The `baseBranch` of boards and workspace templates is a short Git branch name such as `release/main`, outside the `husky` and `preview` namespaces. `ticketBranchPatterns` takes one or more globs, such as `["ticket/*","hotfix/*"]`, and a branch is tracked if any of them matches. `ticketKeyPattern` is a Go regular expression that extracts the ticket number. `scanIntervalSeconds` defaults to 300, and `debounceSeconds` and `debounceMaxSeconds` to 10 and 60.

After you change the branch patterns, webhooks and scans create cards by the new rules. Existing active cards still get SHA updates and show when a branch is deleted or restored. A scan marks a branch as deleted only after it has read every page and confirmed that the branch is missing. `GET /api/v1/boards/{id}/sync` shows sync errors and the time of the last successful scan.

To install, back up, upgrade or roll back with Docker Compose, see the [deployment guide](../../../deploy/README.md).

When you upgrade an existing installation, stop the old API and worker before you start the new version, so that both programs use the same database schema. The upgrade updates the logical stages and API fields, and keeps the existing mapping to physical GitLab environments, past pipelines and deployment targets. Newly connected services use DEV, SIT and UAT by default. Update integrations with the [current API examples](../../api/README.md).

A repo that needs a production deployment job can set `{"productionEnvironment":"production"}` with the real GitLab environment name. The production job must use the artifact from the approval and report evidence. An empty string means that the release can be archived once the main fast-forward is done.

`GET /api/v1/boards/{id}/lines` shows release lines, physical targets, active batches and assignments. Administrators publish settings with PUT on the same path. `PATCH /api/v1/boards/{id}/lines/assignments` moves one assignment or adds one card to several destinations. Send the latest `revision` as `expectedRevision` with every write. On 409, read again and confirm your change before you resend it. [Release lines API](../api/deployment-lines.md)

## Server references and GitLab host allowlist

Users can enter GitLab URLs and `env:NAME` references in the interface. Which variables can be referenced and which hosts can be reached is decided by operators, in the startup environment of the API and worker.

| Environment variable | Contents | When not set |
| --- | --- | --- |
| `HUSKY_ALLOWED_SECRET_REFS` | Names of environment variables that can be referenced, separated by commas, without `env:` | Refuses every `env:` token and webhook reference |
| `HUSKY_GITLAB_ALLOWED_HOSTS` | Allowed `host[:port]` values, separated by commas. Without a port, only 80 (HTTP) and 443 (HTTPS) are allowed | Refuses every GitLab connection |

`HUSKY_DATABASE_URL`, `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`, `HUSKY_DEV_ADMIN_TOKEN` and the variables that `HUSKY_RUNNER_TOKEN_REFS` points to are reserved names. They can’t be referenced even if they are allowlisted. The runner token mapping itself is set by operators and needs no allowlisting. Give the API and worker the same `HUSKY_RUNNER_TOKEN_REFS` so that their reserved names match.

Before you upgrade an existing installation, load the `HUSKY_DATABASE_URL`, `HUSKY_RUNNER_TOKEN_REFS` and allowlists of the target deployment and run `go run ./cmd/husky-config check`. The command only reads the database. It lists the reference names and GitLab hosts in use, marks each one as allowlisted, missing or reserved, and never prints secret values. If any is missing or reserved, it exits with a non-zero status. Complete the allowlist, or use another variable name and update the connection, and start the new version once the check passes.

If saving is refused, the message says whether the reference or the host is not allowlisted, and the change is not saved. Connections from before the upgrade that are not allowlisted stop scanning, building and deploying, and the board shows a branch sync problem.

## Monitoring and background work

Background work (sync, builds, deployments, releases, notifications and cleanup) runs in a separate `worker` process or inside the API process:

| `HUSKY_EMBEDDED_WORKER` | Behavior |
| --- | --- |
| `true` | The API process also runs background work. |
| `false` or not set | Serves only the API and web pages. Start `worker` separately. |

Serving the built-in web pages (`HUSKY_BUNDLED_WEB_DIR`) no longer embeds background work. If your existing installation starts only the API, set `HUSKY_EMBEDDED_WORKER=true` or start a `worker` before you upgrade. Otherwise sync, builds and deployments won’t run.

With `HUSKY_METRICS_ADDR`, the process opens a separate management port that serves `/healthz` and `/metrics`. This port has no authentication, so don’t expose it publicly. If the api and worker are deployed separately, set it for both. The health check of the worker shows whether a background loop has stalled. When the worker stops, its management port can’t be reached, and the age of the oldest due work reported by the api keeps growing. GitLab errors and a delivery backlog don’t fail the health check, so alert on the metrics. For the list, see the [governance contract](../api/governance.md#management-port).

## Git object cache (optional)

If your repos are large and builds and releases spend a long time downloading, set `HUSKY_GIT_CACHE_DIR` in the worker environment (or the API environment if it embeds the worker). Use an absolute path to a directory owned by the service account with mode 0700. It is created if missing. Put it on a local disk, separate from attachments and credentials. The cache contains only Git objects and branch names, never tokens or remote URLs.

Each project keeps one copy of all its branches, so disk usage is about the size of each repo. A damaged cache is deleted and rebuilt automatically, and `rebuilding Git cache` is logged. To turn the cache off, remove the variable and restart. You can delete the whole directory after the service stops.

## Release concurrency and timeouts

The worker releases several boards at the same time, so a slow Git operation doesn’t hold up the others. These settings apply to every process that runs the worker, including an API with an embedded worker. An invalid value stops startup.

| Variable | Contents | When not set |
| --- | --- | --- |
| `HUSKY_RELEASE_WORKERS` | How many release steps run at the same time, a positive integer | `4` |
| `HUSKY_RELEASE_STEP_TIMEOUT` | Time limit of one step, such as `3m` or `10m` | `3m` |

The lease is always one minute longer than the step timeout. After a worker restarts or a step times out, interrupted work is picked up only when the lease expires (4 minutes at most by default). Husky then looks up the original dispatch first and doesn’t dispatch again. A longer timeout also lengthens this wait. Use the same timeout for all worker processes.

## Connect GitLab (administrators)

With named sign-in, every admitted member can manage all current and future workspaces, repos, templates and deployments.

1. Select a workspace under “More” at the bottom left, then open “Workspace GitLab” in the menu. Enter the URL of the instance. You can enter the numeric ID or full path of a group, such as `team/platform`, and choose whether to include projects in subgroups. With a group, the list shows the projects owned in that scope. Without one, the whole instance is searched.
2. For authentication, choose “None (public projects only)”, “GitLab Access Token” or “Server token reference”. Personal, group and project access tokens all work. Reading the list needs the GitLab `read_api` or `api` scope. For a server reference, provide the matching `env:NAME` to the API and worker, and ask an operator to add the name to the [allowlist](#server-references-and-gitlab-host-allowlist). The GitLab host must be allowlisted too. To paste a token directly, generate a key at deployment with `openssl rand -base64 32` and set the same persistent `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY` for the API and worker. A new token for the same instance applies to every board that uses the workspace connection. [GitLab REST API authentication](https://docs.gitlab.com/api/rest/authentication/)
3. Select “Save and view projects”, search or load more projects, choose “Select” and confirm the board name and deployment settings. Without a workspace template, the base branch is taken from the default branch in GitLab. You can add several branch patterns, and add, rename or remove stages under “GitLab environment mapping”. The GitLab environment name must match the one defined in CI/CD. For example, map a stage named “Canary check” to `staging/blue`. Keeping the default UAT row keeps the acceptance batches and the production release stage. If you remove every row, you can start with tracking stages.
4. In the GitLab project, open **Settings → Webhooks** and add `POST /api/v1/hooks/gitlab/{connection.id}` with the secret token that `webhookSecretRef` points to. Select **Push events** and **Pipeline events**. HTTP 204 means that the notification was stored, was received before, or is an event that Husky ignores. Make sure that GitLab can reach the API address, and start deployments by the CI contract of the project. [CI deployment contract](../../tracking/handoff/T08-gitlab.md) (Traditional Chinese) · [GitLab webhooks](https://docs.gitlab.com/user/project/integrations/webhooks/)
5. Give each GitLab project a `HUSKY_RUNNER_TOKEN` used only by its deployment job, and let the API read the same token through `HUSKY_RUNNER_TOKEN_REFS`. Before deploying, the runner must call Husky with the SHA that was actually checked out, and continue only on HTTP 204. [Runner verification](../../tracking/handoff/T08.md#runner-驗證) (Traditional Chinese)
6. Push a test branch that matches the pattern and confirm that the worker adds a card to local. With an identity that can read the board, call `GET /api/v1/boards/{id}/sync` to see the last scan, the last success and errors waiting for a retry. If the environment is already deployed, check its actual version and baseline first. An empty environment can start from main.

Before it creates a board, Husky uses the workspace connection to check again that the project can still be read and is in the configured group. If a message says that the settings changed or the project left the group, reload “GitLab settings” and select the project from the latest list.

After the board is created, “Connection” on the board changes the branch patterns and the rule for ticket numbers, for example to extract `PAY-123` from `ticket/PAY-123-api`. Under “Release lines”, adjust the GitLab environment in the physical targets, or the purpose, order and build sources of stages in “Deployment flow”. To give one project its own credential, choose “Connect manually” under “Connect a service”. Real deployments need the matching CI/CD trigger, write access to Git refs and permission on protected branches.

A workspace’s HTTPS connection to GitLab verifies the server certificate and name by default. For a trusted internal GitLab with a self-signed certificate, select “Skip TLS certificate verification” in “GitLab settings” and save. It applies to the project list, GitLab API and Git operations of that connection. Clear it and save to verify again.

## Move cards and view builds (developers)

1. Select a workspace and open a service. After the first push, the card is in the local column, which only tracks branches. If it isn’t there, look at the branch sync status above the board, then check the repo, the branch patterns and the webhook deliveries.
2. Drag the card to dev or sit and order the cards in the sequence you want them merged. While a list keeps changing, Husky collects changes until 10 seconds after the last one, or for 60 seconds at most, by default. Work that has been released may still wait for the upstream or the environment’s queue.
3. Open the build to see the base, the inherited version and the SHA of each card that the preview used. A card in the destination list doesn’t mean that the test environment has that version. Check the deployment result.
4. After dragging from DEV to SIT, look at SIT first. A success in SIT triggers a rebuild of DEV. If you keep pushing to the original branch, Husky recalculates based on the list the card is in now.

If a GitLab build fails before the deployment job starts, or the pipeline ends and the deployment job is confirmed skipped with no attempt ever started, the run shows “CI failed”. Husky checks the current environment, releases the target and continues with the builds in the queue.

### View a card and leave handover comments

1. Double-click a card on the service board, or tap “···” at its top right. You can also move to “···” with Tab and press Enter. The address of a card opens the same card directly. Press Esc or “Close” to return to the board.
2. Check the service, GitLab project and full branch. The planned position lists the current release line assignments, and the deployed environments list the current versions confirmed to include the card. The build link of a merge conflict shows the step, source SHA and conflicting files.
3. “Merge requests” lists the GitLab MRs that target this branch, with their source branch, state and link. If the list can’t be updated, the time of the last query is shown. Use “More merge requests” for more, or refresh the section.
4. With named sign-in, open the “Discussion” tab to enter plain text of up to 4,000 characters. If sending fails, your text stays and you can try again. Comments remain after a reload and a new sign-in. Cards of the same ticket in different services or on different branches each have their own discussion.

## Test and release to production

1. Create or choose a release list, move the tickets of the batch into it and put them in order. A new list needs an identifier that is unique in the service, such as `20261219`. The releases of a service share one UAT and are deployed to it in turn.
2. Before testing, open “UAT deployment details” at the top right of the board and check the current release, build number, SHA and artifact. If A #3 is the last successful version and B #4 is being deployed, wait for a definite result for B before you start its UAT.
3. Record the UAT result for the current UAT candidate that you verified. For the production release, choose the same batch and candidate, and confirm that the main base and the list contents still match. If they changed, deploy and verify the new candidate.
4. Follow the release. “Release can be resumed” shows the reason. If GitLab refused to create the production pipeline, fix the workflow or job rules in CI and select “Resume this release”. Husky keeps the original approval, the fast-forwarded main SHA and the accepted artifact, and starts a new deployment attempt. If there is already a pipeline, use the link on the page to find out why it failed.
   - “Production deployment unverified” means that Husky is looking up the pipeline of the original dispatch or checking the deployment evidence. Wait for the automatic update, and follow the upstream progress from the pipeline link. The release holds the target during this time.
   - “Needs verification again” means that you must deploy the new candidate to UAT and approve again. [Release API](../api/releases.md)
5. When the production release is done, select “View archive snapshot”, or open “Archive” on the service board. [View the release archive](#view-the-release-archive)

### Abandon a production deployment

If main has been fast-forwarded but the production deployment definitely failed and can’t be fixed soon, select “Abandon production deployment” on the release job and enter a reason. The job is then closed and the board can create other releases. The list and cards of the batch stay, no archive is created, and the contents of main are not reverted. To release the batch again, build it again, deploy it to the acceptance environment and approve it again.

The button isn’t available while a deployment is running or its result is unknown. Check the result from the pipeline link first.

### Rollbacks

If the new version in production has a problem, you can deploy again an artifact that went live successfully before. main stays the same, nothing is built again, and freezes and the two-person rule don’t apply. If rollback isn’t enabled for the deployment, the entry points don’t appear.

1. On the service board, select “Roll back” in “Archive” or “Environments”. Check “Current production version” first. The list has only versions that were deployed successfully to the same production target and differ from the current one. If the current version can’t be confirmed, the last successful version is listed too.
2. Select “Roll back to this version” for the version you want, enter a “Rollback reason”, confirm with the checkbox that the old version is compatible with the current data, and submit. Husky doesn’t revert the database migrations of the service.
3. Follow the progress in “Rollback history” on the same page, which updates by itself. No other rollback or production release can be created meanwhile. “Rollback deployment unverified” means that the deployment result is being looked up. Check it from the pipeline link.
4. On “Rollback failed”, fix the problem based on the reason and pipeline, then select “Retry rollback”. Only the most recent failure, with no later release or rollback, can be retried.
5. If the production deployment definitely failed and the release job is still open, select “Abandon and roll back” on the release page of the batch. Submitting the rollback also abandons that job, and the rollback reason is recorded as the abandonment reason.

After a rollback, or after a failed one that may have changed the environment, every page of the service board shows “Production is behind main”. At the next production release:

- After you submit, enter a “Rollback note” (how this batch deals with the problem) when asked, and submit again. The note is stored in the release job and the archive.
- Approvals from before the rollback are no longer valid. Return to the release page and approve the candidate again. If the acceptance environment has another version, deploy the candidate again first.
- The notice disappears once that production target is deployed successfully.

Rollback requests and retries are listed in “Activity log”.

### Two-person rule

To require that the approver can’t also release, turn on the option in “Connection → Release governance” on the service board and save. From then on, a release or a resumed release must be done by a member other than the one who approved the candidate. If the approver submits it, the request is refused with the reason. Another member can release directly, or approve so that the original approver can release. The archive records whether the rule was on.

Every board member can change this option. To enforce it on all boards so that it can’t be turned off in the interface, ask an operator to set `HUSKY_REQUIRE_SECOND_APPROVER=true` for the API and restart. An invalid value stops startup. Signing in with the local development token gives only one identity, so with the rule on, you can’t approve and release by yourself.

### Release freezes

1. In “Connection → Release governance → Release freezes” on the service board, choose the scope (this board or the entire workspace), enter the start, end and reason, and create the freeze. Times are in the time zone of the browser.
2. During a freeze, new releases are refused, and the release page shows when it ends and why. Release jobs created before it started can still be resumed. Approvals and deployments to the acceptance environment are not affected.
3. To end a freeze early, select “Cancel freeze” and enter a reason. The record stays. Creating and canceling are listed in “Activity log”.
4. Only Hotfix batches can be released during a freeze. Enter a “Freeze override reason” when you submit. The person who releases can’t be the approver, even if the board’s two-person rule is off. The reason is stored in the release job, the archive and the activity log.

### Move a Hotfix batch ahead

1. On the release page, select “Mark as Hotfix”. The board, deployment queue and batch list show “Hotfix”.
2. In the queue of one deployment environment, Hotfix batches come before regular ones. Builds and deployments in progress aren’t interrupted. While a Hotfix is waiting for card changes to settle (debounce), the queue waits for it.
3. The rules for building, deploying to acceptance, approving and releasing are the same as for a regular batch. Several Hotfix batches keep their original order.
4. Select “Remove Hotfix” to return to the normal order. It can’t be changed while the batch has an open release job.

A custom release line can have releases too. Use “Add release” on the line, choose the acceptance deployment stage and the production release stage, and assign the tickets to the new batch. To accept it, open the release page from the batch’s manage button, check the current build and artifact in the chosen environment, then approve, release and view the archive. Assignments of the same tickets on other lines can keep deploying.

### Related services

“Related services” on the release page lists the highest confirmed environment of the batch’s tickets in other services of the workspace, limited to services you can see. Those not confirmed in UAT or production are marked “not in UAT”. This is only a notice. You can still approve and release. Check with that service whether it has to go live together. If it shows “Deployment location unverified”, check the deployment records on that service’s board.

## View the release archive

1. Select “Archive” on the service board. The list starts with the newest batch and shows up to 25 summaries per page. “Next page” shows older batches, and “Back to latest” returns to the first page. The browser’s back button returns to the page you were on.
2. Expand a summary to see the ticket order, SHAs, artifact and pipeline at the time of the release. The approver and “Released by” each record a Husky user ID. The snapshot stays traceable even after UAT moves to another version or a ticket branch is deleted.
3. In “Ticket summary”, select `release/<batch>` to open the matching snapshot. If you share the address, the recipient needs access to the service board. “Back to archives” shows the latest archives of the service.

## View the activity log of a board

1. Select “Activity log” on the service board. It lists the time, user, action and details, newest first, 25 per page. Use “Next page” and “Back to latest” to page through it.
2. It records approvals, production release requests, resumed releases, abandoned production deployments (with the reason), rollback requests and retries (with the reason), changes to the release governance policy, created and canceled freezes, changed batch priority, freeze override reasons, connected GitLab projects and saved workspace GitLab connections. Sending the same approval or release again is recorded once. Resuming a stopped release is a separate entry.
3. A GitLab connection entry marked “Entire workspace” appears on every service board of the workspace. Only board administrators can see connection entries. They contain only URLs and reference names, never tokens or secrets.
4. Entries can only be added, not changed or deleted. Actions from before the upgrade are not filled in. For earlier approvers and releasers, use the release archive.

## Check current versions and tickets across services

1. Select Husky to return to “Environment overview” of the current workspace. Each row is a service board, and the number in each cell is the count of distinct verified tickets. Select a version to see the evidence and all tickets of that physical target. If a cell has more than five tickets, “…” shows the full list for that environment.
2. Select “Local dev” under LOCAL to open the service board. If an environment shows “Not configured”, “No deployment” or “Unverified”, follow the build link where there is one. When there are conflicts, the “Merge conflict” count above the overview jumps to “Needs attention”. Open the conflicting card or build to find the branch.
3. Open “Service progress” from the sidebar to see where each ticket is in each service. “Only show differences” narrows the list. Select a service to open its card. If it has several branches, expand it and choose one. Select a ticket number to open “Ticket summary”, where you can enter another ticket number or view assignments, builds and archives.
4. Paging keeps the original snapshot. To check a deployment that has just finished, select “Reload overview” or “Reload tickets”. When a snapshot expires, follow the message to get the latest data.
5. If a matrix is too wide, “Go to environment” jumps to a column and moves the focus to its heading. You can also focus the scroll area with Tab and press ← or →. Choose LOCAL to return to the far left. While you scroll, the header keeps the environment names and the first column keeps the service or ticket number.

For A/B deployments, configure targets that can be deployed independently, such as “Slot A” and “Slot B”. Open the target of each column to check its build, candidate SHA, artifact, deployment ID and last failure. If CI obtained a receipt from an external controller for the same target and candidate, the page also shows the routing weight at deployment and when it was observed.

## Dispatch and retry candidates on release lines

- Stages that share a physical environment share one deployment progress. Look at the target’s current SHA, artifact and latest run to see which line is deploying and which version can be tested.
- If an upstream build or CI fails, the downstream keeps its current deployment and shows that it is waiting. After the upstream deploys a new version and its success branch is synced, every downstream that inherits from it is built again, including empty columns.
- Once a candidate has evidence of a successful deployment, you can dispatch it to several targets from the build details. All of them use the same SHA and artifact ID, and each has its own run.
- If one target fails, retry it from its own run details. If the CI result is unclear, a retry looks up the original operation again. If the fixed branch is waiting to sync, a retry writes the SHA of that deployment.
- When you connect a custom target, GitLab CI uses `HUSKY_ENVIRONMENT` for the physical environment. If the deployment job receives `HUSKY_ARTIFACT_ID`, it must fetch that existing artifact and report the actual SHA and digest. A rollback also sends `HUSKY_DEPLOY_INTENT=rollback`, and the job must not build again. Turn on `HUSKY_ROLLBACK_ENABLED` only after every service supports this. [Release line runs API](../api/deployment-line-runtime.md) · [GitLab Pipelines API](https://docs.gitlab.com/api/pipelines/#create-a-new-pipeline)

### Download artifacts returned by CI

1. Open a deployment target from the service board, or expand it in “Environments”, then switch to “Artifact downloads” and choose the run and version. You can also open a build from “Builds” and expand “Artifact downloads”, which lists the receipts of every target in that run.
2. Check the target, candidate SHA and pipeline or job, then select “Download” for the attachment. Compare the SHA-256 on the page with the result of `shasum -a 256 <file>`. The time received and how long the file is kept are shown with it.
3. If CI has just finished, select “Refresh attachments”. Older builds may have only the artifact ID used for deployment, so their list is empty. An expired attachment keeps its receipt and SHA-256. Check the actual deployment result in the deployment records.

In the target’s CI/CD settings, an administrator enters the full name of the GitLab deployment job and file paths relative to the repo, and includes the CI template in the same job. By default, a file can be up to 100 MiB and is kept for 30 days. [Runner setup and revalidation](../../tracking/handoff/CC08.md) (Traditional Chinese) · [CI template](../../../ci/husky-artifacts.gitlab-ci.yml)

## Use the web workspace

### Named sign-in

1. Open Husky from the deployment’s address or a deep link to a board, and enter your company account and password.
2. After you sign in, you return to the original page. Check your display name under “More” at the bottom left. If you came from the main address, Husky first confirms that you can still access the last workspace. If your session expires, sign in again from “Sign in to your workspace” to continue.
3. Every admitted member has global management rights. You can switch between or add workspaces, and manage service boards, deployment templates, cards, UAT and production releases. Operations still check which workspace a resource belongs to, its revision and whether the candidate was verified. Records use your own Husky user ID, which you can see in places such as the version history of a template.
4. Select “Sign out” under “More”. Opening the original address then asks you to sign in again.

### Sign in with the local development token

Start the Husky API with the development administrator turned on, then start the frontend from the project root.

```sh
cd web
npm ci
HUSKY_API_PROXY_TARGET=http://127.0.0.1:8080 npm run dev
```

Open the local address that Vite prints and enter the development admin token configured for the API. The token stays in the memory of the current page, so you sign in again after a reload.

### Work with boards

1. Switch workspace under “More”, then choose a service in the navigation. “Connect a service” in the menu creates a board from the workspace’s GitLab project list, or by hand. The workspace GitLab settings also hold the external issue link template, such as `https://jira.example/browse/{ticketKey}`. Both “Current versions by environment” on the home page and “Cross-service progress” have a search field that jumps directly to a ticket number. In “Release line settings”, the “Service” field in the header switches to another service of the workspace. “Connection” on a board has four tabs. The branches and schedule tab changes branch patterns, and expanding “Recalculate ticket numbers on existing cards” previews and applies a recalculation. The GitLab connection tab copies the webhook path. “Release governance” sets the two-person rule and freezes. In the environment tab, expand “Verify environment deployments” to request a check. Switching tabs keeps input you haven’t saved.
2. The top of a service board filters cards by ticket number or branch text, and with “Only show issues (conflicts or deleted branches)”. Drag a card by its title, branch name or empty area, and drop it where the insertion line shows the new order or column. The card appears in its new position at once, with a dashed outline while it is being saved. If saving fails, it returns and the reason is shown. The move icon at the top right of a card also lets you choose the column and position. On a desktop, the move and “Deploy to multiple” buttons appear when you hover over or focus a card. On touch devices they are always visible. Double-clicking a card, selecting “···” and following a link from the cross-service or ticket page all open the same card details. “Overview” has the editable ticket title and notes, external issue link, planned position with its actions (move card, deploy to multiple), deployment evidence and merge conflicts. “Merge requests” and “Discussion” each have a tab, and in the discussion you can edit or delete your own comments. If the remote branch was deleted, the details offer “Archive orphan card”, which needs a reason and is recorded.
3. Choose or expand a physical target in “Environments” to see its confirmed or last confirmed version, SHA, deployment time and waiting batches. The column header on the board, the environments page and the physical targets of release lines all open the same deployment target dialog, with the tabs “Environment and CI/CD”, “Artifact downloads” and “External webhooks”.
4. In “Builds”, “Archive” and “Activity log”, page with “Previous page”, “Next page” and “Back to latest”. When you switch back to “Board”, the card order and deployment details are read again.
5. Open the UAT and release page from the manage button of a release column. Check the build SHA and artifact, then approve or release. If a rollback is in the `unknown` state because its external result is unclear, an administrator can check the real environment and then use “Abandon rollback” on the rollback page to unlock the board. It needs a reason and is recorded.

### Set up external webhooks

1. Open the target from the column header on the board or from “Environments”, then switch to “External webhooks”. You can also choose a saved target under the physical targets in “Release line settings”. If the older production environment has its own settings, open them from “Production external webhooks” on the same page.
2. Select “Add webhook”, enter a name and choose the notification format. For “Husky (signed JSON)”, enter an HTTPS URL that the platform allows and a signing key reference. For “Slack” or “Microsoft Teams”, enter a URL reference instead, as described below. Select at least one event and save. A physical target can have several endpoints, each enabled on its own. If someone else changed the settings, your draft stays so that you can compare and save again.
3. “Deliveries” shows results, attempts, HTTP statuses and the next retry. If a delivery failed for an endpoint revision still in use, select “Retry delivery”. After you remove an endpoint, expand the removed endpoints to see its delivery history. [Platform setup and signature verification for receivers](../../tracking/handoff/CC09.md#平台設定及回切) (Traditional Chinese)

Anyone who has a chat URL can post to the channel, so it isn’t entered in the interface. Ask a platform operator to store the full URL of the Slack incoming webhook or Teams Workflows webhook as a file in `HUSKY_WEBHOOK_SIGNING_KEY_DIR`, mounted for both the API and worker, and to add the host to `HUSKY_WEBHOOK_ALLOWED_HOSTS`. For a file named `release-chat-url`, enter `ref:release-chat-url`. The URL is not shown after you save. Rollback results are reported as a successful or failed rollback, and follow the selections for successful and failed deployments.

### Set up company LDAP sign-in

Husky connects directly to the company LDAP or Active Directory over an encrypted connection (`ldaps://`, or `ldap://` with `StartTLS`). It finds the user’s DN with a service account, verifies the password by binding as that DN, then checks whether the user’s groups are admitted. The browser sends the company account and password from the sign-in page to `POST /auth/login`. On success, the Go API issues a `__Secure-husky_session` cookie and a CSRF token.

| API environment variable | Setting |
| --- | --- |
| `HUSKY_AUTH_MODE` | Set to `ldap`. Remove the development settings `HUSKY_DEV_ADMIN_ENABLED` and `HUSKY_DEV_ADMIN_TOKEN`. |
| `HUSKY_PUBLIC_BASE_URL` | The HTTPS address used by browsers, such as `https://deploy.example/husky/`. Used for the cookie `Path`, HSTS and the `Origin` check. |
| `HUSKY_LDAP_URL` | The address of the directory, such as `ldaps://ldap.corp.example:636`. `ldap://` needs `HUSKY_LDAP_STARTTLS=true`. |
| `HUSKY_LDAP_CA_FILE` | Optional. Adds a company CA certificate in PEM format to the API’s system trust roots. TLS 1.2 or later is required. |
| `HUSKY_LDAP_BIND_DN` / `HUSKY_LDAP_BIND_PASSWORD_FILE` | DN of the service account for searches, and the path of its password file (mode `0400` or `0600`). |
| `HUSKY_LDAP_BASE_DN` | Base DN of the user search, such as `DC=corp,DC=example,DC=com`. |
| `HUSKY_LDAP_USER_FILTER` / `HUSKY_LDAP_USER_ID_ATTR` | Depends on the directory. The defaults suit OpenLDAP: `(&(objectClass=person)(uid=%s))` and `entryUUID`. For Active Directory, set `(&(objectClass=user)(!(objectClass=computer))(sAMAccountName=%s))` and `objectGUID`. |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` | DN of the admitted group. Separate several with commas. If neither this nor `HUSKY_LDAP_ALLOW_ANY_USER=true` is set, the API fails to start (fail-closed). |
| `HUSKY_SESSION_TTL` | Optional. Absolute lifetime of a session. The default and maximum are `1h`. Set a shorter value such as `30m` to match how fast suspensions must take effect. |

Before you deploy, `husky-config check` checks the LDAP settings, the mode of the password file, and the TLS and bind connection to the directory. It never prints the password. In `web/`, run `npm run build -- --base=/husky/`. The reverse proxy sends `/husky/auth/`, `/husky/api/v1/` and `/husky/healthz` to the API and removes the `/husky` prefix.

API responses and the built-in web pages (`HUSKY_BUNDLED_WEB_DIR`) carry a CSP (with `frame-ancestors 'none'`), `X-Content-Type-Options: nosniff` and `Referrer-Policy`. Named mode adds HSTS. The worker deletes sessions that expired or were revoked more than 7 days ago in hourly batches. Signing out always returns `204` and revokes the local session. When someone is suspended, `husky-session disable <user-uuid>` revokes their sessions at once. [Session contract](../api/session.md)

## Validate named sign-in in a lab

1. Set up an isolated directory and an HTTPS subpath as described above, with two admitted accounts and one that isn’t. Confirm that the health check passes. Back up the settings and database before you switch, and return to the original version with matching settings if it fails.
2. In two browser sessions, sign in from the main address and from a deep link to a board. Confirm that you return to the original page, that a reload keeps working, that data doesn’t mix after you switch workspace, and that each action shows the right person. Verify that the account that isn’t admitted and the development token can’t get in.
3. Sign out in one window. Confirm that POST /auth/logout returns 204 and that the original session gets 401. Let the other session expire and confirm that you must sign in again. In development mode, confirm that the session endpoint returns 404 and that an explicitly enabled development token works. See the [session contract](../api/session.md).

## Manage workspace deployment templates

1. Open “Deployment templates” under “More” and choose “Add template”. Enter the template name, base branch and ticket branch patterns, and set up the release lines, stages and physical targets. Each target can have its own success branch, such as `deploy/staging`.
2. The first template becomes the default for connections. You can choose another one or clear the default. Connecting a GitLab service copies the latest version of the chosen workspace template. You can also choose “Custom connection settings”.
3. Save a new version with “Edit latest version”, and view older ones in “Version history”. For an existing service, an administrator chooses the version and board, then reviews and applies it. If the board’s revision has changed, check its current release lines before you apply it again. If active assignments or batches still use a stage that would be removed, deal with that stage first.
4. Afterwards, you can adjust the service individually in its “Release lines” and “Connection”. The template page shows which version was last applied to the selected board. [Deployment templates API](../api/deployment-templates.md)

### Set the success branch

Open “Release line settings” from the service or workspace navigation and choose a line. Select a node of the flow to change its purpose, deployment target, build sources and order. The node shows the draft name and binding at once. After you delete an empty stage and save, the original target and its environment are still listed in the physical targets. A stage can’t be deleted if it has active assignments or release batches or is the last one. The stage settings show why.

“Column settings” on a board column and “Environment settings” in the target’s deployment records open the same dialog. In “Successful deployment branch”, enter a short Git branch name such as `deploy/staging`. After you save, each new build or dispatch to several targets writes its SHA to that branch when the deployment succeeds. Existing runs keep the branch fixed when they were created. Clear the field to restore the default. For example, UAT batch `20261205` uses `husky/release/20261205`.

Use a branch name that is separate from the base, the tickets and other targets, and outside the `preview`, `husky` and `refs` namespaces. Production targets use the approval and fast-forward flow.

Two targets can’t have the same success branch, and one can’t be a parent path of the other, such as `deploy/staging` and `deploy/staging/qa`. When you save release lines or a template, a conflict message names both targets and branches and keeps your draft. Choose a different path and save again. If a template conflicts with the branch of a running deployment when you apply it, change the branch in the template, save a new version and apply that.

### Set up CI/CD for a physical target

1. Use “Column settings” on the service board, or choose the target in “Environments” and select “Environment settings”. Both open the same physical target. For LOCAL, branch tracking is shown.
2. Enter the display name, full GitLab environment and success branch. A regular target can be dispatched “After a successful build” or by “Manual dispatch” of a verified candidate. A production target uses “On release approval”, and the release job fast-forwards the base branch.
3. In “Deployment job”, enter the full GitLab job name. Enter one file path relative to the repo on each line, such as `dist/release-manifest.json`. Leave the job and paths empty to use the original environment deployment check. Select “Save environment settings”. If someone else changed the settings, load the latest values before you save.
4. A manual target keeps the planned position on the board. Open a verified run from “Builds”, choose the destination environments and select “Dispatch candidate artifact”. From the result, open the new run to see the original candidate, SHA, artifact, target snapshot and deployment attempts.
5. “Environments” shows the current version, latest run and queued work of each target. “View builds for this target” shows its paged history. Expand a bound production target to open its release batch, or open the archive snapshot from a confirmed production version. If you see “Needs verification again” before the fast-forward, check the environment and CI settings, then accept and approve a new candidate of the batch.

The GitLab deployment job can use `HUSKY_DEPLOYMENT_JOB` to decide whether to run and read the settings of the run from `HUSKY_TARGET_CONFIG`. Deployment evidence is still checked with the job’s `husky-deployment.json`. [CI settings snapshot](../api/deployment-line-runtime.md#ci-settings-snapshot)

## Revoke named sessions and disable accounts

Load the `HUSKY_DATABASE_URL` of the target deployment in a maintenance terminal. Migration 0017 must have been applied, and the database account must be able to read and write users and sessions. Get the UUID of the user from `user.id` in `GET /api/v1/session` or from existing records. Replace the UUID below with the real one.

In the project root, `revoke` revokes every session of the user. The user can sign in again.

```sh
husky_user_id='201c15a4-e7b8-4040-8e83-de1c31e7ad08'
go run ./cmd/husky-session revoke "$husky_user_id"
```

To disable the user, run `disable`. It revokes every session and refuses further sign-ins by that identity.

```sh
go run ./cmd/husky-session disable "$husky_user_id"
```

If `husky-session` is installed on the maintenance host, run it directly with the same subcommands and arguments. On success it prints the operation, the user UUID and `ok`. On failure it prints the error and exits with a non-zero status. The next call to a protected API from a revoked session returns HTTP 401.

## Common states and what to do

| State | What to do |
|---|---|
| Merge conflict on a ticket | Open the build, find the first conflicting step and check the earlier cards and the base. Fix the ticket branch, push and look at the new build. Later cards are processed only after the conflict is resolved. |
| Upstream conflict or waiting for SIT | Open the upstream deployment or build and fix the conflict or failure there first. After the upstream succeeds, check whether the downstream includes the new SHA. |
| CI or deployment failed | Open the pipeline and fix the code or deployment settings of the failed job. Check “Last successful” and the actual environment to see which version can still be tested. |
| UAT state unverified | Request a check in the environment tab of “Connection”, and check the pipeline, deployment record and actual artifact in GitLab. The worker keeps looking up the original operation ID, and continues the queue and UAT only after it is confirmed. |
| Deployed, branch sync pending | In the build details, check the success branch and the SHA it points to now. Confirm that the service credential can write, then retry. The worker writes the deployed SHA to the branch fixed for that run. |
| Branch marked as deleted by a scan | To keep the ticket, restore the right branch. To leave it out of this deployment, move the card back to local and check the rebuild. |
| Branch sync problem | Above the board, see why the scan or a GitLab event failed and when the last scan succeeded. Check the GitLab connection, the service credential and read access to the project. If the message says that a reference or host is not allowlisted, ask an operator to follow [the allowlist](#server-references-and-gitlab-host-allowlist). If event processing failed, check the webhook deliveries too. The worker retries by itself, and resolved items disappear from the alert. A failed scan keeps the existing cards. |
| No successful scan yet | Wait for the first successful scan. If there is also a branch sync problem, act on the reason shown. |
| Branch sync status can’t be confirmed | Select “Refresh” on the board or wait for the automatic reload. If it continues, ask an administrator to check the Husky API connection and read access to the board. |

The specification defines product behavior and exceptions. The implementation plan covers development stages and validation. [Product specification](../requirements/spec.md) · [Implementation plan](../../tracking/implementation-plan.md) (Traditional Chinese)

## Workspace plugins and follow-up flows

If you have permission and the platform has turned plugins on, the service board shows “Flow editor” and “Runs” next to “Archive”. Follow-up flows only produce notifications, reports or suggestions. A suggested improvement, timeout or failure never changes the original deployment result. LOCAL only tracks branches.

1. An administrator first opens “Docker images” in the sidebar and binds a runner pool that the platform approved. Upload a single Docker save file, or give a fixed digest from an approved source, then check and approve it. Platform administrators register and drain nodes in “Storage and cleanup”.
2. In “Plugin library”, create a draft, enter a name, choose an approved image, and fill in the command, parameters and completion conditions. “Check and preview” and “Isolated test run” save the draft first, and the test uses synthetic data. The component can be used in a flow only after an administrator publishes it. To update it, open “View template” and choose “Copy as new version”. Existing flows keep the old version.
3. Open the editor from “Follow-up flow” in the header of the DEV, SIT or UAT column. Choose the release line and stage, select “Trigger” at the top of the canvas to choose the event, and set the source code and artifacts in “Source code settings”. Drag components from the library on the left into a group to run them in parallel, or onto “Add next group” to run them after the previous group ends. You can also select “Add in parallel” or “Add next group”. Drag a node to change its group. Select a node to set its parameters, version and inputs from earlier groups on the right. A node that lacks a required input is marked. Only compatible outputs of earlier groups can be used. Parameters are overridden in the order template, board defaults, stage settings.
4. Select “Enable flow”, check it and save. Switching tabs within the workspace keeps the draft. Save before you reload, switch workspace or sign out. On a revision conflict, reload and compare before you decide what to apply.
5. View results from the column header or “Runs”. Choose a run on the left. On the right, expand a component to see its score, threshold and reports, and expand “Run log” for its output. A manual run needs the original run and dispatch attempt. On “Unverified”, check the receiver and the run evidence first so that nothing is delivered twice. A retry recalculates the whole flow from the snapshot.
   While the service switches over, a flow finishes on the runner host where it started. If the host is lost, the run is marked “Unverified” and doesn’t continue elsewhere. You can confirm an unverified run as successful only with evidence, or abandon it with a reason, and only then run it again. A notification that was refused earlier and never sent can be sent on a retry. One with an unclear state is never resent automatically. If work stays queued too long, ask a platform administrator to look up the reason, such as a draining, offline or busy node.
6. “Storage and cleanup” shows storage usage. A warning appears when usage, including reservations, reaches 80%, and new resources are limited from 95%. Lock the reports you must keep, then preview the cleanup. A preview is valid for ten minutes, and you must preview again if references or policies change. Only copies stored by Husky are removed. The original projects and GitLab artifacts stay as they are.

On a desktop, the button at the left of the top bar collapses the sidebar, and Husky returns to the home page of the current workspace.
