# 上線強化與發版治理契約

[English](../en/api/governance.md) | 繁體中文

本文是 HD 期新增或變更的設定、端點與欄位，均已實作，現行行為以程式為準；實機待驗項目見[整合交接](../tracking/handoff/HD-integration.md)。行為見[產品規格](../requirements/spec.md#上線強化與發版治理規格)，機制見[架構](../architecture/hardening-and-governance.md)。共同格式沿用 [API 範例](README.zh-TW.md)：`/api/v1` 前綴、錯誤 `{code,message?}`、衝突附 `currentRevision`。

## 啟動設定

| 變數 | 套用 | 未設定時 | 任務 |
| --- | --- | --- | --- |
| `HUSKY_ALLOWED_SECRET_REFS` | api、worker | 拒絕所有 `env:` 憑證與 webhook 參照。逗號分隔的環境變數名稱。 | HD01 |
| `HUSKY_GITLAB_ALLOWED_HOSTS` | api、worker | 拒絕所有 GitLab 連線。逗號分隔 `host[:port]`，省略連接埠時只比對 80／443。 | HD01 |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` | api | LDAP 准入群組，或明確開放下一項。 | [TW](session.md) |
| `HUSKY_LDAP_ALLOW_ANY_USER` | api | 預設關閉。開啟即接納所有目錄驗證成功的帳號。 | [TW](session.md) |
| `HUSKY_EMBEDDED_WORKER` | api | 停用，須另外啟動 `worker`。 | HD06 |
| `HUSKY_METRICS_ADDR` | api、worker | 不開管理埠。 | HD06 |
| `HUSKY_GIT_CACHE_DIR` | worker（含 API 內嵌 worker） | 不使用快取。須為絕對路徑、服務帳號擁有的私有目錄（0700），不存在時自動建立；不符合時啟動失敗。 | HD07 |
| `HUSKY_RELEASE_WORKERS` | worker | `4`。 | HD08 |
| `HUSKY_RELEASE_STEP_TIMEOUT` | worker | `3m`。租約固定比逾時長一分鐘。 | HD08 |
| `HUSKY_REQUIRE_SECOND_APPROVER` | api、worker | `false`。`true` 時所有看板強制。 | HD11 |
| `HUSKY_ROLLBACK_ENABLED` | api、worker | `false`。HD00 平台條件確認後才設 `true`；停用時建立退版回 409 `rollback_disabled`。 | HD14 |

保留名稱，列入白名單也拒絕：`HUSKY_DATABASE_URL`、`HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`、`HUSKY_DEV_ADMIN_TOKEN`，以及 `HUSKY_RUNNER_TOKEN_REFS` 指向的變數。

`husky-config check` 讀取資料庫與目前設定，列出被引用的參照名稱與 GitLab 主機、是否已列入白名單；有缺漏時以非零狀態結束。只輸出名稱，不輸出值。

## 管理埠

`HUSKY_METRICS_ADDR`（例如 `127.0.0.1:9090`）開啟獨立監聽，不驗證身分，只應開放給監控網段。公開的 API 埠不提供 `/metrics`，其 `GET /healthz` 行為不變。位址無法監聽時啟動失敗。api 與 worker 在同一主機時須用不同連接埠。

| 路徑 | 回應 |
| --- | --- |
| `GET /healthz` | 200 `{"status":"ok"}`。503 時 `code` 為 `database_unavailable` 或 `worker_stalled`（附 `staleJobs`）。只有執行背景工作的行程檢查心跳。 |
| `GET /metrics` | Prometheus 文字格式。 |

| 指標 | 標籤 | 說明 |
| --- | --- | --- |
| `husky_worker_loop_healthy`、`husky_worker_loop_last_completion_age_seconds`、`husky_worker_loop_errors_total` | `job` | 僅執行背景工作的行程。同一工作有多個迴圈時取最久未完成者。 |
| `husky_queue_due_jobs`、`husky_queue_oldest_due_age_seconds` | `queue`：`gitlab_scan`、`gitlab_events`、`deployment_schedule`、`deployment_runs`、`release`、`webhook_deliveries` | 到期且無有效租約的工作。 |
| `husky_release_jobs`、`husky_release_jobs_paused` | `phase` | 各階段發版數；paused 為停下等待人工處理者。 |
| `husky_webhook_deliveries` | `state`：`pending`、`sending`、`retrying`、`failed` | 投遞堆積。 |
| `husky_gitlab_request_errors_total` | `kind`：`transport`、`auth`、`rate_limited`、`server` | 各行程自行累計 API 呼叫，不含 Git 指令。 |
| `husky_metrics_database_up` | — | `0` 表示本次缺少資料庫指標。 |

佇列、發版與投遞指標讀自共用資料庫，各行程回報相同的值，彙總時用 `max` 而非 `sum`。

## 錯誤碼

| HTTP | code | 情境 |
| --- | --- | --- |
| 400 | `secret_ref_not_allowed` | 參照未列入白名單或為保留名稱 |
| 400 | `gitlab_host_not_allowed` | GitLab 主機未列入白名單 |
| 409 | `second_approver_required` | 沒有發版者以外的有效核准 |
| 409 | `second_approver_forced` | 部署層強制雙人規則時，嘗試關閉看板開關 |
| 409 | `release_frozen` | 凍結期內，`details` 含 `freezeId,endsAt,reason` |
| 409 | `rollback_disabled` | 部署未啟用退版 |
| 409 | `rollback_in_progress` | 看板有未結束的退版 |
| 409 | `rollback_acknowledgement_required` | 有退版保留但未確認，`details` 含 `holdId` |
| 409 | `approval_predates_rollback` | 核准早於退版保留 |
| 409 | `publish_not_abandonable` | 發版工作不在可放棄狀態 |
| 409 | `rollback_version_unavailable` | 封存不符退版條件 |
| 409 | `rollback_target_busy` | 正式目標有進行中或未核對的派送 |
| 409 | `rollback_not_retryable` | 退版不是最近一次的失敗紀錄 |

## 看板治理政策與稽核

| 請求 | 回應 |
| --- | --- |
| `GET /boards/{b}/governance` | `{boardId,revision,requireSecondApprover,secondApproverForced,activeFreeze?,rollbackHold?}` |
| `PUT /boards/{b}/governance` `{expectedRevision,requireSecondApprover}` | 200 同上；過期 409 `revision_conflict` |
| `GET /boards/{b}/governance/events?cursor=&limit=25` | `{items:[{id,at,actorId,actorName,action,subjectId,detail}],nextCursor?}`，新到舊 |

雙人規則（HD11）：

- `GET` 看板可讀者即可查詢；`PUT` 需看板管理權。`activeFreeze` 為目前生效的凍結期（格式見[凍結期](#凍結期)），沒有時省略；`rollbackHold` 見[退版](#退版)。
- `requireSecondApprover` 是看板開關，`secondApproverForced` 為 `HUSKY_REQUIRE_SECOND_APPROVER`；任一為真即生效。強制時送 `false` 回 409 `second_approver_forced`。值未改變時不遞增 `revision`、不記事件。
- 發版與續作由 API 檢查，續作取目前政策與發版當時政策的嚴者。worker 沿用工作固定的快照。
- 發版未帶 `approvalId` 時，雙人規則下優先取發版者以外的最新核准。
- 發版工作與封存的 `policy` 在升級前建立者省略。

稽核事件查詢（HD10）：

- 看板可讀者即可查詢。`limit` 為 1–100；無效時回 400 `invalid_limit`，游標無效回 `invalid_cursor`。
- 回傳本看板事件與所屬工作區的全區事件；後者另帶 `workspaceWide:true`。
- `gitlab.*` 事件只回給看板管理者。
- `actorName` 為寫入當下的顯示名稱，非具名身分為空字串。操作者填寫的原因放在 `detail.reason`。

| action | subjectId | detail |
| --- | --- | --- |
| `release.approved` | 核准 ID | `releaseKey,releaseListId,approvalId,runId,sha,artifactId` |
| `release.publish_requested` | 發版工作 ID | 同上 |
| `release.publish_resumed` | 發版工作 ID | 同上，加 `previousCode` |
| `release.publish_abandoned` | 發版工作 ID | 同上，加 `previousCode,mainSha,reason` |
| `release.priority_updated` | 列表 ID | `releaseKey,releaseListId,priority` |
| `policy.updated` | 看板 ID | `requireSecondApprover,revision` |
| `freeze.created`、`freeze.cancelled` | 凍結期 ID | `startsAt,endsAt,reason`（取消事件的 `reason` 為取消原因） |
| `gitlab.connection_saved` | 連線 ID | `baseUrl,groupIdentifier,includeSubgroups,skipTlsVerify,authentication,tokenReplaced,credentialRef,webhookSecretRef,revision` |
| `gitlab.board_connected` | 看板 ID | `baseUrl,projectPath,credentialRef,webhookSecretRef`（僅手動填寫連線時） |

## 凍結期

| 請求 | 說明 |
| --- | --- |
| `GET /workspaces/{w}/freezes` | 進行中與未來的凍結期；`includePast=true` 含歷史 |
| `POST /workspaces/{w}/freezes` `{boardId?,startsAt,endsAt,reason}` | `boardId` 省略表示整個工作區。`endsAt` 須晚於 `startsAt` 與現在。201 |
| `POST /workspaces/{w}/freezes/{id}/cancel` `{reason}` | 取消，保留紀錄。200；已結束或已取消回 409 `freeze_not_cancellable` |

- 清單回 `{items:[Freeze]}`，依開始時間由早到晚；`includePast=true` 改為新到舊，最多 200 筆。`Freeze` 為 `{id,boardId?,startsAt,endsAt,reason,createdBy,createdAt,cancelledAt?,cancelledBy?,cancelReason?}`。
- 工作區可讀者即可查詢，只回全工作區與自己看得到之看板的凍結期。建立與取消需工作區管理權；指定看板時另須看得到該看板。
- `reason` 必填，最多 500 字。時間為 RFC 3339。
- 期間含開始、不含結束。只阻擋新的發版工作；續作不檢查。多段重疊時，`activeFreeze` 與 `release_frozen` 取最晚結束者。

## 發版

`POST /releases/{listId}/publish` 增加選填欄位。既有呼叫在沒有凍結、保留與雙人規則時行為不變。

```json
{"runId":"…","artifactId":"…","approvalId":"…",
 "rollbackAcknowledgement":{"holdId":"…","note":"本批包含 PAY-130 的修正"},
 "freezeOverride":{"reason":"正式環境付款失敗"}}
```

- `freezeOverride` 只接受 hotfix 批次，其他批次回 `release_frozen`。`reason` 去除前後空白後 1–500 字，否則 400。覆寫時強制雙人規則（`second_approver_required`），續作沿用。不在凍結期時忽略此欄位。
- `policy.freezeOverride` 為 `{freezeId,reason}`；`release.publish_requested` 事件另帶 `freezeId,reason`。
- 發版、封存回應增加 `policy:{secondApproverRequired,freezeOverride?,rollbackAcknowledgement?}`。

| 請求 | 說明 |
| --- | --- |
| `POST /publishes/{id}/abandon` `{reason}` | 200 `PublishJob`，`status:"abandoned"` |
| `PUT /releases/{listId}/priority` `{expectedRevision,priority:"normal"\|"hotfix"}` | 比對看板 revision。已封存或發版中的批次回 409 |

批次優先權（HD16）：

- 需與發版相同的權限。200 回看板（格式同 `GET /boards/{b}`）。
- 409：`release_archived`、`release_publishing`（有未結案的發版工作）、`revision_conflict`。值未改變時不遞增 revision、不記事件。
- 只改變佇列順序與凍結期覆寫資格；列表 revision 不變，既有候選與核准維持有效。
- 看板的 `lists[]` 與部署線的 `releaseBatches[]` 對 hotfix 批次回 `priority:"hotfix"`，一般批次省略。

放棄正式部署（HD13）：

- 需與發版相同的權限。`reason` 必填，去除前後空白後 1–500 字，否則 400。
- 僅限 `main_applied` 且等待人工續作的工作；`PublishJob` 以 `abandonable:true` 標示。部署中、結果未知、歸檔中或已結案回 409 `publish_not_abandonable`。
- `code`、`reason` 保留最後一次失敗內容；放棄原因記於稽核事件。不建立封存，列表重新排入組版，暫存分支由 worker 清除。
- 以相同 `runId`、`artifactId` 再送 `publish` 會回原工作（`status:"abandoned"`）。

## 退版

| 請求 | 回應 |
| --- | --- |
| `GET /boards/{b}/rollback-versions?cursor=` | `{enabled,current?,targets:[{targetEnvironment,current?}],items:[{archiveId,releaseKey,sha,artifactId,publishedAt,publishedBy,targetEnvironment}],nextCursor?}` |
| `POST /boards/{b}/rollbacks` `{archiveId,reason,dataCompatibilityAcknowledged:true,abandonPublishId?}` | 202 `Rollback`。`abandonPublishId` 在同一交易放棄卡住的發版 |
| `GET /boards/{b}/rollbacks/{id}` | `Rollback` |
| `GET /boards/{b}/rollbacks?cursor=` | `{items:[Rollback],nextCursor?}`，新到舊，每頁 25 筆 |
| `POST /boards/{b}/rollbacks/{id}/retry` | 202，僅限 `failed` |

```json
{"id":"…","boardId":"…","archiveId":"…","releaseKey":"…","targetEnvironment":"production","sha":"…","artifactId":"sha256:…",
 "status":"queued|preparing|deploying|succeeded|failed","code":"","reason":"","pipeline":{"id":"","url":""},
 "requestedBy":"…","requestedAt":"…","requestReason":"…","retryable":false}
```

派送給 CI 的變數沿用既有部署契約，另加 `HUSKY_DEPLOY_INTENT=rollback`。CI job 以 `HUSKY_ARTIFACT_ID` 部署既有產物，不重新建置。

- 查詢需看板可讀；建立與重試需與發版相同的權限，停用時兩者回 409 `rollback_disabled`。查詢不受開關影響，`enabled` 供畫面判斷。
- `reason` 去除前後空白後 1–500 字；`dataCompatibilityAcknowledged` 須為 `true`，否則 400。游標無效回 400 `invalid_cursor`。
- `current` 是 `{targetEnvironment,releaseKey,sha,artifactId,deployedAt}`。無法確認正式環境版本時省略，此時最後成功的版本也列入 `items`。頂層 `current` 只在看板僅有一個正式目標時提供。
- 建立依序檢查：`rollback_in_progress`、`abandonPublishId`（`publish_not_abandonable`）、`release_publishing`、`rollback_version_unavailable`、`rollback_target_busy`。不檢查凍結期與雙人規則。
- 僅 `failed` 且其後沒有新的發版或退版時 `retryable:true`；否則重試回 409 `rollback_not_retryable`。重試沿用同一 ID，operation ID 遞增。
- `code`：`production_ref_pending`、`production_ref_changed`、`rollback_target_busy`、`production_lookup_pending`、`production_dispatch_rejected`、`production_failed`、`production_evidence_mismatch`、`rollback_disabled`。進行中的項目會帶等待原因。
- 退版保留以正式目標為單位。`GET /boards/{b}/governance` 的 `rollbackHold` 是最新一筆，`rollbackHolds` 列出全部：`{id,rollbackId,archiveId,releaseKey,targetEnvironment,sha,artifactId,rollbackStatus,requestReason,createdAt}`。
- 保留期間的發版須帶 `rollbackAcknowledgement`（`note` 1–500 字），`holdId` 以 409 回應的 `details.holdId` 為準。同一人重新核准同一候選會更新原核准的時間。
- 稽核事件 `release.rollback_requested`、`release.rollback_retried`：`subjectId` 為退版 ID，`detail` 含 `releaseKey,archiveId,sha,artifactId,targetEnvironment,reason`。
- 停用開關後，尚未派送的退版轉為 `failed`；已派送者繼續核對。
- 通知沿用 `deploy_succeeded`、`deploy_failed`，payload 增加 `intent:"rollback"`。

## 相依服務提示

`GET /releases/{listId}/related-services` 回 `{items:[{ticketKey,boardId,boardName,highestEnvironment?,state:"deployed"|"not_deployed"|"unknown"}]}`，僅含呼叫者可見的看板。

- 依本批卡片的主單號查同工作區的其他服務；本看板不列。沒有項目時回空陣列。`listId` 不存在或無權讀取其看板回 404。
- `deployed`：`highestEnvironment` 是 `DEV`／`SIT`／`UAT`／`PROD`，或未對應角色的環境名稱（排序低於任何角色）。`not_deployed`：只在 local。`unknown`：部署紀錄無法確認目前位置。
- 服務仍有進行中的卡片時只看這些卡片；否則帶正式部署證據的封存視為 `PROD`。
- 前端對 `UAT`、`PROD` 以外的項目顯示提示。此 API 不影響核准與發版。

## 外送端點

端點增加 `format:"husky"|"slack"|"teams"`，預設 `husky`；更新時省略表示沿用。非 `husky` 格式以 `urlRef:"ref:NAME"` 取代 `url`，檔案位於 `HUSKY_WEBHOOK_SIGNING_KEY_DIR`，回應不含網址。目的主機仍須列於 `HUSKY_WEBHOOK_ALLOWED_HOSTS`。

- 聊天格式不接受 `url` 與 `signingKeyRef`，送出時不簽章。回應省略 `url` 與 `urlRef`；更新時 `urlRef` 省略或空白表示沿用。
- 參照只能指向機密目錄內的一般檔案，內容為完整 HTTPS 網址（前後空白忽略）。儲存啟用中端點或更換參照時驗證；每次投遞重新讀取，輪替網址只需換檔。
- 訊息由已保存的事件轉換：結果、服務名稱、目標環境、版本、時間與執行編號。`intent:"rollback"` 顯示為退版。`slack` 送 `{text}`，`teams` 送 Adaptive Card（Workflows webhook）。
- 投遞錯誤碼增加 `url_ref_unavailable`（可重試）。

## Migration 編號

先佔號，避免平行開發衝突。

| 編號 | 內容 | 任務 |
| --- | --- | --- |
| `0027_governance_events.sql` | 稽核事件 | HD10 |
| `0028_board_policy.sql` | 看板治理政策 | HD11 |
| `0029_release_freezes.sql` | 凍結期 | HD12 |
| `0030_publish_abandon.sql` | `abandoned` phase 與相關限制、索引 | HD13 |
| `0031_rollbacks.sql` | 退版工作、退版保留 | HD14 |
| `0032_release_priority.sql` | 批次優先權與佇列 view | HD16 |
| `0033_webhook_format.sql` | 端點格式與網址參照 | HD18 |

程式依檔名順序套用尚未執行者。合併順序與編號不同時，後合併者須確認不依賴尚未存在的物件。
