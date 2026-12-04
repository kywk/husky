# 部署線執行 API（DL3 與 DL4 介面）

路徑前綴為 `/api/v1/boards/{boardID}/deployment-lines`。讀取沿用看板與 repo 的存取權限，寫入需要開發管理員權限。跨看板識別碼回傳 `404`，設定修訂或執行狀態衝突回傳 `409`。`expectedRevision` 對應 DL1 回應的 `revision`。

工作台的組版紀錄使用 [游標分頁介面](run-queries.md)。本頁的 `GET /runs` 提供完整陣列及原有篩選欄位。

| 方法 | 路徑 | 回應 |
| --- | --- | --- |
| GET | `/runs?lineId=&stageId=&targetId=&releaseListId=&cardId=` | `Run[]`，依建立時間由新到舊排列，篩選欄位皆可省略 |
| GET | `/runs/{runID}` | `Run` |
| GET | `/targets/{targetID}/runtime` | `TargetRuntime`，同一實體目標上的各條線共用同一份結果 |
| POST | `/candidates/{candidateID}/deployments` | `202` 與 `{"runs":[…]}`。送出 `{"expectedRevision":4,"targetIds":["uat-internal","qa-internal"]}` |
| POST | `/runs/{runID}/retry` | `202`。重試指定 run 的目標 |

`Run` 沿用既有執行欄位，另提供 `lineId`、`stageId`、`targetId`、`targetEnvironment`、`configurationRevision`、`candidateId`、`artifactId`。一筆 run 對應一個實體目標，`deployments` 依嘗試順序記錄各次操作。`snapshot.upstream` 固定組版當時所採用的成功版本。`candidateId` 是原始組版 run 的 ID，派送到不同目標時沿用同一 ID。`artifactId` 於核對成功後提供，重試和派送都沿用固定的產物識別碼。`lineId`、`stageId` 識別候選來源，`targetId` 識別此次派送的目的地。目標派送可看到 `queued`、`merging`、`deploying`、`awaiting_reconciliation`、`ref_sync_pending`、`succeeded`、`blocked`、`failed`、`superseded`。 [既有執行欄位](README.md)

`TargetRuntime` 提供 `targetId`、`targetEnvironment`、`state`、`current`、`active`、`latest`、`queue`。`current` 可省略，存在時含 `runId`、`candidateId`、`sha`、`artifactId`、`pipeline`、`deploymentId`、`deployedAt` 及來源 `lineId`、`stageId`。`active` 為目前操作所在的 run 摘要，`latest` 為最近執行摘要，`queue` 依排程優先順序提供待執行摘要。成功回報核對後才替換 `current`。

多目標派送會在同一筆交易檢查設定修訂、目標及候選是否已有成功的部署證據。每個候選與目標組合只建立一筆派送 run，重送相同目標會回傳既有 run。已確認失敗的派送用自己的 run ID 重試，會在既有候選與產物下新增一次嘗試。尚無確定結果的派送重試會喚醒核對。正式發版目標由既有核准、main 快轉與封存流程處理。

## CI 設定快照

新組版與候選派送的 `Run.targetConfig` 保存 `targetId`、`environment`、`successRef`、`configurationRevision` 與有效 `ci`。原始候選及後續目的地各有自己的設定修訂版。建立於 migration 0024 前的 run 可能省略此欄，並沿用既有部署協定。正式部署完成封存後，其實體目標的 `current.archiveId` 可連到該筆正式發版封存。

Husky 觸發 GitLab pipeline 時，以 `HUSKY_TARGET_CONFIG` 傳遞同一份 JSON。部署 Job 有指定名稱時，另傳 `HUSKY_DEPLOYMENT_JOB` 供 CI 的 `rules` 選擇 Job。Job 可從 JSON 的 `ci.artifactPaths` 讀取路徑。成功核對需要符合該 Job 的 GitLab deployment、候選 SHA、實體環境、pipeline 及 `husky-deployment.json`。GitLab 回報失敗且未見指定 Job 啟動時可判定部署前 CI 失敗。Pipeline 回報成功且確認部署 Job 被略過、含重試的相關 Job 均未開始且已略過或取消時，也會記為 `ci_failed`，核對後釋放目標給下一筆排隊工作。 [Deployments API](https://docs.gitlab.com/api/deployments/) · [Jobs API](https://docs.gitlab.com/api/jobs/)

## DL1、DL2、DL4 協調

DL3 重用 `orchestration_runs`、merge steps、dispatch guard 與部署證據。DL4 可在同一個看板交易使用 `orchestration.NewQueries(tx).TargetRuntime(ctx, boardID, targetID)`、`GetRun` 與 `ListLineRuns(ctx, boardID, orchestration.LineRunFilter{…})`。`domain.Run` 含上述欄位。`run.ListID` 在自訂驗收批次保存批次 UUID，`run.ReleaseKey` 沿用批次識別。工作樹在 `/private/tmp/husky-lines-engine`。

## 固定分支（DL7 介面）

舊式 run、新式 run 與候選派送共用部署成功後的 Git CAS。各次執行建立時保存完整的 `successRef`，並在核對部署成功後進入 `ref_sync_pending`。固定分支待同步時，retry 會喚醒同一次同步，採用原分支與部署 SHA。完成後釋放實體目標並喚醒下游。新式候選保留 preview ref 以供日後派送。[成功分支設定與預設值](deployment-templates.md#成功部署分支)

## 整合驗證

目前工作樹的管理沙箱阻擋 `hc send t121`、Docker socket、localhost TCP 與 Unix socket。工作樹交由 root 整合 PostgreSQL 實機測試，測試使用 `HUSKY_TEST_DATABASE_URL`。
