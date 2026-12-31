# HA｜服務、資料與機器通道契約

[English](../en/api/service-ha.md) | 繁體中文

[規格](../requirements/service-ha.md) · [流程圖](../architecture/service-ha.md) · [PL 整合版](plugin-pipelines.md#本機整合版契約差異)

以 `59d1ed1` 為盤點基準。標示「新增」的行為已由 HA02～HA09 實作，逐項證據見各批紀錄與[整合交接](../tracking/handoff/HA-integration.md)，部署設定見[部署手冊](../../deploy/README.zh-TW.md#選配的服務高可用ha)。保留現行瀏覽器路徑、權限、機器訊息與單機預設。

## 既有事件與識別

| 層次 | 去重及關聯範圍 |
| --- | --- |
| 收件 | `POST /api/v1/hooks/gitlab/{connection}` 驗連線、專案與 2 MiB 限制。`gitlab_event_inbox` 以 repository_id、event_id 去重，只保存正規化資料。有效新件提交後回 204，重複及依規則忽略也可回 204。保留 400、401、413 與暫時不可寫 503。 |
| 觀察 | 依啟用時間、重疊查詢與完整補查核對成功證據。觀察模式保留影子紀錄，啟用後不回灌。缺證據等下輪補查，歸屬衝突禁止派送。 |
| 業務事件 | `plugin_events` 唯一範圍為 workspace_id、board_scope、event_key。沿用 pipeline 的種類、實例、專案、pipeline、來源嘗試、UTC 完成時間，或部署的種類、看板、來源執行、目標、來源嘗試。驗明發佈線與階段，保留合法多目標。鎖定工作區，事件與對應的計畫、輸入、證據和歷史在同一交易提交。 |
| 執行 | 來源 `attemptId` 識別原作業。外掛 `runId` 對應 `plugin_jobs.id` 與 Runner 的 `Plan.AttemptID`。重領只增 generation。手動重試另建 runId，保留家族、parentRunId 和完整固定計畫。 |
| 查詢 | `GET /api/v1/boards/{boardId}/plugins/runs/{id}` 及既有輸出下載逐次驗歸屬。操作沿用 Idempotency-Key、expectedRevision 與 reason。不得以收件 ID 代替 runId。 |

新增跨副本結構化紀錄，以服務角色、副本、範圍、來源識別、事件鍵摘要、runId、機器識別、代次及結果串接。欄位按當下可得資料填入，輪詢可獨立成案。提供受權維運查詢排隊原因、最老待辦時間、失聯與待核對數。不得記原始 payload、秘密、工作階段或完整憑證。

實作：機器通道每次呼叫記 `plugin machine call`（role、replica、action、runId、generation、runner 指紋前綴、status、ms，例行續租為 debug）。平台權限 `GET /api/v1/platform/plugins/queue` 回 `items[]`（runId、workspaceId、boardId、queuedSince、generation、reason）與 `summary`（queued、oldestQueuedAt、active、unknown、pendingReceipts、offlineNodes、drainingNodes）。

## 機器通道

沿用 `/internal/v1/plugin-runner` 下的 POST。唯有經 mTLS 驗證且已註冊的唯一主機身分能操作。每次交易鎖定並檢查執行、身分、代次、狀態與 DB 時鐘下的有效期限。完成後只例外允許原身分原代次的相同報告重播。

| 操作 | 目標語意 |
| --- | --- |
| `/claims` | 依池、平台、工作區綁定、容量與排空狀態挑選。保留互斥鎖與 SKIP LOCKED。每台同時一份計畫，容量控制步驟平行度。領取進 preparing，代次加一，租約 60 秒。回應遺失不啟動容器。 |
| `/attempts/{id}/started` | 準備完才送。提交 running 並取得成功確認才啟動。沿用同代有效 running 重送確認，Runner 本地只啟動一次。過期、不同身分或代次拒絕。 |
| `/attempts/{id}/heartbeat` | 只有成功確認才能更新期限。新增下節的有限重連。兩個回收者同時執行仍只轉移一次。preparing 前兩次到期分別等 15、60 秒可重領，第三次 failed。running 到期轉 unknown。 |
| `/attempts/{id}/deliver` | 僅有效 running 可依既有家族、步驟與動作收據送出。先取得唯一外送權，已有成功收據回既有結果，已送但不確定時保留待核對證據，禁止自動重送。一般外送 Webhook 的 X-Husky-Delivery-Id 另行管理。 |
| `/attempts/{id}/complete` | 同一代相同報告摘要可重播成功，異內容拒絕。結果、輸出及收據一致，重送不重計容量。失去執行權後禁止新寫入。 |

### 新增有限重連

現行機器服務端將後端錯誤統一回 409，client 單次續租失敗即取消。改為區分暫時斷線、逾時與明確暫時不可用（503），其他拒絕、身分驗證失敗、格式錯誤及代次失效立即停止。服務無法判別時拒絕。無條件重送 POST 的代理不得用於機器入口。

- 用本機單調時鐘從成功請求的**送出時刻**起算 60 秒，扣 10 秒安全餘裕，並取回傳 expiresAt 扣餘裕後換算的較早期限。初次領取同規則，拒絕已過期回應。時鐘偏差超出部署容許值須阻止接單。
- 正常每 15 秒續租。暫時錯誤以 1、2、4 秒退避，之後上限 4 秒，每次續租請求最多 5 秒。等待與所有請求均受上次確認的安全期限限制。序列化續租，捨棄遲到回應，重試不可自行展延。開始確認與完成僅重送相同內容，外送不套用此策略。
- 失聯先暫停新步驟與外送。期限到或明確拒絕時取消工作、終止本機容器並清理，無法確認清理則隔離該節點。服務以資料庫到期回收。禁止靠重啟 Runner 恢復舊計畫。
- 取消 queued、preparing 轉 canceled，running 轉 unknown。未知只能附證據確認成功或具名放棄為 canceled。僅非試跑且 failed、timed_out 可人工重試。外部效果不明須先核對，重試仍須尊重既有收據。

## 新增 HA 模式與部署條件

1. `HUSKY_HA_ENABLED` 預設 false。啟用時 API 關閉內嵌 Worker，服務共用資料庫、身分與授權配置、加密材料及一致的外掛政策。保留既有 PostgreSQL session。相關角色就緒檢查驗證 schema、資料庫、設定與必要掛載。外掛停機不應拖垮一般 API。區分程序存活與能否接單，撤離先停止接新工作並等待在途操作。
2. 登入限制沿用每滾動分鐘來源 30、正規化帳號 5 及 429。以共享 DB 時間、固定順序鎖兩個鍵，原子檢查與記帳，索引及分批淘汰過期紀錄。不可用回 503，禁止退回程序內計數。預設採 TCP peer，只有列入信任的代理可提供清洗過的來源鏈。避免保存明文帳號。
3. 一般產物 `HUSKY_ARTIFACT_DIRECTORY` 指向同一 POSIX 儲存。由維運預置唯一根目錄標記，對照部署預期值，啟動與讀寫、清理時都驗證，跨機寫讀探針確認可見。以已驗證目錄控制代碼操作，禁止跟隨越界連結。暫存、驗摘要、同檔案系統原子發布，再使資料可查。清理互斥並重驗保留條件，根目錄異常或檔案不明消失時保留待核對紀錄。外掛輸出沿用 PostgreSQL，Runner 私有暫存與可重建快取不共享。
4. 先盤點最新 migration，再新增限流與必要的去重或復原欄位。唯一遷移負責人，舊版可讀，避免更動既有事件鍵。混跑期間維持 HA 關閉。正式切換與回退依[實作計畫](../tracking/implementation-plan.md#ha-實作計畫)。
