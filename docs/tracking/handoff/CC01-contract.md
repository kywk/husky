# CC01 控制中心契約與回歸基準

正式程式基準為 `7be7c09`，共用試件採 `e57dac3`。CC01 定稿 CC-AC01～CC-AC10 使用的請求、回應、資料來源及驗收條件。下列新增端點、欄位與資料表由 CC02～CC09 實作，CC10 負責整合驗收。專案用語、行為及分工依 [PRODUCT](../../../PRODUCT.md)、[產品規格](../../requirements/spec.md#發佈總控制中心交付規格)、[控制中心對接](../../api/control-center.md)、[實作計畫](../implementation-plan.md#本期控制中心實作計畫)及[分工](../tasks.md#本期控制中心分工)。

## 正式程式盤點

| 驗收 | React 與 Go 的現有接點 | PostgreSQL、worker 與本期差異 |
| --- | --- | --- |
| CC-AC01、10 | `Session` 探測 session、保留 `returnTo`、登出清快取。`App` 在區首頁轉到第一個服務，側欄用下拉切區。`BoardLayout` 核對摘要 `workspaceId`，子路由有獨立資料邊界。[Session](../../../web/src/Session.tsx) · [App](../../../web/src/App.tsx) · [HTTP 身分](../../../internal/server/browser_auth.go) | `users`、`user_identities`、`user_sessions` 已支援具名署名。CC02 接品牌、目前區首頁、功能選單與跨帳號／切區隔離。企業 LDAP 由 IdP 處理，接續 ID6。[資料遷移 0017](../../../internal/store/migrations/0017_named_sessions.sql) · [ID6](ID6.md) |
| CC-AC02、03 | `TicketPage` 依單號查 `api.ticket`，服務與目標細節各有查詢。Go 以 `VisibleBoards` 接工單摘要的唯讀交易。[React 查詢](../../../web/src/queries.ts) · [Go 查詢](../../../internal/board/queries.go) | 摘要批次查活動卡、封存、指派與 run。部署證據散在環境、實體目標讀模型與發版紀錄。CC03 增加工作區批次聚合、固定快照及現行版本歸屬，CC05 接兩張矩陣。[指派證據](../../../internal/orchestration/ticket_query.go) · [目標查詢](../../../internal/orchestration/line_query.go) |
| CC-AC04、06 | `BoardPage` 依拖曳位置呼叫舊移卡或部署線指派。已有看板、組版、封存、部署線設定與接入設定頁；目標操作位於 `TargetPanel`、`UatPanel`、`ReleasePage`。[看板](../../../web/src/BoardPage.tsx) · [設定](../../../web/src/DeploymentLineSettings.tsx) · [部署線 HTTP](../../../internal/lines/http.go) | `boards`、`board_lists`、`deployment_line_configs`、指派、批次與重算意圖在既有交易內更新。CC04 搬接分頁與設定，補齊所有活動批次的刪除保護。[部署線交易](../../../internal/lines/postgres.go) · [資料遷移 0007](../../../internal/store/migrations/0007_deployment_lines.sql) |
| CC-AC05 | `?card=` 可定位卡片，run 明細有 `steps[].conflictFiles`。`runSummary` 只含仍在該列表且 SHA 相符的步驟。[看板 HTTP](../../../internal/board/http.go) · [組版讀取](../../api/run-queries.md) | `cards` 與 `orchestration_merge_steps` 可精確連卡。CC06 新增單卡讀取、具名討論及 GitLab incoming MR adapter。[領域 run](../../../internal/domain/run.go) · [Provider](../../../internal/provider) |
| CC-AC07 | `TargetPanel` 查 runtime，部署線設定目前存 `id/name/environment/successBranch`。前端已能派送候選、重試、核准與發版。[目標面板](../../../web/src/TargetPanel.tsx) · [React API](../../../web/src/api.ts) | legacy 與配置目標共用 `(board_id, target_environment)` 席位、dispatch guard 及 CI adapter。現行 adapter 用 GitLab deployment 的 job 讀 `husky-deployment.json`，無對應 deployment 時以 `stage == "deploy"` 判定是否曾啟動。CC07 串接目標級 CI 設定。[執行註冊](../../../internal/application/application.go) · [GitLab 部署核對](../../../internal/gitlab/deployment.go) |
| CC-AC08、09 | 現有 UI 顯示產物識別碼與 pipeline。Go 的 Runner 驗證和 GitLab 入站通知各走機器入口。[Runner 驗證](../../../internal/orchestration/runner.go) · [GitLab 入站](../../../internal/gitlabsync/wiring.go) | `orchestration_dispatches` 保存操作身分，`orchestration_deployments` 保存核實結果。CC08 增加檔案收件及授權下載，CC09 增加有條件的外送與投遞紀錄。[資料遷移 0003](../../../internal/store/migrations/0003_orchestration.sql) · [派送拒絕紀錄](../../../internal/store/migrations/0019_dispatch_rejection.sql) |

## 沿用的 HTTP 與修訂版

下文業務及機器路由省略共同的 `/api/v1`，`/auth/*` 使用原路徑。瀏覽器在子路徑部署時帶上 `BASE_URL`。ID 用字串、分支 ref 用 `refs/heads/…`、時間用 UTC RFC 3339、修訂版用整數。新讀取回傳 `[]` 表示空集合，`null` 表示契約中明定的未知或無值，`?` 表示可省略。錯誤沿用 JSON `code` 與選填 `message/details`；衝突資訊 `currentRevision`、`currentVersion` 維持頂層。[既有 API](../../api/README.md) · [Go 回應](../../../internal/server/server.go)

| 目前請求 | 目前成功回應及比較欄位 |
| --- | --- |
| `GET /auth/login?returnTo=…`、`GET /auth/callback`、`GET /session`、`POST /auth/logout` | 登入導向 IdP，callback 303 返回合法原路徑。Session 200 `{user:{id,displayName,email?},expiresAt,csrfToken}`。登出 204 或 200 `{redirectTo}`。Session 401 `unauthenticated`、503 `authentication_unavailable`，開發模式 session 探測 404 `oidc_not_enabled`。[Session 契約](../../api/session.md) |
| `GET /workspaces`、`GET /workspaces/{w}/boards`、`GET /boards/{b}`、`GET /boards/{b}/sync` | 200 可見工作區、該區 `BoardSummary[]`、`Board`、`BoardSyncStatus`。摘要含 `id,workspaceId,name,repository`，工作區能力依伺服器回傳。`repository` 的身分為 `provider,instance,projectId`，`path` 供顯示。[React 型別](../../../web/src/contracts.ts) · [管理路由](../../../internal/server/management.go) |
| `PATCH /boards/{b}/cards/{c}` `{expectedRevision,destinationListId,beforeCardId?}` | 200 更新後的 `Board`。比對 `Board.revision`，`lists[].revision` 固定組版內容。省略 `beforeCardId` 追加到末尾。位置、受影響列表 revision、稽核與重算意圖同交易。[移卡請求](../../api/move-card.json) · [衝突回應](../../api/revision-conflict.json) · [移卡交易](../../../internal/board/mutations.go) |
| `GET/PUT /boards/{b}/lines`、`PATCH /boards/{b}/lines/assignments` | 200 `DeploymentLines`，含 `boardId,revision,configRevision,localListId,lines,targets,releaseBatches,assignments`。PUT 完整提交 `{expectedRevision,lines,targets}`，PATCH 提交 `{expectedRevision,operation,cardId,assignmentId?,destinations}`。`add` 多目的地同交易，`move` 指定來源指派，空目的地移除該指派。兩者比對 `lines.revision`；實質拓撲異動另增 `configRevision`。[部署線 API](../../api/deployment-lines.md) |
| `POST /boards/{b}/releases` | 201 `Board`。傳統為 `{releaseKey}`，配置批次另送 `lineId,stageId,releaseStageId,expectedRevision`，以部署線 revision 比對；回應含相應 `releaseScope`。重複 key 回 409 `release_exists`。[批次範圍](../../api/release-batch-scope.md) |
| `GET/PATCH /boards/{b}/settings`、`GET/PUT /workspaces/{w}/gitlab`、`GET /workspaces/{w}/gitlab/projects`、`POST /workspaces/{w}/boards` | 看板設定 200，保存基底、工單 glob／擷取規則、巡檢與收集時間；現行 PATCH 的 `SettingsPatch` 無 `expectedRevision`。GitLab 設定初始 revision 0，PUT 用 `expectedRevision`；目錄 GET 用 `revision,search?,cursor?`，200 `{items,nextCursor?}`。接入 201 `BoardSummary`，可傳 `{name,workspaceGitLab:{projectId,revision},settings?,topology?,skipWorkspaceTemplate?}` 或既有 `gitlab` 格式。設定改版回 409 `workspace_gitlab_changed`，重複 repo 回 409 `repository_already_registered`。[接入與目錄契約](../../api/README.zh-TW.md#工作區-gitlab) · [設定型別](../../../internal/store/settings.go) |
| `GET/POST /workspaces/{w}/deployment-templates`、`PUT …/{templateId}`、`GET …/{templateId}/versions`、`PUT …/default`、`GET/POST /boards/{b}/deployment-template` | 目錄 200 `{defaultTemplateId,templates}`，新增 201 版本 1，更新送 `expectedVersion` 並回 200 版本，歷史 200 陣列，預設 204。套用指定 `{templateId,version,expectedRevision}` 到看板，200 `{boardId,revision,configRevision,source?}`。樣板寫入過期回 409 `version_conflict`，套用過期回 `revision_conflict`。[樣板 API](../../api/deployment-templates.md) |
| `GET /workspaces/{w}/tickets/{key}`、`GET /boards/{b}/runs/summary`、`GET /boards/{b}/runs/history`、`GET /boards/{b}/deployment-lines/runs/{runId}` | 單號查詢 200 `TicketEntry[]`，同 repo 的各分支各列，含舊封存，無可見結果 `[]`。組版摘要 200 `{boardId,lists}`，歷史 200 `{boardId,items,nextCursor?}`，明細 200 `Run`。保留 `/boards/{b}/runs`、`/runs/{runId}`、`/boards/{b}/deployment-lines/runs`。歷史依 `(createdAt DESC,id DESC)`，各 run 及看板須相符。[工單與組版](../../api/README.zh-TW.md#工單摘要與封存) · [歷史 API](../../api/run-queries.md) |
| `GET /boards/{b}/deployment-lines/targets/{t}/runtime`、`POST …/candidates/{candidateId}/deployments`、`POST …/runs/{runId}/retry`、`POST /boards/{b}/environments/{env}/reconcile` | Runtime 200 `{targetId,targetEnvironment,state,current?,active?,latest?,queue}`。候選派送用 `{expectedRevision,targetIds}` 比對部署線 revision，202 `{runs}`；retry、reconcile 202 空本文。保留 `/runs/{runId}/retry`。[執行 API](../../api/deployment-line-runtime.md) |
| `GET /releases/{listId}/candidates` 或 `/legacy-candidates`、`POST /releases/{listId}/approvals`、`POST /releases/{listId}/publish`、`GET /publishes/{id}` | 核准 `{runId,artifactId}` 回 201 `Approval`，發版 `{runId,artifactId,approvalId?}` 回 202 `PublishJob`，查詢 200。核准綁候選、產物與驗收證據，配置批次也綁版本及目標。`uat_not_current`、`approval_required`、`candidate_changed`、`release_publishing`、`release_archived` 為既有 409。[發版 API](../../api/releases.md) |
| `GET /boards/{b}/archives`、`GET /boards/{b}/archives/page`、`GET /boards/{b}/archives/{archiveId}` | 200 完整相容陣列、摘要頁 `{items,nextCursor?}` 或不可變明細。摘要依 `(publishedAt DESC,id ASC)`；歷史及封存既有預設 `limit=25`、範圍 1～100、游標綁看板，末頁省略 `nextCursor`。[封存 API](../../api/releases.md#封存分頁) |

寫入過期的通用範例為 `409 {"code":"revision_conflict","currentRevision":8}`。`Board.revision`、`lists[].revision`、`lines.revision`、`configRevision`、GitLab 設定 revision、樣板 version 及 webhook revision 各自比較。React 從對應查詢取得版本，遇衝突保留設定草稿供比對；移卡回到伺服器確認的位置，再以新版本重送。讀取快照 ID 用來維持分頁一致性。 [看板異動](../../../internal/board/mutations.go) · [部署線修訂](../../../internal/lines/postgres.go) · [前端處理](../../../web/src/BoardPage.tsx)

## 授權、導覽與快取

- 人員 API 經 `Server.Handle`，具名 session 用 Cookie，寫入帶 `X-CSRF-Token`。未登入 401、有效身分缺 CSRF 或有可見性但無寫入權限 403、不可見或父子資源不相符 404 `not_found`。先依路徑讀取 workspace、board、子資源的實際關聯，列表及統計先取得 `VisibleBoards` 再計數。現行具名政策給部署級全域管理權，因此同一人能分別讀兩區；用 A 區路徑夾 B 區的 board、card、run、target 或檔案仍回 404。以限制策略替身驗證部分可見、空集合及寫入被拒。[授權程式](../../../internal/server/access.go) · [工作階段契約](../../api/session.md)
- 切區到 `/workspaces/{w}` 首頁，Logo 回目前區首頁，功能選單直接展開 `GET /workspaces` 的可見項目並標記目前區。登入返回該部署內有效深連結；根路徑優先使用同部署及 `user.id` 的最近選區，查過可見清單才採用，否則取第一個可見區或顯示空狀態。保留 `/tickets/{key}`、服務看板 `?card=…`、`/runs/{runId}`、`/releases/{listId}`、`/archives?archive=…`、`/settings`、`/lines/settings`。新增環境分頁 `/workspaces/{w}/boards/{b}/environments?target={t}`；開既有卡片定位再展開詳情用 `?card={c}&detail=1`。[既有 React 路由](../../../web/src/App.tsx) · [卡片定位](../../../web/src/BoardPage.tsx) · [封存定位](../../../web/src/ArchivePage.tsx)
- 新查詢鍵帶 session 世代、`user.id`、workspace，依資源再加 board、target、card、snapshot 與 filter／cursor。切區時中止舊區請求並卸載舊頁面；回應及 mutation callback 在寫快取前比對所屬帳號、區與世代。失效／登出取消請求並清除資料及 mutation 快取。移卡、指派與設定只更新同區受影響的看板、部署線和聚合查詢；結果核對後由重抓取得新快照。組版與封存直達仍依路由專屬查詢。[現有查詢鍵](../../../web/src/queries.ts) · [RR-05 回歸](../devlog/FR4.md)
- 機器面沿用 GitLab `POST /hooks/gitlab/{connection}` 與 `POST /internal/deployments/{operationId}/validate`。後者比對 repo、run、候選 ref／SHA、實體環境與產物，成功回 204。收件另驗 CI job 身分，外送以獨立目的地政策及簽章執行。[機器入口](../../../internal/orchestration/register.go) · [GitLab 入站](../../../internal/gitlabsync/wiring.go)

## CC03／CC05 工作區矩陣

### 新增讀取請求與 DTO

| 請求 | 200 回應 |
| --- | --- |
| `GET /workspaces/{w}/overview` | `Overview`，含 `workspaceId,snapshotId,asOf,expiresAt,totals,columns,rows,warnings`。`totals.boards` 計可見看板，`totals.tickets` 計可見的活動卡與確認為現行版本成員的已辨識主單聯集。首頁用一支批次 API 讀取，`rows` 依既有 `(name,id)` 看板順序。 |
| `GET /workspaces/{w}/overview/boards/{b}/cells/{columnId}/tickets?snapshotId=…&targetId=…&limit=25&cursor=…` | `{workspaceId,boardId,columnId,targetId?,snapshotId,totalTickets,items,nextCursor?}`。`snapshotId` 必填，`targetId` 省略時查該格可見槽的去重聯集，指定時查一個實體目標。`items` 是 `TicketRef[]`。LOCAL 可由版本入口導回看板，`…` 也能依同一格取得完整主單。 |
| `GET /workspaces/{w}/tickets?differentOnly=false&limit=25&cursor=…&snapshotId=…` | `{workspaceId,snapshotId,asOf,expiresAt,columns,totalTickets,items,nextCursor?}`。首次省略 `snapshotId`，續頁一併帶回。`items` 依 `ticketKey` 字串降冪，每主單一列，`totalTickets` 是可見且命中篩選的主單數。服務位置包含卡片與目標識別，從主單開明細沿用 `GET /workspaces/{w}/tickets/{key}`。 |

無可見看板時的首頁 200 範例。

```json
{"workspaceId":"10000000-0000-4000-8000-000000000003","snapshotId":"snap-empty","asOf":"2026-12-03T01:00:00Z","expiresAt":"2026-12-03T01:15:00Z","totals":{"boards":0,"tickets":0},"columns":[{"id":"local","label":"LOCAL","kind":"local"}],"rows":[],"warnings":[]}
```

```text
TicketRef = { ticketKey, title? }
Column = { id, label, kind: local | role | environment | target, role?, environment?, boardId?, targetId? }
OverviewRow = { boardId, name, repository, cells: Cell[] }
Cell = { columnId, coverage: complete | partial | unknown | unconfigured,
         totalTickets: number | null, preview: TicketRef[], targets: Target[] }
Target = { targetId, name, environment, state: empty | confirmed | deploying | unknown,
           current: Version | null, lastSuccessful: Version | null, latestFailure?: Failure }
Version = { runId, candidateId, operationId, sha, artifactId, pipeline: { id, url }, deploymentId, deployedAt, label? }
Failure = { runId, operationId, status, at, reason? }
Warning = { kind: merge_conflict, boardId, cardId, branchRef, ticketKey?, runId, stepOrdinal, targetId?, lineId?, stageId? }
TicketRow = { ticketKey, title?, different, services: ServiceProgress[] }
ServiceProgress = { boardId, name, repository, branches: BranchProgress[] }
BranchProgress = { cardId?, branchRef, state: local | confirmed | not_current | unknown, positions: Position[] }
Position = { columnId, targetId?, lineId?, stageId?, version?: Version }
```

- 欄依 LOCAL、已辨識角色 DEV／SIT／UAT／PROD、自訂環境、服務限定目標排列。同組內依完整識別值排序。欄 ID 為 `local`、`role:DEV` 等、`env:<完整 GitLab environment>` 或 `target:<boardId>:<targetId>`，URL 使用單段編碼；目標顯示名可改。角色從明確的既有映射、預設階段及發版目標取得，自訂環境按完整路徑且區分大小寫。只有目標顯示名或同一目標角色衝突時保留服務限定欄。舊 `productionEnvironment` 有配置卻缺拓撲對應時，以保留 ID `@legacy-prod` 讀取歷史；編輯新 CI 設定前先在拓撲綁定該實體環境的正式目標。同 repo 共用一個實體目標只計一次，同欄不同槽各自保留版本及下鑽入口。[聚合規格](../../api/control-center.md#聚合讀取與一致性) · [預設映射](../../../internal/store/migrations/0007_deployment_lines.sql)
- `complete` 提供精確總數及前五筆，已配置且確認空為 `0`。`unconfigured`、`unknown` 的總數是 `null`，`preview:[]`；`partial` 的總數也是 `null`，預覽可列已確認成員。資料不足時聯集下鑽回 409 `evidence_unavailable`，已確認的單槽仍可查完整列表。單目標先沿上游再按組版快照順序，同一主單取首次出現。多槽聯集先依 `targetId` 字串升冪再串各槽順序去重，LOCAL 依 `ticketKey` 字串降冪。完整清單與預覽共用排序。主單標題與版本標籤有可信來源才填；否則用主單／分支和已核對的 SHA 或 `artifactId`。未辨識主單的卡可由看板與衝突警示定位。[試件順序](../../api/control-center-cc01.json) · [對接規格](../../api/control-center.md#聚合讀取與一致性)
- 主單索引合併同區同主單，保留各 repo／分支和可讀的僅封存工單。每分支取有確認證據的最高晉級位置；可比較位置依同線階段順序，跨線與平行無相依順序的槽並列。`not_current` 表示能追溯歷史但目前未包含該分支，`unknown` 反映現況證據不足。`different` 需至少兩個可見服務具可比較且完整的進度，並具有不同的已確認欄位集合；包含已確認 LOCAL，排除未知、僅歷史及服務限定欄造成的假差異。以同區可見集合計數，再篩選與分頁。[工單查詢](../../../internal/board/queries.go) · [進度規格](../../api/control-center.md#聚合讀取與一致性)

### 固定快照與通用分頁

新分頁預設 `limit=25`、範圍 1～100。首次省略 `cursor`，續頁原樣帶回 `nextCursor` 及原查詢範圍、篩選與頁長。末頁省略 `nextCursor`；空頁回 `items:[]`。新游標為不透明、可驗證的值，綁端點、登入者、完整父資源、篩選、頁長及排序末鍵。格式或範圍不符回 `400 invalid_cursor`，非法頁長回 `400 invalid_limit`。資源授權先於游標檢查。MR 快照及兩種矩陣的游標另綁快照本身。

首頁與主單索引各在同一資料庫一致性讀取中擷取設定、可見集合、證據及排序後的結果。跨請求由 PostgreSQL 保留計數、預覽與分頁所需的快照資料 15 分鐘，避免限於單一 API 程序。`snapshotId` 為不透明值，綁定登入者、工作區、端點及有效期；本次請求逐次重查可見性，資源不符回 404，可見集合改變回 `409 snapshot_scope_changed`。缺少必填快照或格式錯誤回 `400 invalid_snapshot`，已到期回 `410 snapshot_expired`，前端重取首頁或索引首頁。資料庫讀取失敗走 `500 internal_error` 並顯示重試。新部署只進新快照，舊快照上點 `…` 與翻頁仍回原版本的清單及總數。刷新取得新快照，單號深連結則讀最新摘要。

### 部署證據與版本選擇

| 資料 | 讀取或比對依據 |
| --- | --- |
| 規劃與衝突 | 卡片位置、指派、重算意圖只代表規劃。首頁警示取該列表／部署目的地最近且仍適用的 `blocked` run，核對 `boardId + cardId + branchRef + inputSha` 及該 run 的 `stepOrdinal`（從 0 起）。用 card 深連結，卡片已無法定位時依同一看板開 run。組版明細保留當時 `conflictFiles`。[組版摘要與步驟](../../api/run-queries.md) · [步驟驗證](../../../internal/orchestration/build.go) |
| 執行歸屬 | 實體目標由 `(boardId,targetId)` 顯示，查核使用該次 dispatch 的完整 `target_environment`。Run 以 `snapshot.listRevision,baseSha,cards[],upstream?`、`configurationRevision`、候選及操作 ID 固定。使用 `(board,operationId)` 對上 `runId,project,pipeline,job/deploymentId,環境,SHA,artifactId,deployedAt` 的已確認證據。歷史設定缺欄時以當次證據及既有明確映射查證。[Run 型別](../../../internal/domain/run.go) · [Attempt 驗證](../../../internal/orchestration/deploy.go) |
| 現行、最近成功與失敗 | 舊環境 `orchestration_environments.current_operation_id`、`last_success_operation_id` 及狀態作為輸入。配置目標的 `orchestration_physical_versions` 選最近成功，`TargetRuntime` 在 `unknown` 時仍可能帶 `current`。聚合要有經核實的現行指標，已知現行 A 則在 B 執行中或確認 B 未改環境時保留 A，最近失敗另外列。若 B 可能改了環境，標 `unknown/current:null`，保留 `lastSuccessful=A`。回滾必須核對實際運行的 SHA 及部署回條，可指向較舊的可證實組版；現行觀測須能比對歷史 operation，補上既有觀測只對最近成功投影的缺口。[目標 runtime](../../../internal/orchestration/line_query.go) · [現行觀測](../../../internal/orchestration/observe.go) · [實體版本投影](../../../internal/store/migrations/0008_physical_deployment_targets.sql) |
| 現行版本的工單 | 以該候選的 `RunSnapshot.cards` 及 `merged` 步驟匹配同卡同 SHA。沿 `snapshot.upstream` 追同 board、`runId`、`deploymentId`、SHA 相符的可驗證上游，保留各分支後才按主單去重。候選多目標派送可從原候選取內容、以實際目標 attempt 取執行證據。上游失聯、舊快照缺資料或證據打架時保留已確認版本資訊並標示成員不完整，禁止用最新指派補數。LOCAL 只列可確認尚未部署的活動工單；已有歷史部署且無法確認現況者標未知。[組版快照](../../../internal/domain/run.go) · [候選歸屬](../../api/deployment-line-runtime.md) |
| 正式環境 | 使用發版 worker 寫入的正式 dispatch 與成功 `productionDeployment`，再依現行觀測或確認的回滾決定版本。`mainSha`、核准、UAT 及僅快轉的封存仍可查歷史；封存頂層 `pipeline/deploymentId` 在僅快轉時可來自 UAT，因此 PROD 須檢查正式證據欄與 operation publication 歸屬。[正式發版](../../api/releases.md) · [發版 worker](../../../internal/release/worker.go) |

## CC04／CC06 卡片與部署線設定

服務頁顯示實際看板及 repo，以圖示分頁接看板、環境部署、組版、發版封存、接入。放下卡片後只提交一筆既有移卡或指派命令，鍵盤／觸控使用相同命令，取消時回到確認的位置。雙擊、鍵盤或「詳情」開同一單卡視圖。子頁直達依原路由讀明細與按需輪詢。 [服務頁](../../../web/src/App.tsx) · [看板](../../../web/src/BoardPage.tsx) · [設計](../../../DESIGN.md#服務看板與卡片)

發佈線節點以整份拓撲草稿即時呈現名稱及目標，`tracking` 顯示「僅追蹤工單」。移除階段時，PUT 仍帶其原 `targets[]` 項目。後端在鎖住看板時驗證至少一線、每線至少一階段、引用有效、依賴無環、成功分支唯一且避開保留 ref。刪最後一階段回 `400 invalid_request`，有效拓撲移除／改變仍有活動指派或批次的階段用途回 `409 stage_in_use`。現行交易跳過預設批次的使用檢查，CC04 須補驗證使用中的預設驗收及發版階段。可移除的空階段存檔後，目標仍可讀，歷史 run 按舊設定版顯示。成功分支碰撞沿用 400 `success_branch_overlap` 與結構化 `details`。 [拓撲驗證](../../../internal/lines/model.go) · [設定交易](../../../internal/lines/postgres.go) · [既有分支錯誤](../../api/recovery-and-reads.md)

### 新增單卡協作

以下以 `/boards/{b}/cards/{c}` 為前綴。服務端以 `(boardId,cardId)` 找出持久卡片、完整分支及 repo。卡片已封存且仍可依真實卡片 ID 查得時可讀明細、討論及衝突，舊封存只剩分支的情況沿用封存明細。兩區同名 repo 或同主單多分支各自具獨立卡片與留言。

| 方法及路徑 | 請求與回應 |
| --- | --- |
| `GET /boards/{b}/cards/{c}?limit=25&cursor=…` | 200 `{boardId,cardId,repository,branchRef,ticketKey?,title?,archived,assignments,positions,conflicts}`。`assignments` 沿用部署線目的地及順序；`positions` 採矩陣證據。`conflicts` 依 `(run.createdAt DESC,runId DESC,stepOrdinal ASC)` 分頁，為 `{items,nextCursor?}`。每筆 `{runId,stepOrdinal,inputSha,conflictFiles,lineId?,stageId?}` 對應此卡的已保存衝突步驟。 |
| `GET /boards/{b}/cards/{c}/comments?limit=25&cursor=…` | 200 `{boardId,cardId,items,nextCursor?}`，依 `(createdAt ASC,id ASC)` 讀取純文字留言。重新整理由第一頁讀取。 |
| `POST /boards/{b}/cards/{c}/comments` | `{body,clientRequestId}`。具名 session／CSRF，服務端 `Subject.ID` 與當時顯示名寫入作者。正規化外側空白後 1～4,000 字，以純文字轉義顯示。`clientRequestId` 為 UUID，同一卡同作者同 ID、同本文重送 200 原留言，首次 201，內容不同回 `409 comment_request_conflict`，格式或長度錯誤回 `400 invalid_request`。封存卡仍可依相同授權補充交接。 |
| `GET /boards/{b}/cards/{c}/incoming-merge-requests?limit=25&cursor=…` | 200 `{boardId,cardId,provider,state,fetchedAt,items,nextCursor?}`，`state` 是 `ready` 或 `stale`，`ready` 且 `items:[]` 表示查證後零筆。分別以 403 `mr_access_denied`、502 `mr_unavailable` 呈現外部權限與無可用資料的暫時失敗。 |

以 `staff-248-api` 卡片與具名操作者為例。下列 UUID 是 PostgreSQL／HTTP 種子的對應值。

```json
{"body":"請一起核對會員折扣。","clientRequestId":"10000000-0000-4000-8000-000000007001"}
```

```json
{"id":"10000000-0000-4000-8000-000000007011","boardId":"10000000-0000-4000-8000-000000000102","cardId":"10000000-0000-4000-8000-000000001201","author":{"id":"10000000-0000-4000-8000-000000000901","displayName":"驗收成員甲"},"body":"請一起核對會員折扣。","createdAt":"2026-12-03T00:55:00Z"}
```

MR 以 repo provider 介面實作。GitLab adapter 使用目標 GitLab 專案的 list API（`scope=all`、`state=all`、從完整 ref 取短分支作 `target_branch`），逐頁核對 `target_project_id`、`target_branch`，保留多來源與可見的 fork。Husky 已管理的來源 repo 也須通過請求範圍及可見性檢查。項目為 `{provider,id,iid,title,state,url,source:{repository,branchRef},target:{repository,branchRef},updatedAt}`，以 `(updatedAt DESC,id DESC)` 分頁。第一次成功後保留該次完整查詢的排序快照 15 分鐘；暫時故障時可在期內回同範圍 `stale` 及原 `fetchedAt`，權限失效或設定修訂改變即捨棄該快取。游標到期回 410 `snapshot_expired`。討論與衝突走各自查詢，MR provider 介面預留 GitHub。 [GitLab MR API](https://docs.gitlab.com/api/merge_requests/) · [現有 provider](../../../internal/provider)

## CC07 實體目標設定與派送

同一目標的欄位設定與部署紀錄共用 `GET/PUT /boards/{b}/lines` 裡的 `targets[]`，以部署線 `expectedRevision` 儲存。目標讀取新增選填 `ci`，設定後回傳 `{triggerMode,deploymentJob,artifactPaths}`。`deploymentJob` 用 GitLab job 完整名稱，`null` 採既有部署核對；`artifactPaths` 為去重的 repo 相對檔案路徑陣列，可為空，非空時須設定 `deploymentJob`。舊客戶端的完整拓撲 PUT 若既有同 ID 目標省略 `ci`，伺服器合併保留原 `ci`，新目標未設定時採預設。明確送完整 `ci` 可改回 `deploymentJob:null`、`artifactPaths:[]` 與適用的預設觸發方式。拓撲或 CI 實質變更建立新 `configRevision`。`ci:null`、缺欄或不適用的觸發方式回 `400 invalid_request`。舊目標的有效值是非正式 `after_merge`、正式 `approval_only`、job `null`、路徑 `[]`。LOCAL 走原追蹤列表。[拓撲欄位](../../../internal/domain/deployment_topology.go) · [設定](../../api/deployment-lines.md) · [固定分支](../../api/deployment-templates.md#成功部署分支)

PUT 請求範例使用獨立測試線，兩個陣列為完整值。成功 200 回完整 `DeploymentLines`，實質變更使 `revision` 與 `configRevision` 增加，目標回傳同一 `ci`。在兩個瀏覽器同持 `expectedRevision:7` 時，第二次寫入回 409 及 `currentRevision:8`。

```json
{
  "expectedRevision":7,
  "lines":[{"id":"test","name":"測試線","stages":[{"id":"track","name":"待測","kind":"tracking"},{"id":"sit","name":"整合測試","kind":"deploy","targetId":"sit"}]}],
  "targets":[{"id":"sit","name":"SIT","environment":"sit","successBranch":"deploy/sit","ci":{"triggerMode":"after_merge","deploymentJob":"deploy_sit","artifactPaths":["dist/release-manifest.json"]}}]
}
```

| 設定 | 執行規則 |
| --- | --- |
| `after_merge` | 沿既有收集時間、重算與上游條件組版，候選完成後自動派送。已確認候選的手動派送亦可選此目標。 |
| `manual` | 保存規劃指派。此目標的新規劃異動不排自動組版派送；由既有 fanout 命令派送同 repo 已驗證的候選及不可變 `artifactId`，不同目標各有 run。切換觸發方式在設定交易中停用尚未領取的自動意圖。 |
| `approval_only` | 正式目標專用，拒絕一般自動派送與 fanout。走既有核准、核對基底／批次內容、CAS 快轉設定的基底 ref、正式部署與封存。[發版 worker](../../../internal/release/worker.go) |

新建 run、正式工作及各 dispatch 固定 `targetId`、完整實體 `environment`、成功 ref、有效 `ci`、候選 SHA／產物及相關設定版。舊 run 仍可讀，沒有新增的凍結欄位時採原協定。候選來源 run 與新目標 run 分別記各自設定版。派送固定 job 時，adapter 比對 GitLab deployment 的同名 job 及其 pipeline、SHA、目標，並按固定 job 判斷 CI 在部署前是否已失敗；沿用 `husky-deployment.json` 核對。`Run` 新增選填 `targetConfig` 保存本次有效設定 `{targetId,environment,successRef?,configurationRevision?,ci}` 供歷史讀取。`artifactPaths` 交給 CI 範本與收件驗證，部署成功仍由原證據流程判定。 [執行請求](../../../internal/provider/ci.go) · [證據轉接](../../../internal/gitlab/deployment.go)

重送 fanout 沿用 `(board,candidate,physical target)` 的 run。worker 先在資料庫取得 `(board,physical environment)` 席位與 operation ID，dispatch guard 固定同一份請求。結果不明或回應遺失持原操作核對，確認失敗且允許重試才建立新 attempt。`ref_sync_pending` 只依同一份證據補寫固定分支。同一份核准重試正式發版保留核准候選與產物，main／批次基底漂移沿用 `revalidation_required`。 [共用目標與重試](../../api/deployment-line-runtime.md) · [發版復原](../../api/recovery-and-reads.md)

## CC08 CI 檔案收件、儲存及下載

| 方法與路徑 | 請求與回應 |
| --- | --- |
| `PUT /internal/deployments/{operationId}/artifacts/{uploadId}?path=dist%2Frelease-manifest.json` | `uploadId` 是同一次收件固定的 UUID。`Authorization: Bearer <CI job ID token>`、`Content-Type: application/octet-stream`、`Content-Length`、`X-Artifact-SHA256`（64 位小寫十六進位）。本文為原始檔案，首次完成回 201 `Artifact`，同識別同內容重送回 200 原件。 |
| `GET /boards/{b}/runs/{runId}/artifacts?targetId=…&limit=25&cursor=…` | 200 `{boardId,runId,items,nextCursor?}`，依 `(receivedAt DESC,id DESC)` 分頁，可按當次實體目標篩選。升級前只有 `artifactId` 的 run 回 `items:[]`。 |
| `GET /boards/{b}/runs/{runId}/artifacts/{artifactId}/download` | 200 原始位元組及 `Content-Type: application/octet-stream`、`Content-Disposition: attachment`、`Content-Length`、`X-Artifact-SHA256`。每次由伺服器核對看板、run、檔案實際歸屬及可讀性，過期回 410 `artifact_expired`；未完成或不可見回 404。路徑的 `artifactId` 為收件 `Artifact.id`。 |

```text
Artifact = { id, boardId, runId, candidateId, targetId, operationId, pipelineId, jobId,
             candidateSha, deploymentArtifactId?, path, filename, sizeBytes, sha256,
             receivedAt, expiresAt, state: available | expired }
```

Staff DEV 收件成功的 201 範例。收件可先於部署核對，`deploymentArtifactId` 在證據確認後才附上。

```json
{"id":"10000000-0000-4000-8000-000000007101","boardId":"10000000-0000-4000-8000-000000000102","runId":"10000000-0000-4000-8000-000000002003","candidateId":"10000000-0000-4000-8000-000000002003","targetId":"dev","operationId":"cc-staff-dev-01","pipelineId":"1021","jobId":"11021","candidateSha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","path":"dist/release-manifest.json","filename":"release-manifest.json","sizeBytes":3,"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad","receivedAt":"2026-12-03T00:24:00Z","expiresAt":"2027-01-02T00:24:00Z","state":"available"}
```

- 上傳使用 GitLab `id_tokens` 的專用 audience，逐次核對該 GitLab instance 的簽章、issuer、audience、效期及 `job_project_id,pipeline_id,job_id,ref,sha`。要求該 run 的 dispatch 確屬同 repo、已保存 pipeline 及目標，用 GitLab 查回 job 所屬、名稱與候選 SHA，再比對快照允許的 `deploymentJob` 和 `artifactPaths`。允許部署 job 末段上傳，結果可早於部署證據；pipeline 尚未能對應但身分已驗證時回可重試的 `409 artifact_operation_pending`。缺少或無效身分回 401，身分與操作或允許的 job／路徑不符回 403。GitLab 隔離 lab 的 job claims 與實際驗章交 CC08。 [GitLab CI ID token](https://docs.gitlab.com/ci/secrets/id_token_authentication/) · [現有 Runner 邊界](../../../internal/orchestration/runner.go)
- `(operationId,jobId,uploadId)` 唯一，同 job 的同一路徑也只建立一筆。檔案限定在凍結的相對路徑清單，拒絕絕對路徑、空路徑段與上層路徑；儲存鍵由伺服器產生。相同路徑、長度及摘要重送回原件，識別或路徑已使用而內容不符回 409 `artifact_content_conflict`。預設每檔上限 100 MiB，超限 413 `artifact_too_large`。實收長度或內容摘要不符回 422 `artifact_checksum_mismatch`，儲存暫時失敗回 503 `artifact_storage_unavailable`，均可用原收件識別重試。收件狀態依序為暫存、驗證、可用／過期，半途失敗可重新上傳且清理暫存物件。完成資料庫與儲存提交之後才可下載。 [收件規格](../../api/control-center.md#新增能力的前後端交接)
- 預設保存 30 天，期限由部署設定調整並在收件時固定 `expiresAt`。到期先停用下載，再由背景清理移除檔案內容，保留摘要、大小及歸屬供稽核。平台交接私有物件儲存容器、可用容量、保留期限、備份／清理及可驗章的 Runner。`deploymentArtifactId` 是既有部署用的識別，有證據才附上；同一候選的 UAT 與正式部署可共用 run／原產物 ID，各檔仍依真實 `(operationId,jobId,targetId)` 界定。檔案接收、雜湊及到期與 `DeploymentEvidence` 分別保存。 [現有部署證據](../../../internal/domain/deployment.go)

## CC09 條件式外送 webhook

以下以 `/boards/{b}/deployment-lines/targets/{t}/webhooks` 為前綴，目標必須在看板內，設定及投遞查閱／重試使用看板管理權。外送端點各自有 revision，與拓撲修訂分開。

| 方法與路徑 | 請求與回應 |
| --- | --- |
| `GET` 前綴 | 200 `{boardId,targetId,items}`，每筆 `{id,name,url,events,enabled,revision,signingConfigured}`，依 ID 穩定排序。 |
| `POST` 前綴、`PUT …/{endpointId}` | 建立 `{name,url,events,enabled,signingKeyRef}` 回 201、revision 1，更新另帶 `expectedRevision` 回 200。簽章 key 參照僅供寫入，更新省略時沿用。`events` 至少一項且各值唯一。過期回 409 `revision_conflict`，格式或目的地不合政策回 400 `invalid_request`。 |
| `DELETE …/{endpointId}?expectedRevision=…` | 204，保留既有投遞稽核。停用、刪除、修改 URL 或簽章設定時取消尚未送出的舊投遞，已送結果可查。 |
| `GET …/{endpointId}/deliveries?limit=25&cursor=…` | 200 `{items,nextCursor?}`，依 `(createdAt DESC,id DESC)` 分頁。項目 `{id,eventId,type,endpointRevision,state,attemptCount,createdAt,lastAttemptAt?,nextAttemptAt?,lastHttpStatus?,lastErrorCode?}`。`state` 為 `pending/sending/retrying/delivered/failed/cancelled`。 |
| `POST …/{endpointId}/deliveries/{deliveryId}/retry` | 202 回同一 `Delivery`。只重試有效端點版本的終止 `failed` 投遞，復用事件及投遞 ID。已排程或進行中重送回原紀錄，其他狀態或已失效端點回 409 `delivery_not_retryable`。 |

請求與事件範例。Webhook 端點獨立保存觸發集合，同事件命中一次即為該端點建立一筆投遞。

```json
{"name":"測試收件端","url":"https://hooks.example.test/releases","events":["merge_failed","deploy_succeeded"],"enabled":true,"signingKeyRef":"ref:qa-webhook-key"}
```

```json
{
  "schemaVersion":1,"eventId":"10000000-0000-4000-8000-000000008001","type":"deploy_succeeded","occurredAt":"2026-12-03T00:25:00Z",
  "workspaceId":"10000000-0000-4000-8000-000000000001","boardId":"10000000-0000-4000-8000-000000000102","targetId":"dev","targetEnvironment":"DEV",
  "runId":"10000000-0000-4000-8000-000000002003","candidateSha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "operationId":"cc-staff-dev-01","pipelineId":"1021","deploymentId":"1201"
}
```

- `merge_failed` 在 run 確定 `blocked` 且有 `conflict` 步驟時發出，唯一來源 `(board,target,run,type)`，事件附 `stepOrdinal` 與有來源時的 `cardId`。`deploy_failed` 取確定 `ci_failed/deployment_failed` 的 attempt，附 `operationId,status`。`deploy_succeeded` 取已儲存通過核對的部署，附 `operationId,pipelineId,deploymentId,candidateSha`。兩種部署事件以 `(board,target,operationId,type)` 去重，正式派送也走同一來源。尚待核對、僅快轉、固定分支補寫、舊成功證據回填及重複 GitLab 事件均無新通知。 [組版終態](../../../internal/orchestration/build.go) · [部署終態](../../../internal/orchestration/deploy.go) · [正式派送](../../../internal/release/worker.go)
- 保存終態的交易一併寫事件與匹配端點投遞，`(eventId,endpointId)` 唯一並固定端點版本。獨立 worker 以短租約領取，至少投遞一次。POST 使用持久化 JSON，加 `X-Husky-Event-Id`、`X-Husky-Delivery-Id`、`X-Husky-Timestamp`（Unix 秒）與 `X-Husky-Signature: v1=<hex>`，HMAC-SHA256 簽 `timestamp + "." + rawBody`。重試仍用同一事件及投遞 ID，接收端以事件 ID 去重。回 2xx 確認送達。暫時網路錯誤、408、429、5xx 依 1 分鐘、5 分鐘、30 分鐘、2 小時、12 小時退避，最多六次嘗試，其餘 HTTP 失敗標終止。手動重試重置退避額度並保存既有稽核計數。 [外送規格](../../api/control-center.md#新增能力的前後端交接)
- 平台提供出站允許清單與簽章 key 解析器；URL 使用 HTTPS，拒絕內嵌憑證、轉址及未授權的 DNS／目的位址，每次連線重新驗證目的地並使用有限逾時。只保留必要狀態／HTTP 代碼，避免把憑證與回應本文寫進紀錄。單端點錯誤不回寫部署交易，也不阻塞其他端點或既有入站 GitLab 處理。 [現有入站邊界](../../../internal/gitlabsync/wiring.go)

## Migration 與部署交接

目前最後一支為 `0021_ticket_branch_patterns.sql`。API 與 worker 用同一嵌入式 migration，依檔名順序執行，於 advisory lock 保護的交易中記入 `schema_migrations`。整合者從 `0022` 起分配檔號，功能依下列儲存關係實作；先套可向後讀取的擴充，再啟用新寫入。 [現行遷移執行器](../../../internal/store/store.go) · [分支規則遷移](../../../internal/store/migrations/0021_ticket_branch_patterns.sql)

| 主責 | 擴充資料與鍵 | 回填與共存 |
| --- | --- | --- |
| CC03 Go／PostgreSQL | 新增 `control_center_target_observations`，以 `(board_id,target_environment)` 界定實際部署範圍，保存可空的 `current_operation_id`、狀態、最近核對時間及來源。透過 dispatch 及 deployment 表回查該 board 的完整歷史；最近成功由已驗證證據按部署時間及嘗試序號選定。短效 `control_center_read_snapshots` 保存 subject、workspace、可見 board 集合、篩選與到期時間，快照成員依 `(snapshot_id,scope,sort_key)` 查頁。 | 從可核對的 legacy `current_operation_id` 及當時配置建立指標；配置／正式目標若只有最近成功紀錄而欠缺現行依據，先標未知並排觀測。已有正式 `productionDeployment` 可索引回當次 operation。歷史錯配、缺 SHA 或缺上游不得從當前卡片倒填。讀取快照即時產生並定期清除。 |
| CC06 Go／GitLab | `card_comments` 關聯 `(board_id,card_id)`、`users.id`，唯一 `(board_id,card_id,author_id,client_request_id)`。讀取索引 `(board_id,card_id,created_at,id)`。MR 短期快照以 card、instance/project/ref、可見範圍及連線修訂隔離，與討論各自逾期。 | 舊卡討論從空集合開始，已有 run 步驟直接查。保留封存卡、分支和作者 ID；帳號停用後仍能回看原署名。 |
| CC07 Go／worker | `deployment_line_configs.topology.targets[].ci` 放設定版本，擴充 `orchestration_runs`、`orchestration_dispatches` 與發版候選／工作快照，保存當次解析後的目標 CI 欄位。所有仍會改寫預設拓撲的路徑（含模板套用、舊環境映射更新）都須按同一目標 ID 驗證並保存有效設定。 | 新欄允許缺值，舊 run 讀原 defaults。把 `ci` 變更納入設定鎖及 dispatch guard 的同請求比較。已建立 run 及正式工作依原凍結設定核對；在快轉前驗證目前批次及目標設定仍相容。 |
| CC08 Go／儲存／Runner | `deployment_artifacts` 關聯 `(board_id,run_id)`、operation、job、候選與實體目標，保存長度、SHA-256、狀態、物件鍵、期限。收件唯一鍵另含 `upload_id`，同 job 的路徑另設唯一鍵；run／目標及到期狀態有索引。 | 升級前 run 無檔案列，保留原 `artifactId`。只有已驗證位元組的物件進可用狀態。暫存租約逾時可續傳或回收，清理只移除確認過期或無可用索引的物件。 |
| CC09 Go／worker | `deployment_webhook_endpoints` 與版本保存目標與配置，事件表依 run 或 operation 唯一，投遞表唯一 `(event_id,endpoint_id)`，嘗試表唯一 `(delivery_id,attempt_number)`，領取依狀態、下次時間及 ID 建索引。 | 舊目標從零端點開始。新事件與業務終態同交易寫出，投遞可持原 ID 恢復。歷史回填保留空投遞。 |

回填以穩定主鍵分批，記錄檢查點及各狀態筆數。已確認觀測與舊資料競爭時採更新一代的證據，批次重跑從鍵及已確認世代去重。結構與小表索引由 migration 交易完成，大量回填另啟可續作程序。升級驗證同時跑全新建庫與含 `0017` 具名使用者、舊配置 run／派送、舊封存的 `0021` 資料庫；重啟 API／worker 後比對 migration 記錄、舊 DTO、派送席位、核准及封存唯一性。 [既有舊資料遷移測試](../../../internal/store/migrations_test.go)

API 與相容 worker 完成升級後再接 React，先開讀取，再開新 CI 設定、收件與外送。回切優先切前端及暫停收件／投遞領取，保留附件、核准、原 operation 與 pending 資料。若要退回舊 API 或 worker，先停止新派送、排空或核對持有新 CI 規則的操作，確認舊 worker 只會處理原協定的目標及 run。恢復時按保存的 operation、上傳、事件及投遞 ID 續作。儲存容量、保留、Runner audience、平台驗章與出站政策由 CC08／CC09 隨啟用交接。 [上線與回切計畫](../implementation-plan.md#本期控制中心實作計畫) · [發版復原](../../api/recovery-and-reads.md)

## 前後端共用試件

以 `e57dac3` 的共用 JSON 為種子。Go 與 React 測試均讀同一份，`expected` 以試件代號表達預期結果，HTTP 端點依上文 DTO 輸出。試件 `snapshotRunId` 對應版本的 `current.runId`，HTTP 續查用完整工作區的 `snapshotId`；末頁省略 `nextCursor`。範例將 `commerce`、`identity`、`commerce-cms`、`commerce-staff`、`commerce-crm`、`identity-cms`、`staff-248-api`、`staff-dev-01`、具名甲各對應 UUID 尾碼 `1,2,101,102,103,201,1201,2003,901`。UUID 前綴為 `10000000-0000-4000-8000-`，尾碼補齊 12 位。PostgreSQL 種子以試件 instance URL 建立 provider instance，再用資料庫 ID 關聯 repo。測試補上 `operationId`、`candidateId`、組版步驟等完整執行資料。走真實 GitLab／Runner 時，使用實際 ID、候選 SHA 與 `sha256:<digest>` 部署產物識別。 [共用 JSON](../../api/control-center-cc01.json) · [Go 試件](../../../internal/board/control_center_fixture_test.go) · [React 試件](../../../web/tests/control-center-fixture.ts)

| 試件 | 驗收固定值 |
| --- | --- |
| 工作區 | `commerce` 有 CMS、Staff、CRM，`identity` 有不同 repo 的同名 CMS。COM-248 可在兩區各有一列與自己的證據，跨區帶錯 board 或 snapshot 回 404。限制策略分別測只見 CMS、CRM 及完全空集合。 |
| 首頁 | Staff DEV `staff-dev-01` 有 7 張卡片、6 個相異主單，前五依序是 COM-248、COM-247、COM-246、COM-245、COM-244。以 `limit=5` 續頁只回 COM-243。在首頁快照建立後發布候選 B，舊快照仍用 A 的順序與總數，新首頁才採 B。 |
| 衝突與 LOCAL | Staff DEV 的新 run `staff-dev-02` 在 `staff-246` 有 `src/returns.ts` 衝突，警示定位該卡或 run，已確認的 DEV 版本仍為 `staff-dev-01`。Staff LOCAL 只有 COM-241。COM-243 規劃在 LOCAL，已有 DEV 現行證據。COM-249 也在 LOCAL 規劃，但先前已部署至 `staging/canary`；欄位為待核對、總數 `null`，最近成功是 `staff-staging-01`。 |
| 跨服務 | `commerce` 的 COM-248 同列 CMS SIT、Staff DEV 與 CRM DEV，Staff 保留 API 和 UI 分支，`different=true`。COM-247 的 Staff 及 CRM 都在 DEV，`different=false`。身分平台的 COM-248 單獨使用 `identity-cms-dev-01`。 |

沿用同一份種子的延伸情境如下。

- CMS 或 Staff 將 `dev` 同時綁預設線與內測線，核對同席位、同證據與一份計數。CRM 加 `experiment/a`、`experiment/b` 獨立槽位，兩槽留各自的現行位置；另外以大小寫不同的完整環境名驗欄映射。新增無服務的工作區，首頁僅 LOCAL 欄與空結果；已配置且確認空的目標回 `0`，未配置欄回 `null`。加一張未辨識主單的卡，從看板與警示可開該卡。
- 把 Staff DEV 新結果依序改為派送前確定失敗及可能已改環境的未知狀態，分別驗 A 繼續現行及 `current:null,lastSuccessful=A`。以核對到的較舊 operation 驗回滾。加入上游 run 供 Staff DEV 引用，把其中一張原成員移到上游快照，證據完整時仍計六張主單；上游缺欄時標成員不完整。為兩個明確 release 綁定的正式目標 `prod-blue`、`prod-green` 各造同工單的真實正式證據，驗同欄雙槽去重及各槽下鑽；把其中一槽改未知再驗 `partial`。舊 run 缺 `configurationRevision`、僅 UAT／快轉的舊封存、無附件和無端點另測升級。
- 對 `staff-248-api` 加兩筆同時間留言，驗順序與同請求重送，並用同主單的 `staff-248-ui` 確認討論各自歸屬。MR 使用 API 分支作目標，混入同 repo、可見的 fork 和誤投 UI 分支的項目，按 `limit=1` 翻頁。附件用 Staff DEV 的固定 `deploy_dev`、`dist/release-manifest.json`，上傳 3 位元組 `abc`，SHA-256 為 `ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad`。外送三端點分別訂閱合併失敗、部署失敗及成功加失敗，讓其中一端點先回 503 再回 204，重播終態與重啟核對同一事件／投遞 ID。

`GET /workspaces/10000000-0000-4000-8000-000000000001/overview/boards/10000000-0000-4000-8000-000000000102/cells/role%3ADEV/tickets?snapshotId=snap-a&targetId=dev&limit=5&cursor=staff-dev-01-page-2` 回以下末頁。正式呼叫使用服務端回傳的 `snapshotId` 及游標。

```json
{"workspaceId":"10000000-0000-4000-8000-000000000001","boardId":"10000000-0000-4000-8000-000000000102","columnId":"role:DEV","targetId":"dev","snapshotId":"snap-a","totalTickets":6,"items":[{"ticketKey":"COM-243"}]}
```

## CC-AC01～CC-AC10 驗收對照

各功能的通過條件以下表的可觀察結果為準。CC01 已核對契約、來源及共用試件；右欄既有案例用於回歸，新增 API、資料遷移與實際 CI 留給功能及整合任務驗收。 [驗收原則](../../../.agent-rules/verification.md)

| CC 驗收 | 共用試件、操作與預期 | 已有案例與接手 |
| --- | --- | --- |
| CC-AC01 | 具名甲由 `/husky/` 的服務、run 或封存深連結登入後抵達原頁；功能選單展開 A、B，切 B 時只呈現 B 的同名 CMS。故意延遲 A 回應再送達，畫面及快取保持 B。具名乙登入、session 失效及登出各驗資料清除；不可見入口回可用頁。 | AUTH-01～05、AC-12。CC02 驗 React／Go 與兩位 Keycloak 本機使用者，平台依 ID6 驗企業 LDAP／停權／故障。[現有 session 回歸](../../../web/tests/session.spec.ts) · [企業驗收](ID6.md) |
| CC-AC02 | A 區每看板一列，Staff DEV 去重為 6、顯示前五；切版時 `…` 仍翻完同一快照。點 COM-246 警示找到 `staff-246` 或 `staff-dev-02`。驗未配置、已配置空、未知、最近 CI 失敗保留已知 A、確認回滾及正式雙槽。 | AC-05～08、11、12，DL-06～07，RR-03～04。CC03 驗 PostgreSQL 及查詢量，CC05 驗首頁與定位。[原部署證據回歸](../../../web/tests/deployment-evidence.spec.ts) |
| CC-AC03 | COM-248 僅一列；CMS 在 SIT，Staff 與 CRM 在 DEV，Staff 有兩條分支。服務可開對應卡片；篩選後計數再分頁。以限制身分、相同工單在 B 區、大小寫不同環境、平行 A/B 槽及僅封存資料核對。 | AC-11～12、DL-03、06，RR-04。CC03／CC05 使用同試件。[舊摘要批次驗證](../../../internal/board/ticket_queries_test.go) · [摘要基準](FR3.md) |
| CC-AC04 | 操作五個服務頁籤，多選與同卡不同目的地、批次排序、取消拖卡、鍵盤移動。第二個瀏覽器以舊 revision 寫入收到 409，重抓伺服器位置後可重試。拖移前後對照已確認部署仍為原版本。 | AC-01、03、09、10，DL-03，RR-05～06。CC04 接服務頁；CC02 合驗導覽。[移卡回歸](../../../web/tests/board.spec.ts) · [部署線回歸](../../../web/tests/deployment-lines.spec.ts) |
| CC-AC05 | 雙擊、鍵盤與觸控開 `staff-248-api`，`staff-248-ui` 與 `identity-cms-248` 的留言各自歸屬。重送只一筆，重新登入可讀。`staff-246` 衝突對應確切檔案，MR 翻頁只列該卡的目標分支，分別驗零筆、外部故障、stale 與權限。 | AC-05、11、12。CC06 新增 PostgreSQL、GitLab adapter 與瀏覽器協作案例，沿用 run 明細。[Run 查詢回歸](../../../web/tests/run-queries.spec.ts) |
| CC-AC06 | 新增 `tracking`、改名、綁 SIT 即時反映草稿，刪空階段儲存後 SIT 目標和歷史仍可讀。活動指派、預設／配置批次、唯一階段、非法成功分支及兩人同修訂各驗拒絕，另驗樣板、接入、glob、巡檢。 | AC-01、03、12，DL-02、03、09，RR-07～08。CC04／CC07 合驗設定。[部署樣板回歸](../../../web/tests/deployment-templates.spec.ts) · [目錄契約測試](../../../internal/server/workspace_project_catalog_test.go) |
| CC-AC07 | 由欄位與部署紀錄開同一 `targetId`，儲存觸發、job、路徑再校對新 run 的凍結值。手動目標以已證實候選派送，LOCAL 保留規劃，正式目標只走核准。重送、併發共用目標、CI 遺失回應、補 ref、基底漂移及核准到封存逐一核對。 | AC-04、06～09，DL-04、05、08、09，RR-01～02。CC07 驗 worker＋Runner，CC10 合驗發版。[多目標回歸](../../../internal/orchestration/line_runtime_test.go) · [發版復原](FR1.md) |
| CC-AC08 | 同部署 job 上傳、依同服務／目標／run 下載，核對 bytes 與 SHA-256。驗同 id 重送、變更內容、斷線、超限、過期、舊 run 空清單、跨 repo job／跨區人員。另核對檔案投遞成功與部署終態各自呈現。 | AC-07、09、12，DL-05、08。CC08 驗 PostgreSQL、真實 GitLab／Runner 與故障儲存替身。[部署證據核對測試](../../../internal/gitlab/gitlab_test.go) |
| CC-AC09 | 同目標建三端點，編輯時驗各自 revision、至少一條件與停用。組版衝突、部署失敗／成功各命中對應端點。製造逾時、503、重複回報及 worker 重啟，同事件與投遞 ID 可追，其他端點與正式發版完成，入站 GitLab 仍可核對。 | AC-05、07～09、12，DL-04、08，RR-02。CC09 用受控接收器、Go／資料庫及隔離 GitLab，CC10 合驗。[既有入站回歸](../../../internal/gitlabsync/sync_test.go) |
| CC-AC10 | 桌機 `1440 × 900`、手機 `390 × 844` 走 Logo、切區、警示、拖卡、環境與跨服務、設定草稿。驗鍵盤、Esc 回焦、減少動態、局部捲動、40 px 控制項、空／錯誤、重登與舊深連結。以同版 React、Go、PostgreSQL、受控 CI 串核 SHA 與發版，驗回切續作。 | CC02～CC09 功能回歸，CC10 整合。AC-01、03、07、09～12，AUTH-01～05，RR-05～06。[導覽](../../../web/tests/shell-navigation.spec.ts) · [按需讀取](../../../web/tests/board-route-queries.spec.ts) · [QA 入口](../../../scripts/qa/README.md) |

### 查詢基準與驗收量測

CC01 以 `7be7c09`、隔離 PostgreSQL 16 跑既有單號摘要量測，每組 30 次。FR3 歷史數值來自另一組 PostgreSQL 17.11 環境與設定，各自作基準。兩者 SQL 欄皆只計摘要的資料查詢，授權與交易另計。 [CC01 PostgreSQL 實測](CC01-query.md) · [FR3 量測程式及執行計畫](FR3.md#固定資料集基準)

| 既有情境 | FR3 SQL 次數變化 | FR3 p95 變化 | CC01 SQL 次數／p95 | 回應 JSON |
| --- | ---: | ---: | ---: | ---: |
| 3 repo，每 repo 1 分支 | 25 → 5 | 327.57 → 16.88 ms | 5／3.052 ms | 9,742 B |
| 可見 2 repo，每 repo 1 分支 | 17 → 5 | 552.15 → 11.10 ms | 5／2.568 ms | 6,732 B |
| 3 repo，每 repo 20 分支 | 196 → 5 | 831.38 → 34.25 ms | 5／7.100 ms | 175,954 B |
| 可見 2 repo，每 repo 20 分支 | 131 → 5 | 1,154.36 → 29.71 ms | 5／5.284 ms | 122,062 B |

CC01 瀏覽器替身的組版／封存冷開及前景 60 秒完整看板 GET 為 0 次。100 批、每批 50 卡的封存首屏原始 JSON 為 2,604 B，舊完整清單為 841,610 B。舊根路徑從 session 探測至第一個看板完成共 8 筆 GET、4,023 B 原始 JSON，完整看板為 2,266 B。 [CC01 前端量測](CC01-baseline.md#rr-06-封存首屏與正式入口資料量) · [FR9 歷史證據](FR9.md#rr-驗收與量測)

CC03／CC05 用同一可見範圍與固定試件量 `GET /overview`、單格翻頁、索引首／續頁及既有單號下鑽，記 HTTP 數、SQL 往返（含與不含授權）、原始 JSON 大小、暖機後 p95 與慢查詢計畫。同一可見看板集合增加卡片／目標／指派數時，SQL 往返固定；首頁從一支聚合資料請求取得矩陣及警示，五筆上限與 `totalTickets` 另外核對。

### 原型與本次檢查狀態

| 來源 | 操作與結果 |
| --- | --- |
| 桌機與手機原型 | `1440 × 900` 與觸控模擬 `390 × 844` 的走查已記錄。桌機固定側欄，手機導覽及矩陣各自捲動，實測矩陣可視 356 px、內容 760 px、整頁仍為 390 px。警示及目標對話框 Esc 回焦，抽查的設定欄與分頁為 40 px。原型 CMS DEV 有 7 張示範主單，正式共用試件則驗 Staff DEV 7 卡去重成 6 張。Node VM 也核對原型的 COM-248 進度、CMS COM-246 警示與切區。 [桌機及手機證據](CC01-baseline.md#原型對照) · [設計規範](../../../DESIGN.md) |
| 本交接重驗 | `go test ./internal/board -run '^TestCC01Fixture$' -count=1 -v` 的四個子案例通過。以 Playwright 在隔離目錄執行 `tests/control-center-fixture.spec.ts`，四案通過。Chromium Headless Shell 158 重跑桌機及手機原型的警示、跨服務篩選與切區，主單列為 8 → 6，手機矩陣局部捲動 160 px，兩種尺寸均無頁面例外。 |
| 正式程式回歸 | `7be7c09` 離線安裝、TypeScript／Vite 建置通過。Playwright 的標準 Vite 入口受本機 `EPERM` 阻擋，攔截正式建置資源與 API 後，根路徑 35／35、子路徑登入子集 3／3 通過。暫存測試以同網址導覽代替模擬 303，實際 IdP 回呼列入實機驗收。Go 略過三個需要 TCP listener 的案例後，147 個測試及子測試通過、57 略過，PostgreSQL 單號量測由另一隔離環境補驗。 [回歸命令與限制](CC01-baseline.md#建置及主要回歸) · [PostgreSQL 量測](CC01-query.md) |
| CC10 實測條件 | 使用隔離 `HUSKY_TEST_DATABASE_URL` 執行 `go test ./...`，核對 DB 分支確實執行。在 `web/` 執行 `npm ci`、`npm run build`、`npm test`。備齊兩位具名使用者、企業來源依 ID6、隔離 GitLab／專案 Runner、私有儲存和受控接收器。保留各環境的提交、資料、命令、操作結果、對應 operation／pipeline／job／artifact 與回切證據。 [整合計畫](../implementation-plan.md#本期控制中心實作計畫) · [QA 入口](../../../scripts/qa/README.md) |
