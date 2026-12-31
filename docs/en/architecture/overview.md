# Husky architecture

English | [繁體中文](../../architecture/overview.md)

Each repo has one board. PostgreSQL stores what the board intends, build snapshots and deployment records. To confirm the version in an environment, Husky relies on the deployment result and artifact ID of a specific pipeline. For behavior see the [product specification](../requirements/spec.md), and for interfaces see the [API contract](../../api/README.md).

These detailed design documents are in Traditional Chinese:

- Core flows: [release lines](../../architecture/deployment-lines.md), [release governance](../../architecture/hardening-and-governance.md), and [tickets and sign-in](../../architecture/ticket-ux-ldap.md).
- Optional features: [plugin execution](../../architecture/plugin-pipelines.md), and [high availability and recovery](../../architecture/service-ha.md).
- Before you change a module: [module responsibilities](../../architecture/refactoring.md) and [directory structure](../../../.agent-rules/project-structure.md). The [development guide](../guides/development.md) is in English.

## Components and data flow

```mermaid
flowchart LR
    UI["React boards and ticket summary"] --> API["Go API"]
    UI -->|"Account and password (HTTPS)"| API
    API -->|"LDAPS / StartTLS search and bind"| LDAP["Company LDAP / AD"]
    LAB["Self-hosted GitLab"] -->|Webhook| API
    API --> Policy["Identity and authorization"]
    API -->|Writes boards and pending work in one transaction| DB[("PostgreSQL")]
    DB -->|Work and snapshots| Worker["Go worker"]
    Worker -->|Steps and deployment evidence| DB
    Worker --> Git["Isolated Git checkout"]
    Git -->|Preview and fixed branches| LAB
    Worker --> Adapter["GitLab adapter"]
    Adapter -->|Branch scans and pipeline checks| LAB
    LAB --> Runner["GitLab Runner"]
    Runner --> Env["DEV / SIT / UAT"]
```

The API limits queries by workspace and repo, and the worker acts on stored work. All external operations on Git and CI go through the integration boundary, so the adapter can be replaced. Named sign-in ties an issuer and subject to a Husky user, and the Go API manages browser sessions that can be revoked. Under the current authorization policy, every admitted member manages all workspaces and repos, and actions are recorded under the person’s name. The authorization interface can be replaced with a more restrictive policy. See the [session contract](../api/session.md).

## Responsibilities of the control center

| Flow | Responsibility |
| --- | --- |
| Workspace home and ticket matrix | The API limits boards, targets and deployment evidence to the workspace, reads them once and fixes them in a snapshot for later pages. It joins repos by ticket key and computes totals, previews and progress from versions it can prove. [The database folds the history](../../architecture/recovery-and-reads.md#部署歷史的收合). |
| Boards and releases | Every change goes through a board command and a revision check. Planned position and actual result are shown separately. |
| Working on tickets | Comments belong to a service card. The GitLab adapter finds MRs by repo and target branch. If one source fails, the other sections still work. |
| CI artifacts | Files are accepted after the repo, run, candidate and environment match, and downloaded with authorization. Older deployments that have only an artifact ID can still be read. |
| Environment notifications | The worker records an event after it confirms a build or deployment result. Each endpoint is delivered, retried and tracked on its own. A failed notification never runs a deployment again. |

For fields and consistency rules, see the [control center contract](../api/control-center.md).

## From a change to a deployment result

```mermaid
sequenceDiagram
    participant A as Board API
    participant D as PostgreSQL
    participant W as Worker
    participant G as Git and GitLab CI
    A->>D: Store the change and pending work in one transaction
    W->>D: Claim it when due and the upstream is ready, and fix the snapshot
    W->>G: Create a preview branch from the main SHA and merge in order
    alt Conflict
        W->>D: Store the finished steps, the blocked step and the remaining cards
    else Merged
        W->>D: Check the revision and reserve the environment
        W->>G: Run CI/CD with the valid candidate SHA and operation ID
        W->>G: Check the result, artifact and environment
        alt Success
            W->>D: Record the successful deployment
            W->>G: Update the husky fixed branch
            W->>D: Wake the downstream after the sync
        else Failed or unknown
            W->>D: Record a failure or an unverified state, and keep the last success
        end
    end
```

By default, work on one list is released 10 seconds after the last change, and changes are collected for at most 60 seconds from the first one. Different releases queue separately for the same UAT. While an external result is unknown, Husky keeps checking the existing work. A fixed branch that still needs a sync can be written on its own.

## How candidates inherit versions

```mermaid
flowchart TD
    Base["main SHA of this snapshot"] --> Rel["Merge the cards of the selected release in order"]
    Rel -->|Deployed| R["Candidate SHA confirmed in UAT"]
    Base --> Q["Merge the upstream, then the SIT cards"]
    R --> Q
    Q -->|Deployed| QS["Candidate SHA confirmed in SIT"]
    Base --> V["Merge the upstream, then the DEV cards"]
    QS --> V
    V -->|Deployed| DS["Candidate SHA confirmed in DEV"]
    R -->|Record the candidate and artifact| Approval["UAT approval"]
    Approval -->|Base and list contents still match| Main["Fast-forward main to the verified candidate"]
    Main -->|Required production steps finish| Archive["Archived snapshot"]
```

UAT shows the last release that was deployed successfully and its exact candidate. A version being deployed is shown separately. While an environment’s state is unknown, nothing inherits from it. When Husky is new and the upstream is confirmed never to have been deployed, a build can use main alone. Local keeps cards and branch information. A card enters a build only when it moves to a list with a deployment target.

## Release lines and real environments

```mermaid
flowchart LR
    Card["Source card · repo and branch"] --> P["Production line assignment"]
    Card --> I["Internal line assignment"]
    P --> PS["Production line stages and card order"]
    I --> IS["Internal line stages and card order"]
    PS --> PR["Build snapshot"]
    IS --> IR["Build snapshot"]
    PR --> U["Shared UAT queue and current version"]
    IR --> U
    PR --> A["Separate slot A"]
    PR --> B["Separate slot B"]
    U --> Proof["Deployment result · candidate SHA and artifact"]
    A --> Proof
    B --> Proof
    Proof --> Summary["Workspace ticket summary"]
```

Two lines can use the same real UAT. Its queue then confirms their deployments one after another. Two separate slots can hold different versions at the same time. When a confirmed candidate is promoted to several targets, each deployment must still match the original SHA and artifact. For configuration examples, see [release line architecture](../../architecture/deployment-lines.md) (Traditional Chinese).

## Release recovery and queries

The GitLab adapter decides whether the platform accepted a request, the deployment guard stores the fact of a dispatch, and the release worker uses the stored result to wait, resume or archive. On the read side, ticket summaries and archives are built from the boards the person may see, and the browser subscribes to the data its route needs. See [state transitions and queries](../../architecture/recovery-and-reads.md) (Traditional Chinese).

## Tickets and company LDAP

For the two-step LDAP check, ticket metadata in a workspace, archiving orphan cards, recalculating ticket keys and the state machine for abandoning an unknown rollback, see [tickets and company LDAP](../../architecture/ticket-ux-ldap.md) (Traditional Chinese).
