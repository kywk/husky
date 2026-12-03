# 發佈總控制中心功能對接

以下為下一波開工契約。既有介面以 [React API client](../../web/src/api.ts)、[Go HTTP 入口](../../internal/server/server.go) 及下列專題文件為依據。「新增」項目須在實作時交付正式 handler、資料儲存、型別、錯誤範例與整合測試。路徑若未列明，表中動詞描述的是預定能力。

## 畫面與資料來源

| 畫面與操作 | 目前可沿用的入口 | 本波工作 |
| --- | --- | --- |
| 登入、選區及帳號選單 | OIDC login/callback、session、logout；`api.workspaces`、`api.boards`。見[具名工作階段](session.md)。 | **沿用** IdP/Keycloak 接企業 LDAP。品牌登入入口啟動 OIDC；密碼只送至身分服務。還原上次選區前比對伺服器可見清單，切區取消舊查詢，登出清除快取。具名版現行為部署級全域管理，分區取資料仍逐筆核對資源歸屬。 |
| 首頁矩陣、需要協作 | `api.targetRuntime`、`api.run`、配置與部署快照；傳統環境的 current/lastSuccessful；正式版的發版與封存證據。見[部署執行](deployment-line-runtime.md)、[發版](releases.md)。 | **新增** 工作區聚合讀取，批次產生版本、主單總數、前五筆與警示定位資訊，支援按格查看完整清單。 |
| 跨服務矩陣、工單下鑽 | `api.ticket(workspaceId, key)` 已能取指定單號的各 repo 分支、指派、部署、封存；見[讀取與復原](recovery-and-reads.md)。 | **新增** 可分頁的工作區主單索引及進度不同篩選；選取一筆後沿用單號摘要解開多分支或多線。 |
| 服務看板與部署分頁 | `board`、`boardSync`、`deploymentLines`、`moveCard`、`changeAssignments`、`createRelease`、`targetRuntime`、`runHistory`、`archivePage`／`archive`。見[部署線與指派](deployment-lines.md)、[組版紀錄](run-queries.md)。 | **沿用** board／lines 各自的修訂及命令邊界，依回應更新看板和矩陣。既有工單、run、release 與 archive 深層連結可到達等價內容。 |
| 卡片詳情 | `api.runSummary`、run 明細與 `conflictFiles` 可定位合併步驟。 | **擴充** 單卡讀取或組合既有查詢，以 boardId、cardId、branchRef 篩到該卡。**新增** 討論讀寫與 GitLab incoming MR 查詢。 |
| 接入、發佈線與樣板 | workspace GitLab 設定及專案目錄、`boardSettings`、`updateBoardSettings`、`reconcile`、`updateDeploymentLines` 及版本化[部署樣板](deployment-templates.md)。 | **沿用** 基底分支、多組工單分支 glob、單號擷取、巡檢與收集間隔、credential 參照、入站 webhook、樣板版本與接入預設。前端送出整份拓撲草稿，後端再驗證階段引用、相依循環、活動資料及成功分支碰撞。 |
| 環境 CI/CD 與發版 | `deployCandidate`、`retryRun`、`releaseCandidates`、`approve`、`publish`、`publishJob`；既有 pipeline/job、SHA、環境與產物核對、operation ID 及 dispatch guard。 | **擴充** 目標級觸發／job／收件路徑及 worker 消費設定；保留舊資料預設、自動流程、手動多目標派送與正式核准。 |
| 產物下載、外送 webhook | run／candidate 的 `artifactId` 及部署結果，既有 GitLab 入站事件和 Runner 證據。 | **新增** 檔案上下載與目錄、目標條件訂閱、事件投遞及結果；既有 `artifactId` 本身只表示執行所用產物身分。 |

## 聚合讀取與一致性

- 聚合鍵是 workspace、board、實體 target 與主單號；卡片詳情保留持久 card ID、repo、分支，跨服務彙整只合併同一工作區同主單號的顯示列。未辨識單號的卡保留在看板供處理，不合併成虛構主單。
- 跨 repo 的欄位對齊優先使用既有明確環境角色（DEV、SIT、UAT、正式）與保留的 LOCAL。自訂目標以配置的 GitLab environment 完整值比對；相同值在同一欄列各服務結果，大小寫或路徑不同各自成欄。若只能取得目標名稱或角色相衝，保留服務限定的欄位／槽位並顯示完整路徑。單一格有多個實體目標時標示槽位、顯示各版本，工單總數按主單去重；列版本可下鑽至單一 targetId。展示用名稱改名不改變 targetId。
- 原型示意的主單標題、負責人與語意化版本號須有可查證的來源。缺標題時顯示主單號或分支，缺負責人時省略或顯示「未提供」，缺版本標籤時使用確認的 SHA 或產物識別；缺證據時標示待核對。工作區資料內沒有工單管理欄位時，這一波不建立獨立工單管理系統。
- 首頁以已核對的 **現行快照**（含可追溯的上游內容）去重計算單號、取前五個及產生完整清單；請求固定快照／游標以免換版後前五筆與總數混用。卡片目前放在哪一欄、最近成功或最近一次 run，各有獨立語意。舊版證據不足時回傳待核對／未知；上次確認版本可另列。PROD 只採正式部署證據，rollback 後呈現核實的回滾版本。
- LOCAL 對應未有部署證據的活動工作。已部署但現況不明的項目另列狀態。環境欄由可見看板的配置與現行目標構成，區分未配置、已配置無工單及未知；自訂 staging、跨線共用目標、平行槽位須保留各自識別。共用 target 的部署在該 repo 只算一次。
- 進度矩陣依配置的晉級順序顯示同主單各服務已確認的最高環境；同一 repo 有多分支或平行且無可比順序的路徑時，回傳各自實際位置並可展開。不因同名 stage 或環境合併不同槽位。矩陣查詢先套可見範圍再計數、篩選、分頁；不得以逐卡或逐環境的 HTTP 查詢拼全工作區資料。既有具名版授權與未來部分可見策略替身測試並存。
- 配置草稿沿用 expectedRevision；寫入過期回 409，保留草稿及重新讀取入口。新目標設定實作時與拓撲更新共享一致的修訂檢查或清楚分開資源版本。worker 執行時使用固定的配置及候選快照，之後修改設定不改寫舊 run。舊目標缺少新增欄位時沿用原執行方式，LOCAL 不觸發部署、PROD 只接受核准候選。詳情請見[部署執行與固定分支](deployment-line-runtime.md)。

## 新增能力的前後端交接

| 能力 | 輸入與持久化關係 | 回應、錯誤與驗收 |
| --- | --- | --- |
| 卡片討論 | 經 session／CSRF 驗證後提交 board、card、本文、用戶端請求識別；作者採伺服器認定的具名使用者。留言保存獨立 ID、時間及卡片關聯，按游標讀取。 | 重新整理及重新登入仍可見；相同請求重送僅一筆；拒絕空白與過長本文。文字安全轉義，跨 repo 的相同主單討論可辨識來源。 |
| Incoming MR | 由卡片解析 GitLab 實例、目標 repo 及完整目標分支，用唯讀 provider 查所有來源分支（含可見的跨 repo MR），處理分頁。 | 每筆提供 provider、ID、目標／來源 repo 與分支、標題、狀態及 GitLab 連結。權限不足、外部失敗、零筆與舊快取分開；GitHub PR 留作 provider 擴充。 |
| 產物收件／下載 | 部署端配置的 CI job 在執行後以限制到 repo/run/job 的機器身分上傳；驗證 pipeline、SHA、目標關係，保存不可變檔案與 run／candidate／target 關聯、名稱、長度、內容摘要、收件時間。 | 完成驗證後才可列出與下載；同一收件識別、相同內容重送沿用舊檔，不同內容拒收。限制檔案大小、清理中斷上傳、防止檔名成為檔案路徑；依部署設定定義保留期，過期保留證據。每次下載重查授權，下載可驗摘要。升級前僅有 artifactId 的版本顯示無可下載附件。 |
| 外送 webhook | 每個實體 target 可設定多筆端點，每筆名稱、URL、事件條件、修訂及啟用狀態獨立保存。組版衝突、部署確認失敗、確認成功各自建立穩定事件 ID；同一端點符合任一條件即排入一次。 | 事件與業務結果同交易記錄待送項目，背景傳送採至少一次語意，以事件 ID 供接收端去重。記錄端點、嘗試次數、結果及下次重試時間；單一端點超時與最終失敗可獨立處理。設定外送目的地允許範圍、連線時重驗目的地、限制轉址與逾時，簽章憑證只接受寫入／參照，紀錄遮蔽機密。未配置端點的舊環境保持零投遞。 |

開工時以 [分工任務](../tracking/tasks.md) 鎖定各契約的 HTTP／事件範例與錯誤碼，再同步 Go 型別、migration、React query key、快取失效與整合夾具。核准、發版、runner 回報、具名 session、外送通知各自使用適用的驗證邊界。驗收對應[產品規格 CC-AC01～10](../requirements/spec.md#發佈總控制中心交付規格)。
