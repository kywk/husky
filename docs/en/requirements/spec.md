# Husky product specification

English | [繁體中文](../../requirements/spec.md)

With Husky, a team plans tickets, checks the version in each environment and releases, on a self-managed GitLab. One main ticket stands for one business project. Services in the same workspace share the ticket number, and each repo is built, approved and released on its own. [Product terms](../../../PRODUCT.md) and [interface design](../../../DESIGN.md) (Traditional Chinese) · [Architecture](../architecture/overview.md) · [API contract](../../api/README.md)

## End-to-end acceptance

These scenarios follow the ticket `COM-248`. The acceptance criteria of every section apply. The default flow is only one configuration of the [configurable release lines](#configurable-release-lines).

| Action | Observable result |
| --- | --- |
| Sign in, connect CMS, Staff and CRM, and push a branch of the same ticket in all three repos | Each service has its own source card, and the cross-service page lists one ticket. Tickets with the same number in other workspaces are not merged. See [AUTH, AC-01 to 02](#7-acceptance-scenarios) and [TW-AC01](#tickets-interface-and-company-ldap-specification). |
| With all three services deployed to DEV, move the CMS card to SIT | The board shows the plan first. If the build conflicts, the blocked step is marked and the environment version stays the same. After a verified deployment, the cross-service page shows CMS in SIT and the others in DEV. The home page lists the tickets each environment actually contains, and one ticket can appear in several columns. See AC-03 to 08 and [CC-AC02 to 05](#control-center-delivery-specification). |
| Add CMS to a UAT batch, approve it and release it to production | Only the approved SHA and immutable artifact are released. If the contents or base drift, verification is needed again. An unclear external result is checked first. The archive traces tickets and deployment evidence, and the progress of Staff and CRM doesn’t block CMS. See AC-09 to 11, [release recovery](#release-recovery-and-query-performance) and [release governance](#hardening-and-release-governance-specification). |

The optional [workspace plugins](../../requirements/plugin-pipelines.md) and [high availability](../../requirements/service-ha.md) (Traditional Chinese) are off by default. Follow-up flows run on a single runner, and their results don’t affect deployment, approval or promotion. [Refactoring acceptance](../../requirements/refactoring.md) (Traditional Chinese) covers regressions of existing behavior and public contracts.

## 1. Boards, identity and visibility

- A workspace is the data boundary of a team. Each board is bound to one repo on a self-managed GitLab. Users choose a workspace first, then switch between its visible services. A service is identified by platform instance and repo ID, so that a renamed path doesn’t create a second binding. One board controls the deployment of a repo.
- A global administrator can set the workspace’s GitLab instance, an optional group and whether to include subgroups, and choose public access, an access token or a server credential reference. Connecting a service searches and pages through the projects visible to that connection, and creates the board with the GitLab project ID and path. New credentials of the workspace connection apply to the boards of the same instance that use it. Pasted tokens are stored encrypted.
- Core deployment features use named sign-in and a global management policy. Every member admitted to the deployment can manage all workspaces, repo boards and cards. A workspace still defines which resources belong together and what a query covers. The backend decides in one place what a user can do with a resource, which leaves room for workspace membership, GitLab repo visibility and limits on moving cards later.
- The development admin token is only for development environments that explicitly turn it on. Named sign-in, switching and acceptance follow the next section. GitLab service credentials, webhook secrets and runner verification each keep their purpose.
- The default release line goes from the shared LOCAL inbox through DEV and SIT to UAT, then to production. UAT can have several acceptance batches (called release lists below, such as `release/20261205`) that share one physical target. The position of a card is what people want deployed. The actual deployment result, build progress and pipeline link are shown separately.

### 1.1 Named sign-in and global management

- In a company deployment, `ldap` mode has the API verify accounts and passwords against the company directory over LDAPS or StartTLS. The development mode is `development`. See the [session contract](../api/session.md).
- Specify an admitted group, or explicitly admit every account that the directory verifies. Signing in gives global management rights over all current and future workspaces, connected repos, deployment templates, board and card settings, card moves, retries, UAT approvals and production releases. Core features need no role per workspace and no personal GitLab account. Optional plugins decide available actions by the [plugin permission contract](../api/plugin-pipelines.md). Every action still has to follow business rules such as revisions, ownership of resources and approved candidates.
- Each person has a stable Husky user ID, bound to the issuer and subject in the directory. The same person stays traceable after a change of display name or email. Accounts from different sources are never merged automatically because of the same name or email. Moving to another source needs identity verification and keeps a record of the binding. History of the development administrator keeps its original name.
- From a deployment under a subpath, the browser can sign in, reload, return to the original page and sign out. After signing out or when the session ends, protected APIs return 401. A deployment must define the longest time between a suspension at the identity source and the end of existing Husky sessions, and must be able to revoke every session of a user. If the sign-in source is unavailable, Husky doesn’t fall back to the development administrator or a local account of the same name.

## 2. Branches and the ticket lifecycle

- Board settings include the base branch (`main` in the examples below, decided by the [template and board settings](../api/deployment-templates.md) on connection), the ticket branch patterns (initially `ticket/*`) and the rule for ticket numbers. For example, `ticket/PAY-123-web` and `ticket/PAY-123-api` in two repos both give `PAY-123`. If extraction fails, a card is still created, shown as unidentified with its full branch name.
- The first push of a matching branch creates a card in local with the repo, branch, current SHA, ticket number and update time. A branch has at most one active card on a board. Later pushes update the card and queue builds for every active assignment they affect. LOCAL only updates information. Husky receives remote events through GitLab webhooks. The first version needs no hook on developers’ machines.
- Reordering a card, moving it to another column or removing it from a list atomically updates its position and the versions of the affected lists, and records who did it, when, and the source and destination. A conflicting move asks the user to load the latest order. An empty list is still recalculated and deployed without the removed tickets. Developers can always move a card with a missing branch back to local.
- Husky receives branch deletion events and also scans remote branches at a configurable interval. A missing branch is marked as deleted and its history is kept. If the card is still in a list waiting to be built, the build stops at that card and asks to move it or restore the branch. If GitLab can’t be reached, permission is missing or not all pages were read, a sync problem is shown and everything stays as it was. A scan also picks up new branches and updates that were missed. Archived content is read-only.

## 3. Builds and deployment

This table shows the default build dependencies. Custom lines take their upstream from the stage settings, and scheduling is per physical target.

| Target | Starting version | Then merged in order |
|---|---|---|
| release → UAT | main in the snapshot | Ticket SHAs of the release |
| sit → SIT | main in the snapshot | The build SHA last confirmed in UAT, then the SHAs of the sit tickets |
| dev → DEV | main in the snapshot | The build SHA last confirmed in SIT, then the SHAs of the dev tickets |

- On first use, with no upstream deployment confirmed, main alone can be the base. If something was deployed externally but its version can’t be confirmed, it is shown as unverified, and inheritance is allowed only after it is matched. If the state of an environment is known to be unclear, builds that depend on it wait for the check.
- A push, a moved card, a new order and a successful upstream deployment can all request a rebuild. Both the source and destination lists are included, except local, and upstreams go first. When a card moves from DEV to SIT, DEV is rebuilt on the new SIT only after SIT succeeds. If SIT fails, DEV keeps its last successful version and shows that it is waiting for SIT. A change of the current version in UAT or SIT passes on to SIT and DEV in turn.
- Each list waits 10 seconds after its last change and collects changes for at most 60 seconds from the first. Both are configurable. The request is then released, and still depends on upstreams and the environment queue. Waiting requests of one list can be merged, while requests of different releases stay separate. On one board, each physical target has at most one deployment at a time, and independent targets can run in parallel. Releases use UAT in the order they are ready.
- Each build takes an immutable snapshot with the run ID, source list version, main SHA, the ID and SHA of the successful upstream deployment, and the order and SHAs of the cards. From the main SHA it creates a unique `preview/<target>/<run-id>`, such as `preview/release/20261205/42`. It merges in snapshot order and stores merged, conflict or not processed for each step. Merging the upstream is its own step. The first conflict stops the build, shows the blocking card or upstream, and starts no deployment. After it is resolved, a new snapshot is tried. A SHA already in the base counts as included.
- CI runs with the final SHA only after all merges are done. The pipeline ID, source SHA, immutable artifact ID and deployment result are stored. Before deployment, Husky checks again whether the plan is outdated, and marks it as superseded if so. Work that has started deploying gets a definite result first, and changes in the meantime wait for the next round.
- After a deployment is confirmed, the same SHA is published to the configured success branch, by default `husky/dev`, `husky/sit` or `husky/release/<identifier>`, which can update an existing fixed branch. The preview is then cleaned up. Updates are limited to refs that Husky manages. If the fixed branch can’t be updated, the state is deployed with the branch sync pending, and the sync is retried by run ID. The immutable deployment record still identifies the real version. Branches managed by Husky never trigger ticket webhooks or a second automatic deployment.
- Duplicate or out-of-order webhooks and pipeline reports, and worker restarts, are deduplicated by event or job ID and checked against the platform. After a timeout with an unknown result, the existing pipeline and deployment are looked up first, to avoid deploying twice or replacing a newer success with an old result. Every failure keeps its reason, the failed step and what can be done.

## 4. UAT deployment, acceptance and production release

- “UAT deployment details” on the board shows the UAT version of the service: release, run ID, SHA, artifact ID, deployment time and pipeline. The release list shows marks such as “UAT current #3”. If the list was changed, “#4 waiting to deploy” can appear beside it. Without a successful deployment, an empty state is shown.
- After A succeeds and B starts to deploy, the dialog shows A as last successful and B as deploying. The current mark moves only when B succeeds. If B fails and the environment is confirmed to still have A, both A and the failure of B are shown. If B may have changed the environment and the result can’t be confirmed, the UAT state is unverified with A as last successful, and the target waits for the check. After a list is archived, the dialog still traces the last successful version.
- A UAT approval records the person, time, release, run ID, final SHA and immutable artifact ID, and covers only the identifiable current candidate in UAT. A new candidate needs its own verification. A production release uses an approved candidate that still matches the contents of its release. Another release using UAT doesn’t change earlier UAT records.
- Before a release, Husky compares main with the candidate’s base, atomically checks the expected main SHA and fast-forwards main to the verified candidate SHA. If the base differs or main moves during the check, the release goes back to building, UAT deployment and acceptance. The production flow uses the verified artifact. If the repo requires a production deployment job, the job must report the same artifact. The release is archived only after main is updated and the required production steps are done. If main was updated and a later step fails, the release can be retried and continues from the unfinished step.
- An archive contains the release, all cards in order, branches and SHAs, the base, candidate SHA, artifact, who approved UAT and who released, times, and pipeline and deployment IDs and links. It is stored in PostgreSQL, and the release list stays readable after ticket branches are deleted, fixed branches are rewritten or platform links stop working.

## 5. Ticket summary in a workspace

A query by workspace and ticket number lists each repo the user may see, with its branch, card position, latest build and deployment progress, failed step, production releases that include it, and links. If a repo has several matching branches, they are listed separately so that no progress is hidden. The summary uses the same authorization as boards. A ticket that doesn’t exist and one that exists only in repos the user can’t see return the same empty result.

## 6. Implementation boundaries

Husky uses a modular Go backend, a separate frontend and PostgreSQL. The Git platform interface covers parsing and verifying events, listing branches, reading SHAs, creating and updating refs, merges and conflicts, looking up pipelines and environment deployments, and repo visibility. The self-managed GitLab implementation comes first, and a substitute verifies the flows above it. GitHub remains an extension point. Application state, pending work, immutable snapshots, environment pointers and audit records must survive a restart. If hooks in repos are needed later, executables for macOS, Windows and Linux will be provided.

## 7. Acceptance scenarios

| ID | Action and observable result |
|---|---|
| AC-01 | Create boards in two workspaces and switch between repos. Boards with default settings show LOCAL, DEV, SIT and their own UAT batches in order, and no cards or deployment records from the other workspace. List projects with the workspace’s GitLab group and token, choose a repo and create a board. Connecting it again is refused. |
| AC-02 | Push branches that do and don’t match the default and custom patterns. Matching ones first appear in local, and sending them again keeps one card and starts no pipeline. After moving to dev, another push queues only the new version for dev. |
| AC-03 | Drag a card from DEV to SIT, then change the order. The position and order are saved at once, both source and destination are recalculated, and removing the last card still updates the contents. Submitting an outdated order shows a conflict. |
| AC-04 | Simulate several changes and 60 seconds of continuous changes to verify the 10-second debounce, the 60-second limit and merging within a list. Restart the worker during a deployment and resend reports. The environment has only one deployment, and newer requests still complete. |
| AC-05 | Build three cards in order with a conflict on the second. The first is merged, the second shows the conflict, the third is not processed and nothing is deployed. After the branch is fixed, a new run succeeds and the earlier result stays available. |
| AC-06 | Cause a CI failure, a deployment failure and a success. Only the success publishes the fixed ref. If publishing fails, the SHA after the sync equals the deployed SHA, with no second deployment. |
| AC-07 | Queue A and B for the same UAT, and observe four states: A succeeded, B deploying, B succeeded, or B unclear. A new candidate and the old current version of one list can appear together, and an old report can’t change the current one. |
| AC-08 | After B replaces A, SIT is built from main with the successful SHA of B and the SIT cards, and DEV with the new SIT result and the DEV cards. Changes that only A had disappear. If the upstream fails, the downstream shows that it is waiting. |
| AC-09 | After approving candidate #3 in UAT, change a ticket or advance main. The release is blocked and needs verification again. Without drift, production uses the SHA and artifact of #3. Interrupt it after main is fast-forwarded. A retry completes the same release. |
| AC-10 | After archiving, delete branches and rewrite the fixed ref. The original ticket order and versions stay available. Simulate a missed deletion event and an interrupted GitLab query. Only a branch confirmed missing is marked. |
| AC-11 | One ticket spans three repos, in DEV, with a conflict in SIT, and in UAT. The summary shows each on its own row with links to the details. For an identity that sees only two of the repos, the summary and count include only those two. |
| AC-12 | The development administrator can move cards. As a simulated regular member, query a repo without permission, a run of another workspace, an archive and a summary directly. The backend restricts each of them. Run the same contract scenarios with GitLab and with the platform substitute. |

The partial visibility scenario of AC-11 and the restriction policy of AC-12 keep using substitutes, as a regression contract for future authorization. The criteria below cover real users of the version with named sign-in.

| ID | Action and observable result |
| --- | --- |
| AUTH-01 | Sign in from the sign-in page with an LDAP account that the deployment admits. A disabled entry point can’t create sessions, and company accounts not admitted to Husky can’t get in. |
| AUTH-02 | Sign in from `/husky/` and from a deep link to a board, return to the original page and reload. Management APIs return 401 for anonymous, expired and signed-out sessions. Forged cross-site writes and invalid sign-in origins are refused. |
| AUTH-03 | Two named members without workspace membership or a personal GitLab account can both create workspaces and manage each other’s repo boards, templates, cards and deployments. Both can use a new workspace at once. Direct addresses, summaries, counts and buttons match the permissions of the management API. Mismatched resources from another workspace and outdated revisions are still refused. |
| AUTH-04 | Two people each move cards, approve and release, and the records show who did what. Old records stay traceable after a name change, and a different external identity with the same email can’t take over someone’s history. |
| AUTH-05 | After a suspension, new sign-ins are refused, and existing sessions end within the time agreed for the deployment. After a revocation, the next request is refused. Named mode refuses the old development token. Webhooks and runners still have to pass their own machine verification. |

For multiple environments, shared targets and repo overrides, see the [release line architecture](../../architecture/deployment-lines.md) (Traditional Chinese).

## Configurable release lines

The Chinese interface calls them 「發佈線」, and the Chinese API and architecture documents 「部署線」. In English, both are “release line”, and API names use `deployment-lines`. Each board is still bound to one repo, and local is the shared inbox for source cards. A release line has a name, a stable ID and ordered stages. A tracking stage doesn’t deploy. A deployment stage names a physical target and its build sources. A production release goes through the existing approval, main fast-forward and archive. Build dependencies and the direction in which people promote are set separately.

| Acceptance | Observable result |
| --- | --- |
| DL-01 Upgrade and compatibility | Old and new boards both have the default flow and keep active cards, order, release batches, evidence of successful deployments and archive links. |
| DL-02 Settings | Create a production line and an internal test line, add staging and remove stages. Duplicate IDs, invalid targets, circular dependencies and removing a stage with assignments are refused. Settings have revisions and a check for concurrent updates. |
| DL-03 Assignments | One source card can be in several destinations, and dragging changes only the chosen position. A set of assignment changes is atomic, and sending it again doesn’t duplicate it. A push updates every active assignment it affects. |
| DL-04 Deployment | Each build fixes the settings version, base, card SHAs and order. Merging is in order and stops on a conflict. A shared physical target runs one line at a time, and independent targets advance on their own. |
| DL-05 Several targets | A confirmed candidate can go to different targets with the original SHA and immutable artifact. Success, failure and retries are recorded per target. One failure can be continued on its own. |
| DL-06 Board and summary | The board can switch lines, show the current version and its source, edit settings and choose several destinations. The ticket summary lists progress and failures on each line of every visible repo. |
| DL-07 A/B | Two deployment slots each record their version and deployment result. A traffic share is shown only with external routing data that can be checked. Husky doesn’t estimate traffic or change live weights. |
| DL-08 Isolation and recovery | Every action is authorized by the same workspace and repo. An outdated write returns 409. A restart doesn’t trigger CI again for work already sent. |

### DL-09 Workspace templates, repo environments and Git branches

- Workspace administrators maintain versioned deployment templates with release lines, stage names, physical environments, success branches, and the repo’s base branch and ticket branch patterns. Each workspace has its own authorization, storage and versions.
- A new repo can get independent settings from the template of its workspace. An existing repo changes only when a specific version is explicitly applied, and changing a template doesn’t deploy every service. Applying checks the repo’s current revision and active assignments. The template version used is traceable, and each repo can be adjusted afterwards.
- The success branch of a physical target can be any valid branch name in the repo, such as deploy/staging for staging. The display name, physical environment and Git branch are set separately. Work still happens on an isolated preview, and the success branch is updated with the branch name and SHA fixed in the snapshot only after the deployment is confirmed. By default, the existing husky/dev, husky/sit and husky/release/<batch> stay. Writes that collide with main or the base branch, a ticket branch, a preview or another target are refused. The production fast-forward of main happens only through approval.
- To accept this, apply one template to two repos in a workspace, then change the environment and branch of one. Each deploys to its own branch, and the other repo and old runs are unaffected. Another workspace can’t read or apply the template.

## Release recovery and query performance

These criteria add to AC-01, AC-07, AC-09 to AC-12 and DL-09. Delivery follows the [implementation plan](../../tracking/implementation-plan.md) (Traditional Chinese), and interfaces and error formats the [recovery contract](../api/recovery-and-reads.md).

| ID | Action | Expected result |
| --- | --- | --- |
| RR-01 | After the main fast-forward, GitLab clearly refuses to create the production pipeline. Restart the worker, fix the CI settings and retry the same release twice. | The page shows why it failed and offers a retry. The original approval, SHA and artifact are kept, and only one production deployment attempt is added. It is archived once, and the next batch can be released. |
| RR-02 | GitLab accepted the request but the response was lost, or the deployment evidence can’t be read for a while. Restart before it is checked. | The job stays unverified and shows why. The pipeline is found by the original operation ID, and the verifiable result is stored. The target stays reserved until then, and repeated reports don’t dispatch again. |
| RR-03 | A scan fails, then succeeds. Also simulate a temporary failure of the API that reads the sync status. | The board keeps its cards and shows the sync problem and, if available, the last success. After recovery, resolved problems are cleared. If the status can’t be read, the board says that it can’t be confirmed right now. |
| RR-04 | One ticket spans three repos with several branches, several targets, archive-only data and data without runs. Query it with an identity that sees only some of them. | Every field matches the existing summary, including order, deployment evidence and links. With the same visible boards, more cards or assignments don’t change the number of SQL round trips for the summary. |
| RR-05 | Open the build history or archive page directly on a cold start, stay for 60 seconds in the foreground, then switch to the board. | The first two pages never GET the full board. After switching, the board gets the latest revision, dragging, revision conflicts and deployment updates. |
| RR-06 | Browse more than two pages of archives with releases published at the same time, deleted branches and snapshots in the old format. Open an item on the third page directly from a ticket link. | Paging has no gaps or duplicates. Only summaries load first, and the full snapshot is read when it is expanded or opened by link. Authorization follows the board, and the existing full list API still works. |
| RR-07 | In release line or template settings, enter success branches that are equal or have a conflicting path prefix, and save. | The message, in the language of the interface, names both targets and the conflicting branches, and the draft is kept. It can be saved after a correction. |
| RR-08 | Search, page and select with the real GitLab adapter and the substitute. After listing, move the project out of the group or change the revision of the workspace connection. | HTTP behavior and permissions are the same. After another check, an outdated or out-of-scope connection is refused and no board is created. |

## Control center delivery specification

For data sources and consistency, see the [control center contract](../api/control-center.md). For visuals and interaction, see the [design guide](../../../DESIGN.md) (Traditional Chinese).

| ID | Scenario and observable result |
| --- | --- |
| CC-AC01 | From the sign-in page, the Go API verifies a company LDAP account directly, then returns to the original deep link. The menu lists the available workspaces, marks the current one and remembers the last visible one. Switching changes the title, services, queries and settings together, and late responses from the previous workspace don’t overwrite the page. If access is lost, the user returns to a visible entry point. Signing out clears the session. AUTH-01 to 05 apply. |
| CC-AC02 | Each row of the home page is a visible repo board and each column is LOCAL or an environment. A cell shows the total of distinct tickets and up to five ticket numbers. From the sixth, `...` opens the full contents for that service and environment. LOCAL shows tickets not deployed yet. Deployment columns use the contents of the verified current version, and an unclear version is marked as unverified. Alerts at the bottom open the card or run. |
| CC-AC03 | One ticket number in a workspace takes one row. Accept it with COM-248 across CMS, Staff and CRM: CMS is in SIT, and Staff and CRM are in DEV. Selecting a service opens the card in its repo. The list can show only tickets whose progress differs. Several branches of one ticket in one repo can be told apart by expanding the summary. “Multiple projects” means several main tickets in parallel. |
| CC-AC04 | The top of a service board shows the board name and repo, with icon tabs for the board, environments, builds, archive, activity log and connection. Several lines, multiple assignments, release batches and order are kept, with smooth pointer dragging and keyboard moves. A 409 on a write can be reloaded. After a canceled drag or a failed write, the position confirmed by the server is shown. Dragging changes only the plan. |
| CC-AC05 | Double-clicking a card, or using the keyboard or touch, opens its details, where people can read and write named comments in order, see the run, step and files of its merge conflicts, and find the GitLab MRs that target this repo branch, with their source branches, state and links. Comments remain after a reload. MRs that can’t be read look different from zero results. GitHub PRs are left for a future provider. |
| CC-AC06 | Each node of the release line diagram shows the stage name and its physical target, and tracking nodes show “Ticket tracking only”. Editing a name or target updates the draft and diagram together. After a stage is deleted and saved, its deployment target still exists. With active assignments or release batches, or only one stage left, the reason why it can’t be deleted is shown, and the backend checks independently. Templates, connection and branch patterns, order and revision conflicts keep working. |
| CC-AC07 | The column and the deployment records open the settings of the same physical target, with the environment, success branch, CI trigger, deployment job and artifact paths. LOCAL only tracks. Targets other than production can be triggered after a build or by dispatching a verified candidate, and production needs an approved release. Each action can be traced to its run, candidate, SHA, deployment evidence and archive. Failures, unverified results and retries follow the existing flows. |
| CC-AC08 | A CI job uploads required files to Husky, and the original content can be downloaded and its digest verified from the matching service, environment, run and version. Repeated uploads, mismatched content, failed uploads, expiry and access from another workspace all have testable results. Receiving a file and a successful deployment are recorded separately. |
| CC-AC09 | A target can add, change and remove several outbound webhooks. Each endpoint selects at least one event (merge failed, deployment failed or deployment succeeded). Only matching endpoints are notified. A failing endpoint can be tracked and retried, and doesn’t affect other endpoints or the release. |
| CC-AC10 | On a desktop and a narrow screen, return home from the brand, switch workspaces, open a card from an alert, check the real environment after dragging a card, follow progress across services, then work on a draft in the settings. Verify the keyboard, focus after closing, reduced motion, form alignment, scrolling inside the matrix, and empty data, errors, signing in again and old addresses. Also verify the data with the real API, PostgreSQL and a controlled CI. The local state of a prototype is not evidence of integration. |

### Consistency across pages and acceptance of a rebuild

Replay it with the [two-workspace test data](../../api/control-center-cc01.json) and the [matrix contract](../api/control-center.md). The paths below are relative to the mount point of the application and keep the subpath. The root of a workspace is `/workspaces/:workspaceId`, and the root of a service is `boards/:boardId` under it.

| Scenario | Required result |
| --- | --- |
| Workspace home and `tickets` | The home page reads the overview of the whole workspace at once. The list of a cell has 5 tickets per page, and the cross-service list 25. Permissions and “Only show differences” are applied before counting and paging. Later pages keep the original snapshot and cursor, and a new filter starts at its first page. |
| A snapshot expires or the accessible services change | Old data is not continued, and a message asks to reload. If the scope changed, content that is no longer accessible is hidden and the visible scope is read again. If a page simply fails to load, the pages already read stay and it can be retried. After switching workspace or signing out, no cache of the old workspace is shown. |
| `tickets/:ticketKey` and deep links to a board | A ticket link opens the summary. With a source card, `?card=:cardId&detail=1` opens its details in the service. A valid `line` has priority. Otherwise, the first assignment that matches the card and the optional `assignment` is chosen in release line order, or the first line if none matches. Without release lines, a message is shown. |
| Related services of a release batch | Only other services visible in the workspace are listed, with one entry per ticket and service. With an active branch, older archives of that pair are left out. Without one, archives that meet the production deployment and rollback conditions are used. Deployed, not deployed and unverified are distinct. This summary doesn’t block releases, and doesn’t replace the parallel slots on the cross-service page. |

## Hardening and release governance specification

This section has the product behavior and acceptance criteria of the HD phase. For mechanisms, see the [architecture](../../architecture/hardening-and-governance.md) (Traditional Chinese), and for endpoints and settings, the [governance contract](../api/governance.md). The existing AC, AUTH, DL, RR and CC-AC still apply. Where they conflict, this section takes priority.

### Confirmed product decisions

| Topic | Decision |
| --- | --- |
| Rollback | Only deploys again an artifact that went live successfully before, without changing main. The board shows that production is behind main, and the next release must deal with it explicitly. |
| Release responsibility | A board can require that the approver can’t also release. The global management policy stays, with no role system. A deployment can enforce the rule on every board. |
| Hotfix | Can go first in the queue. Can’t skip UAT deployment and approval. |
| Delivery of Husky | Internal GitLab CI and Docker Compose are the main path. GitHub Actions are included as an open source example. |

### Derived rules

| Topic | Rule |
| --- | --- |
| Rollback and restrictions | Freezes and the two-person rule don’t apply to rollbacks. A reason is required, and an audit record and notification are kept. |
| Freeze | Blocks new release jobs. Jobs in progress can be resumed. Only hotfix batches can override it, with a reason and always with two people. |
| Stuck release | If main was fast-forwarded and the production deployment definitely failed, the deployment can be abandoned to free the board. No archive is created. |

### Security and resilience

| ID | Action | Expected result |
| --- | --- | --- |
| HD-AC01 | Use a server reference that isn’t allowlisted, or a reserved name, in workspace or board settings. Also trigger a scan and a build with such data from before the upgrade. | A write returns 400 and isn’t saved. Existing data is refused when used, with a recognizable sync problem. In both cases the value isn’t read and no external request is sent. |
| HD-AC02 | Enter a GitLab host that isn’t allowlisted. Run `husky-config check`. | Writes, project lists, scans and Git operations are all refused. The command lists the missing names and hosts and prints no secret values. |
| HD-AC03 | Start in LDAP mode without an admitted group or open admission, then with an admitted group. Check the response headers. | The first fails to start and names the required setting. The built-in pages and API carry CSP, `frame-ancestors`, `nosniff` and Referrer-Policy, and HTTPS deployments HSTS. Every page works. |
| HD-AC04 | Try a wrong password more than 5,000 times, wait for the limit to end and sign in with a valid account. Then tamper with the session cookie and test the cleanup of expired sessions. | 429 once the limit applies, and signing in works after it ends. Tampered and expired sessions are refused, and records past their retention are removed. AUTH-02 applies. |
| HD-AC05 | Deploy a new version while an old tab is open and change page. Simulate a component that throws. Stay on the overview for more than 5 minutes. | A message offers a reload instead of a blank page, and other navigation still works. The overview and cross-service pages show the time of the data and suggest a reload when it is old. |

### Delivery and operations

| ID | Action | Expected result |
| --- | --- | --- |
| HD-AC06 | Trigger CI once on the internal GitLab and once on GitHub. Make a PostgreSQL integration test fail on purpose. | Both run the same scripts. Integration tests really run and aren’t skipped. A failure blocks publishing the image. The repository has no internal addresses or secrets. |
| HD-AC07 | Follow the documentation to install with Compose, upgrade by one version and switch the image back. | The service works, and data and artifacts are kept. The limits of irreversible migrations and the backup steps are documented. |
| HD-AC08 | Stop the worker, cause GitLab connection errors and let due work pile up. | The health check fails. The metrics show the age of the oldest due work, the number of releases in each phase, GitLab errors and the delivery backlog. |
| HD-AC09 | Deploy with an embedded and with a separate worker. Upgrade with old settings. | Both modes complete the deployment flow. Old settings behave as before and log a deprecation warning. |

### Performance

| ID | Action | Expected result |
| --- | --- | --- |
| HD-AC10 | With the Git cache on, build and release the same repo repeatedly, rename the project and damage the cache files. | From the second time on, past objects aren’t transferred again. The resulting SHA is the same as without the cache. Renaming works, and a damaged cache is rebuilt. The cache has no credentials. |
| HD-AC11 | Release four boards at the same time, with one Git step taking more than 45 seconds. Restart the worker midway. | The other three don’t wait for it. The long step finishes within the configured timeout. Nothing is dispatched twice after the restart. |
| HD-AC12 | Measure with 50 boards, 5,000 active cards and 20,000 deployment records. | p95 is at most 1.5 seconds for the overview and ticket index, and at most 300 milliseconds for reading a board. Responses are compressed, and an unchanged board returns 304. If a limit is exceeded, include an analysis and the numbers after improvement. If the real scale differs, adjust the numbers by HD00. |

### Release governance

| ID | Action | Expected result |
| --- | --- | --- |
| HD-AC13 | Approve, release, change the policy and freezes, and roll back. | The board’s activity log shows the person, time, action and reason, without secrets. |
| HD-AC14 | Turn on the two-person rule. A approves and tries to release, then B releases. Enforce the rule for the deployment and try to turn off the board’s switch. | A is refused with the reason, and B succeeds. The archive records the policy of that time. While enforced, the switch is disabled and the API refuses independently. Boards without the rule behave as before. |
| HD-AC15 | Create a freeze, then release a regular batch and a hotfix batch. Resume a job whose main was fast-forwarded before the freeze. | The regular batch is blocked and shows when the freeze ends. The hotfix needs a reason and a second person. The resumed job can finish, and a rollback can run. |

### Incident handling

| ID | Action | Expected result |
| --- | --- | --- |
| HD-AC16 | Abandon a production deployment that definitely failed. Also try it while the result is unknown. | After the first, the board can create a new release, the list and cards stay, there is no archive, and the batch can be released after it is built and approved again. The second is refused. |
| HD-AC17 | Roll back to the previous version from the archive. Meanwhile, restart the worker, let one attempt fail and retry it, and have another person request a release. | main stays the same. The current production version and its tickets return to the old version. An attempt is dispatched only once. The failure appears in the overview. Releases are refused during the rollback, and the notification is marked as a rollback. |
| HD-AC18 | After a rollback, release with the original approval. Then approve again and release with a note. | The original approval is refused. With a note, the release works, and its success lifts the hold. A rollback that failed before dispatch creates no hold. |
| HD-AC19 | With two batches waiting in the UAT queue, mark a third as a hotfix. | After the current deployment finishes, the hotfix goes first. It still needs UAT deployment and approval. The order is the same for legacy lists and configured release lines. |

### Collaboration

| ID | Action | Expected result |
| --- | --- | --- |
| HD-AC20 | One ticket spans three services, one of which hasn’t reached UAT. Open the release page of another. | The highest confirmed environment of each service is listed, with a notice for the one that isn’t there yet. The release isn’t blocked, and boards that aren’t visible don’t appear. |
| HD-AC21 | Set up Slack and Teams endpoints and trigger a successful deployment, a failed one and a rollback. | The messages are readable. The API and pages never return the chat URL. Retries and delivery records follow CC-AC09. |
| HD-AC22 | Rename a field of a Go response without changing the frontend type. | The type check in CI fails and names the field. |

## Tickets, interface and company LDAP specification

This section has the product behavior and acceptance criteria of the TW phase. For the architecture and flow diagrams, see the [architecture](../../architecture/ticket-ux-ldap.md) (Traditional Chinese). For endpoints, settings and migration numbers, see the [contract](../api/ticket-ux-ldap.md) and the [session contract](../api/session.md).

### Confirmed product decisions

| Topic | Decision |
| --- | --- |
| Ticket metadata | Git branches still create cards. Ticket titles and notes can be edited per workspace, and an external issue link template can be set, such as `https://jira.example/browse/{ticketKey}`. Read-only sync from external systems remains an extension point. |
| Ticket lifecycle | Orphan cards whose branch was deleted can be archived by hand, with an audit record. After `ticket_key_pattern` changes, the ticket numbers of existing active cards can be recalculated, but not overwritten freely by hand. Authors can edit and delete their card comments. |
| Collaboration across services | Services still release independently. The release page keeps its notice about progress in other services, without blocking. The overview, cross-service page and release notice also show ticket titles and external links. |
| Company LDAP | The OIDC module, routes and dependencies are removed. Only `ldap` and, for development, `development` remain. LDAPS or StartTLS is required, with configurable attributes and filters that work with Active Directory and OpenLDAP. |
| Admission and authorization | Admission stays fail-closed: at startup, set the DN of an LDAP group that may sign in, or explicitly admit everyone. After signing in, the global management policy continues in this phase, with the two-person rule and audit. Interfaces for workspace or role permissions are kept for later. |
| Leaving a stuck rollback | A rollback with an unknown external result can be abandoned by hand, with a reason and an audit record, which unlocks releases on the board. |
| One model for both flows | Default and custom flows both use release line assignments to decide what is built and released. Existing lists keep [compatibility](../../tracking/handoff/TW11.md) (Traditional Chinese) for source card order, batches and history, and don’t calculate members separately. |

### Tickets

| ID | Action | Expected result |
| --- | --- | --- |
| TW-AC01 | Set an external issue link template with `{ticketKey}` in the workspace. Edit the title and notes of ticket `COM-248` in the card details or on the ticket page. Then look at the home page, cross-service progress, cards on the service board and related services on the release page. | All four show the new title, and the ticket number has the right external link. Without a template there is no link. Templates other than `http` or `https`, such as `javascript:`, are refused. One ticket shares its title and notes across services. |
| TW-AC02 | Delete a remote branch in GitLab and let a scan confirm it. Select “Archive orphan card” in the card details and enter a reason. Also call the archive API for a card whose remote branch still exists. | The card with the missing branch leaves the active board (`archived_at` is set), pending work of the affected lists is cleared and the activity log has an entry. The card whose branch exists returns 409. |
| TW-AC03 | The board’s `ticket_key_pattern` didn’t match some branches, so their cards are unidentified. Change the rule and trigger a recalculation (preview or apply). | Active cards that match the new rule get the new `ticket_key`. The overview and cross-service progress reflect it at once, and the activity log has an entry. Archived snapshots don’t change. |
| TW-AC04 | A posts a comment on a card and edits it. B tries to edit and delete it. Finally, A deletes it. | A’s edit works and shows when it was edited. B gets 403. After A deletes it, the comment is hidden or marked as deleted, and stays so after a reload. |

### Interface and design alignment

| ID | Action | Expected result |
| --- | --- | --- |
| TW-AC05 | Open the deployment target dialog from the column settings, the environments page and the physical targets of release lines. Also look at the dialog for creating a workspace, the 404 page and the dialog backdrop. | Every entry point opens the same deployment target dialog with three icon tabs (environment and CI/CD, artifact downloads, external webhooks). The whole site uses the deep blue scheme A with no remains of the old dark green and off-white, and respects `prefers-reduced-motion`. |
| TW-AC06 | Enter a ticket number in the search field at the top of the home page and the cross-service page. Filter cards on a service board by ticket number, by branch and with “Only show issues (conflicts or deleted branches)”. | The search goes directly to the ticket page. The board filters at once and shows the count, and clearing the filter restores all columns. |
| TW-AC07 | Follow a card link from the cross-service or ticket page to the board. In the card details, use “Move card” and “Deploy to multiple” and edit the ticket title. | Card links behave the same everywhere and open the details. After a move, the board and details update together. A revision conflict still offers a reload. |
| TW-AC08 | Reload the home page. Select the backdrop of any `<dialog>`. Copy the webhook path in the connection settings. Look at the time zone note in the freeze form. In the activity log, builds and archive, go to the second page and select “Previous page”. | Reloading the home page doesn’t clear the matrix. The backdrop closes the dialog and restores the focus. The webhook path is copied with one click. The freeze form states the local time zone. Cursor paging moves back and forth correctly. |

### Company LDAP sign-in

| ID | Action | Expected result |
| --- | --- | --- |
| TW-AC09 | Start with LDAP settings that have no admitted group and don’t admit everyone. Start with plain `ldap://` without StartTLS. Run `husky-config check`. | The first two fail at startup and name the missing or invalid setting. `husky-config check` checks that the LDAP settings are complete and the server can be reached, without printing secrets. |
| TW-AC10 | On the sign-in page, submit a valid company LDAP account and password, with Active Directory `objectGUID` and OpenLDAP `entryUUID` settings. Verify the return to a deep link, writes with CSRF, a reload and signing out. | `POST /auth/login` succeeds with the service account search and user bind and issues a `__Secure-husky_session` cookie. The frontend returns to the original page without a full page load. Signing out returns 204 and clears the cookie. Protected APIs return 401 for anonymous and signed-out requests. |
| TW-AC11 | Submit an empty password, an account with LDAP injection characters such as `*)(uid=*))(|(uid=*`, an account outside the admitted groups, and repeated failed sign-ins. | Empty passwords and injection characters are refused. An account outside the groups is refused and gets no session. Error responses don’t reveal whether an account exists. Repeated failures trigger the API limit (429). Sign-in requests with a cross-site Origin are refused. |
| TW-AC12 | Confirm that OIDC (`/auth/callback`, `go-oidc`, `oauth2`) is gone from the code and dependencies, that development mode (`HUSKY_AUTH_MODE=development`) still works on its own, and that LDAP mode refuses the development admin bearer token. | `GET /auth/callback` doesn’t exist. A bearer token in LDAP mode returns 401. In development mode, `GET /api/v1/session` returns `404 {"code":"auth_not_enabled"}` and signing in works. |

### Leaving incidents and operations

| ID | Action | Expected result |
| --- | --- | --- |
| TW-AC13 | Put a rollback into the state where its external result is unknown (`unknown`). Try to release and get refused. As an administrator, abandon the rollback with a reason, then release again. | The new release is blocked before the abandonment. Afterwards the rollback is `abandoned` with the reason and an entry in the activity log, the board is unlocked, and approval and release work, without changing `main`. Abandoning a rollback that is in progress and not unknown, or that succeeded, returns 409. |
| TW-AC14 | Look at [HD00](../../tracking/handoff/HD00.md) (Traditional Chinese) and the [user guide](../guides/user-guide.md). | HD00 has the company LDAP checks. The user guide covers company LDAP sign-in, ticket metadata, archiving orphan cards, recalculating ticket numbers and abandoning rollbacks. |
