# PL｜外掛 API、YAML 與資料契約

[English](../en/api/plugin-pipelines.md) | 繁體中文

v1 目標契約，介接前請先看[本機整合版契約差異](#本機整合版契約差異)。見[規格](../requirements/plugin-pipelines.md)與[執行語意](../architecture/plugin-pipelines.md)。沿用 [session](session.md)、[部署線](deployment-lines.md)及[部署執行](deployment-line-runtime.md)。不修改既有 runs、外部 Webhook 或產物端點的回應語意。

## 路徑和併發

下表 W 代表 `/api/v1/workspaces/{workspaceId}/plugins`，B 代表 `/api/v1/boards/{boardId}/plugins`，P 代表 `/api/v1/platform/plugins`。B 從授權看板回查工作區，所有子資源驗證完整歸屬。一般成功讀取及修改 200，建立 201，非同步命令 202 回傳 operationId 和查詢位置。時間 RFC 3339 UTC，識別碼以不透明字串傳輸，摘要帶演算法前綴。清單使用 items、nextCursor 和 limit（預設 25、最多 100），固定時間及 ID 倒序，游標綁定範圍與篩選。

| 資源 | 方法與路徑 | 輸入與行為 |
| --- | --- | --- |
| 能力 | GET W/capabilities、B/capabilities | 回傳可見動作、角色與限制原因，每個命令另驗權限 |
| 授權 | GET、PUT W/grants | 工作區管理員管理限定看板的成員能力，禁止自行擴大授權，首位管理員由平台指派 |
| 元件 | GET W/templates、POST W/templates、GET W/templates/{id}/versions | 搜尋名稱、分類及狀態。建立回傳 templateId、draftId、revision |
| 草稿 | GET、PUT W/drafts/{id}，POST 同路徑下的 validate、test、publish | yaml、expectedRevision。驗證回傳 schema、欄位錯誤及執行需求，試跑回 testRunId，發布固定 versionId |
| 版本 | GET W/versions/{id}、GET W/versions/{id}/references、POST W/versions/{id}/disable | 可見引用按板、線、階段列出，無權者只見允許的統計。停用需原因 |
| 映像 | GET、POST W/images，GET W/images/{id}，POST W/images/{id}/approve | Registry 用 reference 與 pullCredentialId，本機以 multipart 上傳檔案及名稱。隔離驗證後回 digest、平台、大小、狀態、引用 |
| 憑證 | GET、POST W/credentials，PUT W/credentials/{id}，POST 同路徑下的 revoke | alias、secretRef、versionIds、destinations、actions。秘密只寫，查詢回遮罩、狀態及輪替時間 |
| Runner | GET W/runners、PUT W/runner-bindings，GET、POST P/runners，POST P/runners/{id}/drain | 平台註冊與撤離。工作區選核准池、容量及併發上限，顯示心跳與相容性 |
| 預設 | GET、PUT B/defaults/{versionId} | 只存開放欄位的 overrides，刪鍵還原。回傳受影響實例 |
| 流程 | GET B/flows，GET、PUT B/flows/{lineId}/{stageId} | 列表一次批次取得摘要，明細含有效值與來源。PUT 原子儲存完整設定與 enabled，停用保留歷史 |
| 檢查 | POST B/flows/{lineId}/{stageId}/validate、同路徑下的 test | 以未儲存內容做驗證或隔離試跑，不產生生效版本 |
| 執行 | POST B/flows/{lineId}/{stageId}/runs | 手動選 sourceRunId、attemptId、expectedRevision、reason，檢查原始證據歸屬 |
| 歷史 | GET B/runs、B/runs/{id}、B/runs/{id}/logs | 可按 lineId、stageId、sourceRunId、status、kind 篩選。明細含組別、嘗試、檢查、來源與允許操作。日誌用 after 游標增量讀取 |
| 命令 | POST B/runs/{id}/retry、cancel、reconcile | 每項均以執行路徑為父。帶 expectedRevision 與 reason；核對只接受有證據的確認或具名放棄，重試回 parentRunId 與新 runId |
| 檔案 | GET B/runs/{id}/outputs/{outputId}/download，PUT 同層 lock | 下載驗權及摘要，鎖定帶 locked、reason。W/images/{id}/lock 同規則 |
| 容量 | GET W/usage、P/usage，GET、PUT W/retention | 位元組、預留、分類、限額、工作區時區、保留天數及保留版數 |
| 清理 | POST W/cleanup/preview、W/cleanup/execute，GET W/cleanup/{id} | previewId 有效 10 分鐘。回傳 included、excluded、reclaimableBytes。執行綁定預覽及政策版本 |
| 作業 | GET W/operations/{id}、W/audit、W/tests/{id} | 異步進度、過濾後的稽核及隔離測試結果，不可跨區讀取 |

更新與狀態命令驗 expectedRevision，初次寫入為 0。產生執行、發布、匯入、啟停和清理等有副作用命令要求 Idempotency-Key。以主體、資源、動作、鍵唯一，重送同內容回原結果，不同內容 409。每次重播仍驗當下權限。流程儲存另送 topologyRevision、defaultsRevision，任何過期整份拒絕，保留客戶端草稿。

## 範本示例與表單

沿用原型的欄位語意。正式格式改為具名參數、結構化命令、顯式能力及輸出 schema。原型的 inline JSON 和陣列位置僅供示範，沒有正式資料搬移。

```yaml
apiVersion: husky/v1
kind: Plugin
metadata:
  name: vulnerability-scan
  displayName: 弱點掃描
  category: security
  version: "1.4.0"
runtime:
  imageId: img-scan
  command: ["/app/scan"]
  args: ["--level", "${parameters.severity}"]
  timeoutSeconds: 600
  cpuMillis: 1000
  memoryMiB: 512
  scratchMiB: 256
inputs:
  source: required
  artifacts: optional
  upstream: []
parameters:
  threshold:
    label: 建議通過分數
    type: integer
    default: 80
    min: 0
    max: 100
    overridable: true
  severity:
    label: 掃描等級
    type: select
    choices: [critical, high, medium]
    default: high
    overridable: true
completion:
  successExitCodes: [0]
  resultFile: result.json
  check: {metric: score, operator: gte, parameter: threshold}
outputs:
  - {name: report, path: scan.json, mediaType: application/json, required: true}
connections: []
```

- YAML 只接受單文件、已知欄位、唯一鍵與安全純量，拒絕自訂標籤、別名、循環與超限。metadata.name 在工作區唯一，版本為不可重用的語意版本。版本解析 imageId 到已核准的固定摘要，工作區不得提供 Docker 任意 flags。
- 型別為 string、integer、boolean、select。伺服器產生表單 schema 並重驗型別、範圍、選項、鎖定和必填。命令以 argv 執行，僅允許完整參數 token 置換為單一引數，不拼 shell。未繫結能力、超出平台上限、任意路徑、缺少宣告皆拒絕。
- source、artifacts 為 required、optional、none。upstream 項定義 name、mediaType、required。目錄 `/husky/source`、`/husky/artifacts`、`/husky/upstream/{name}` 唯讀。`/husky/output` 和 `/husky/tmp` 各實例私有。相對路徑以 output 為根。connections 僅列動作和別名，發布時核對授權，憑證綁定按版本獨立維護。
- 無檢查需求可省略 resultFile 和 check，僅依結束碼與必要輸出判定。宣告檢查時先驗結束碼、結果與輸出，再由 Husky 計算門檻。示例 `{"score":72,"summary":"建議更新套件","reports":["report"]}` 對應 succeeded / advisory；缺少數值、未知報告或不合法 JSON 為 invalid_result。前端文字轉義，報告作附件下載。

## 階段流程範例

```json
{
  "expectedRevision": 3,
  "topologyRevision": 8,
  "defaultsRevision": 2,
  "enabled": true,
  "trigger": "deployment.succeeded",
  "source": {"mode": "sha"},
  "artifacts": {"job": "package", "paths": ["app.jar"]},
  "groups": [
    {"id":"g1","steps":[
      {"id":"scan","versionId":"scan-14","enabled":true,"overrides":{"threshold":85},"onError":"continue"},
      {"id":"docs","versionId":"docs-21","enabled":true,"overrides":{},"onError":"continue"}
    ]},
    {"id":"g2","steps":[
      {"id":"mail","versionId":"mail-12","enabled":true,"overrides":{},"onError":"stop","bindings":[
        {"input":"attachment","stepId":"scan","output":"report"}
      ]}
    ]}
  ]
}
```

trigger 可用 deployment.succeeded、deployment.failed、pipeline.succeeded、pipeline.failed、pipeline.finished、manual。source.mode 可用 sha、prepared（另需已核准 scriptVersionId）、none。啟用需至少一個有效實例。步驟 ID 在流程內唯一，依陣列順序跨組等待；綁定須為前組且型別相容。回應含 revision、各欄位 effectiveValue 與 origin、引用錯誤及允許操作。下例為執行摘要節錄。

```json
{"id":"pr-1248","boardId":"cms","lineId":"normal","stageId":"sit","targetId":"sit-a","sourceRunId":"812","attemptId":"2","pipelineId":"3816","flowRevision":4,"kind":"automatic","execution":"succeeded","check":"advisory","steps":[{"id":"scan","execution":"succeeded","check":"advisory","score":72,"threshold":85}]}
```

## 失敗與機器契約

| HTTP | 穩定錯誤碼 | 處理 |
| --- | --- | --- |
| 400 / 422 | invalid_yaml、invalid_binding、locked_parameter、ambiguous_stage、source_mismatch | 回傳 field、reason，禁止部分生效 |
| 401 / 403 / 404 | unauthenticated、forbidden、not_found | 未登入、無動作權、不可見資源分開處理 |
| 409 | revision_conflict、idempotency_conflict、version_disabled、result_unknown、stale_lease、preview_expired | 附可見的目前修訂或核對動作 |
| 410 / 413 | input_expired、output_expired、size_limit | 已過期保留摘要，拒絕過大物件 |
| 429 / 503 | quota_exceeded、dispatch_paused、runner_unavailable | 不影響原 CI。容量或暫停明示原因，暫時無槽可排隊 |

機器面獨立前綴 `/internal/v1/plugin-runner`，不接受使用者 session 或既有 CI 上傳身分。平台一次性註冊，使用可撤銷的 Runner 身分與雙向 TLS。POST /claims 以 poolId、platform、capacity 領取，204 無工作。回傳 attemptId、leaseGeneration、expiresAt、固定 manifest、短效物件權限。以 POST /attempts/{id}/heartbeat、started、logs、outputs、complete 分別續租、報啟動、按序列上傳遮罩日誌、提交檔案摘要與完成。每次驗機器、世代與歸屬。先驗物件再終結，平台時間判定逾期，重複回報不得重複排下組。

## 持久化與所有權

| 邏輯集合 | 關鍵索引／約束 |
| --- | --- |
| grants、runner_pools、credentials、images、templates、versions | workspace 與資源複合外鍵。名稱及版本唯一。密鑰不入快照 |
| board_defaults、flow_revisions、bindings | board、line、stage 的生效區間不重疊，revision 單調，刪除保留 tombstone |
| events、cursors、snapshots、runs | 來源事件鍵唯一，event 與 binding 唯一，manual request key 唯一。歷史以 board、created_at、id 倒序 |
| steps、attempts、receipts | run 與實例唯一，嘗試序號及租約世代單調，動作鍵唯一。依 pool、state、available_at 領取 |
| objects、leases、pins、usage、cleanup_jobs、audit | workspace、digest、owner 與類別，物件引用計數不能為負。到期及租約索引，稽核按主體和時間查詢 |

實體表統一 plugin_ 前綴。外掛歷史不可因原階段刪除而級聯或反向阻擋。結構異動採增量 migration，保留原 API 相容性。大型檔案與日誌分段進物件儲存，資料庫留摘要及關聯。

## 本機整合版契約差異

上方為目標契約。整合版以 `internal/plugins` 和 `web/src/plugins/api.ts` 為準。部署開關見[維運說明](../../deploy/README.zh-TW.md)。

- W、B 的 `GET /capabilities` 決定入口。`PUT W/grants` 帶 subject、role、選填 boardId，撤權帶 revoke=true。manager 由平台指派，developer 為工作區範圍，reader、operator 可限定看板。管理權與編排權分開授予。
- 修改加 Idempotency-Key，POST 必填。修改既有文件帶 expectedRevision，新增修訂從 0 起。流程另帶 topologyRevision 和 defaultsRevision。錯誤回 code，修訂衝突為 409。試跑及派送回 202 與 testRunId 或 runId，直接查詢 W/tests/{id} 或 B/runs/{id}。清理同步完成，回傳 id。執行紀錄每頁 50 筆，稽核最新 100 筆，其他目錄回 items。
- P/runners 註冊帶 name、fingerprint、platform、poolId、capacity。指紋與池須預先核准。排空後可重新註冊。P/usage 回各區 items。工作區綁定透過 PUT W/runner-bindings，帶 poolId、capacity、concurrency、expectedRevision。
- 映像檔使用單一 Docker save 或 reference 固定摘要。CPU 10–4000 毫核，記憶體 16–4096 MiB，暫存 2–1024 MiB。檔案以 PostgreSQL bytea 儲存，單一步驟輸出上限 64 MiB，機器通道 JSON 上限 256 MiB。日誌只提供結構化結果摘要。
- 機器通道獨立於瀏覽器 API，路徑以 `/internal/v1/plugin-runner` 開頭。事件採唯讀輪詢，外送代理僅送出工作區、家族、執行、步驟、版本識別及核准的別名與動作。容器無外網權限。
