# Husky

English | [繁體中文](../../GLOSSARY.md)

Teams in a workspace plan tickets on service boards and check which version is actually deployed in each environment.

## Boards and releases

**Ticket**
One business project. When a ticket spans several services, every service uses the same ticket key.

**Service board**
The working view of one GitLab repo in a workspace. The same **ticket** can be at a different point on each service board.

**Stage**
A place on a release line where tickets are planned, shown as a column on the **service board**. A stage can simply track tickets, or be bound to a **deployment target**.

**Deployment target**
Where build candidates are sent. It has its own current version and deployment evidence. Several **stages** can share one target.

## CI/CD plugins

**Plugin component**
A reusable follow-up action in the workspace, such as a vulnerability scan, a documentation update or a notification.

**Follow-up flow**
A set of **plugin components** bound to one **stage** of a release line, started by a chosen event or by hand. Groups run in order, and components in the same group run in parallel.

**Plugin template**
A baseline configuration of a **plugin component**, defined in the workspace. The **service board** and then the **stage** can override the parameters that the template opens.

**Source snapshot**
The complete service source code of the version that triggered the **follow-up flow**, read-only for **plugin components**.

**Original pipeline artifact**
The final deliverable of the CI/CD run that triggered the flow, read-only for **plugin components**.

**Plugin output**
A report, suggestion or administrative document that the **follow-up flow** produces, managed separately from the **original pipeline artifact**.
