# Husky 初版操作指南

本指南適用於自架 GitLab 的開發與驗收環境。具名登入由部署指定的身分提供者驗證，獲准成員以自己的身分管理工作區與部署。開發管理員 Token 供明確啟用的本機開發環境使用。本機隔離環境的入口、憑證位置與維運指令見 [GitLab 與 Runner 手冊](../../lab/README.md)。

部署在子路徑時，請從該路徑登入。以 `/husky/` 為例，健康檢查為 `GET /husky/healthz`，下文所有 `/api/v1/` 路徑均須加上 `/husky` 前綴。看板設定頁會顯示含前綴的 webhook 路徑。

點選 Husky 圖示或標題可回到目前的工作區首頁。桌面從側欄開啟服務看板與「跨服務開發進度」，手機可橫向捲動上方導覽。左下「功能選單」列出可切換的工作區，目前工作區有勾選。選取後會到該區首頁。按 Esc 可關閉選單並回到選單按鈕。

手機看板預設勾選「只看有工單」，需要操作空欄時，取消勾選或展開「前往欄位」，依欄名和工單數選取目的地。部署樣板可依名稱選取。長名稱在導覽及服務頁標題以省略號收合。

## 啟動開發環境與管理 API

1. 準備 Go 1.25 以上與 PostgreSQL。將 `HUSKY_DATABASE_URL` 設到 API 與 worker 的環境，並使用可在目標 schema 建表的資料庫帳號。兩個程序啟動時會自動套用 migrations。
2. 在 API 環境設定 `HUSKY_DEV_ADMIN_ENABLED=true` 與隨機產生的 `HUSKY_DEV_ADMIN_TOKEN`。API 預設監聽 `127.0.0.1:8080`，可透過 `HUSKY_API_ADDR` 設定。管理請求使用 `Authorization: Bearer <token>`。
3. 在 API 與 worker 設定同一份[伺服器參照與 GitLab 主機白名單](#伺服器參照與-gitlab-主機白名單)，未設定時無法接入 GitLab。在不同終端執行 `go run ./cmd/api` 與 `go run ./cmd/worker`。以 `GET /healthz` 確認 API 可連線至資料庫。
4. 以 `POST /api/v1/workspaces` 傳入 `{"name":"Payments"}` 建立工作區，再使用回傳的 `id` 呼叫 `POST /api/v1/workspaces/{id}/boards`。`GET` 同一路徑可查看該工作區的可見看板。

手動接入 GitLab 看板的請求範例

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

`projectId` 使用 GitLab 的數字 project ID，以字串傳入。將兩個 `env:` 參照所指的值放在 API 與 worker 的程序環境。管理員可用 `GET /api/v1/boards/{id}/settings` 取得設定及 `connection.id`。接上 GitLab webhook 時，使用 `/api/v1/hooks/gitlab/{connection.id}`。

使用 `PATCH /api/v1/boards/{id}/settings` 傳入要修改的欄位。看板與工作區樣板的 `baseBranch` 都使用 Git 短分支名，例如 `release/main`，並避開 `husky` 與 `preview` 命名空間。`ticketBranchPatterns` 接受一或多筆 glob，例如 `["ticket/*","hotfix/*"]`，任一規則符合即追蹤該分支。`ticketKeyPattern` 使用 Go 正規表示式擷取工單編號。`scanIntervalSeconds` 預設為 300，`debounceSeconds` 與 `debounceMaxSeconds` 預設為 10 與 60。

更新分支規則後，webhook 與巡檢依新規則建立卡片。既有活動卡片仍會更新 SHA，也會反映分支刪除或恢復。巡檢須讀完所有分頁並確認分支缺失，才會標記刪除。可從 `GET /api/v1/boards/{id}/sync` 查看同步錯誤與最近一次成功巡檢時間。

以 Docker Compose 部署時，安裝、備份、升級與回切步驟見[部署手冊](../../deploy/README.md)。

升級既有安裝時，先暫停舊版 API 與 worker，再啟動新版，讓兩個程序使用同一版資料庫結構。升級會更新邏輯階段與 API 欄位，沿用既有 GitLab 實體環境映射、歷史 pipeline 與部署目標。新接入的服務預設使用 DEV、SIT、UAT。整合程式請依[新版 API 範例](../api/README.md)更新。

需要正式部署 job 的 repo 可設定 `{"productionEnvironment":"production"}`，填入實際 GitLab 環境名稱。正式 job 須使用核准時的產物並回報證據。空字串表示完成 main 快轉即可封存。

從 `GET /api/v1/boards/{id}/lines` 查看部署線、實體目標、活動批次和指派。管理員可用同一路徑的 PUT 發布設定，使用 `PATCH /api/v1/boards/{id}/lines/assignments` 可移動單筆指派或將同一張卡加入多個目的地。寫入請帶上最新 `revision` 作為 `expectedRevision`，收到 409 時重新讀取後再確認要提交的變更。 [部署線 API](../api/deployment-lines.md)

## 伺服器參照與 GitLab 主機白名單

操作者可以在畫面填寫 GitLab 網址與 `env:NAME` 參照。可以引用哪些變數、可以連到哪些主機，由維運人員在 API 與 worker 的啟動環境決定。

| 環境變數 | 內容 | 未設定時 |
| --- | --- | --- |
| `HUSKY_ALLOWED_SECRET_REFS` | 可引用的環境變數名稱，逗號分隔，不含 `env:` | 拒絕所有 `env:` 權杖與 webhook 參照 |
| `HUSKY_GITLAB_ALLOWED_HOSTS` | 可連線的 `host[:port]`，逗號分隔。省略連接埠時只允許 80（HTTP）與 443（HTTPS） | 拒絕所有 GitLab 連線 |

`HUSKY_DATABASE_URL`、`HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`、`HUSKY_DEV_ADMIN_TOKEN` 與 `HUSKY_RUNNER_TOKEN_REFS` 指向的變數是保留名稱，列入白名單也無法引用。Runner token 對照本身由維運設定，不必列入白名單。請讓 API 與 worker 使用相同的 `HUSKY_RUNNER_TOKEN_REFS`，兩邊的保留名稱才會一致。

升級既有安裝前，載入目標部署的 `HUSKY_DATABASE_URL`、`HUSKY_RUNNER_TOKEN_REFS` 與上述白名單，執行 `go run ./cmd/husky-config check`。指令只讀取資料庫，列出使用中的參照名稱與 GitLab 主機，並標示「已列入」、「缺漏」或「保留名稱」，不輸出機密值。有缺漏或保留名稱時以非零狀態結束。依結果補齊白名單，或改用其他變數名稱並更新連線設定，通過後再啟動新版。

儲存設定時若遭拒，畫面會指出是參照或主機未列入白名單，該次變更不會儲存。升級前已存在而未列入的連線，會停止巡檢、組版與部署，並在看板顯示分支同步異常。

## 監控與背景工作

背景工作（同步、組版、部署、發版、通知與清理）可由獨立的 `worker` 行程執行，或內嵌在 API 行程：

| `HUSKY_EMBEDDED_WORKER` | 行為 |
| --- | --- |
| `true` | API 行程同時執行背景工作。 |
| `false` | 只提供 API 與網頁，須另外啟動 `worker`。 |
| 未設定 | 有 `HUSKY_BUNDLED_WEB_DIR` 時沿用內嵌並記錄淘汰警告，否則不內嵌。請改為明確設定。 |

設定 `HUSKY_METRICS_ADDR` 後，該行程另開管理埠提供 `/healthz` 與 `/metrics`。管理埠不驗證身分，請勿對外公開。分開部署時 api 與 worker 都要設定：worker 的健康檢查反映背景迴圈是否停滯；worker 停止時其管理埠無法連線，api 端的最舊到期工作年齡會持續增加。GitLab 錯誤與投遞堆積不會讓健康檢查失敗，請以指標告警。指標清單見[治理契約](../api/governance.md#管理埠)。

## Git 物件快取（選用）

repo 較大、組版與發版花在下載的時間偏長時，在 worker 環境設定 `HUSKY_GIT_CACHE_DIR`（API 內嵌 worker 時設在 API）。填絕對路徑，目錄須由服務帳號擁有且權限為 0700，不存在時自動建立。請放在本機磁碟，並與附件、憑證等目錄分開；快取內只有 Git 物件與分支名稱，不含權杖與遠端網址。

每個專案保留一份全部分支的副本，磁碟用量約等於各 repo 大小。快取損毀時會自動刪除重建，日誌記錄 `rebuilding Git cache`。移除變數並重新啟動即可停用，目錄可在服務停止後整個刪除。

## 發版併發與逾時

worker 同時處理多個看板的正式發版，慢的 Git 操作不會讓其他看板排隊。以下設定套用於執行 worker 的程序（含內嵌 worker 的 API），格式錯誤時啟動失敗。

| 變數 | 內容 | 未設定時 |
| --- | --- | --- |
| `HUSKY_RELEASE_WORKERS` | 同時推進發版步驟的數量，正整數 | `4` |
| `HUSKY_RELEASE_STEP_TIMEOUT` | 單一步驟的時限，例如 `3m`、`10m` | `3m` |

認領租約固定比步驟時限長一分鐘。worker 重啟或步驟逾時後，中斷的工作要等租約到期（預設最長 4 分鐘）才會接手，並先查回原派送操作，不重複派送。調高時限也會拉長這段等待。多個 worker 程序請使用相同的時限。

## 管理員接入 GitLab

具名登入模式開啟後，每位獲准登入的成員都能管理現有及後續新增的工作區、repo、樣板與部署。

1. 從左下「功能選單」選取工作區，再開啟選單中的「工作區 GitLab」。輸入實例網址。可填群組的數字 ID 或完整路徑（如 `team/platform`），再決定是否列出子群組的專案。指定群組時，清單顯示該範圍擁有的專案。群組留空時會搜尋整個實例。
2. 驗證方式可選「無（僅公開專案）」、「GitLab Access Token」或「伺服器權杖參照」。Access Token 支援個人、群組及專案權杖，讀取清單需要 GitLab 的 `read_api` 或 `api` scope。使用伺服器參照時，請在 API 與 worker 提供對應的 `env:NAME`，並請維運人員將名稱列入[白名單](#伺服器參照與-gitlab-主機白名單)。GitLab 主機也須列入白名單。若要直接貼入權杖，部署時請以 `openssl rand -base64 32` 生成金鑰，將同一個持久的 `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY` 設到 API 與 worker。更新同一實例的權杖會套用到使用該工作區連線的看板。 [GitLab REST API 驗證](https://docs.gitlab.com/api/rest/authentication/)
3. 按「儲存並查看專案」，搜尋或載入更多專案，點「選取」後確認看板名稱與部署設定。沒有工作區樣板時，基底分支帶入 GitLab 的預設分支。接入時可新增多組分支規則，並在「GitLab 環境映射」新增、改名或移除階段。GitLab 環境名稱須與 CI/CD 定義一致，例如將「灰度驗證」對應至 `staging/blue`。保留預設 UAT 列會保留驗收批次與正式發版階段。全部移除可先使用追蹤階段。
4. 在 GitLab 專案的 **Settings → Webhooks** 設定 `POST /api/v1/hooks/gitlab/{connection.id}`，填入 `webhookSecretRef` 對應的 Secret token，勾選 **Push events** 與 **Pipeline events**。HTTP 204 表示通知已保存、已收過，或屬於系統略過的事件。確認 GitLab 能連到 API 位址，並依專案的 CI 契約啟動部署。[CI 部署契約](../tracking/handoff/T08-gitlab.md) · [GitLab Webhooks](https://docs.gitlab.com/user/project/integrations/webhooks/)
5. 為各 GitLab 專案配置部署 job 專用的 `HUSKY_RUNNER_TOKEN`，並讓 API 從 `HUSKY_RUNNER_TOKEN_REFS` 取得同一權杖。Runner 在部署前應以實際 checkout 的 SHA 呼叫 Husky 驗證，收到 HTTP 204 才繼續。[Runner 驗證接法](../tracking/handoff/T08.md#runner-驗證)
6. 用一條符合規則的測試分支 push，確認 worker 將卡片加入 local。使用具有看板讀取權限的身分呼叫 `GET /api/v1/boards/{id}/sync`，查看最近的巡檢時間、最近成功時間和待重試錯誤。若既有環境已部署，先核對實際版本與基準。首次部署的空環境可由 main 起步。

建立看板前，Husky 會用工作區連線重新查核專案是否仍可讀取且位於設定的群組範圍。若訊息指出設定已更新或專案已移出群組，重新載入「GitLab 設定」並從最新清單選取專案。

建立後可從看板「接入設定」修改分支規則與工單編號擷取規則，例如由 `ticket/PAY-123-api` 擷取 `PAY-123`。從「發佈線設定」的「實體目標」調整 GitLab 環境，或從「部署流程」調整階段用途、順序與組版來源。要為個別專案指定憑證，可從「接入服務」選「手動接入」。實際部署需要相應的 CI/CD 觸發、Git ref 寫入與保護分支權限。

工作區的 GitLab HTTPS 連線預設驗證伺服器憑證及名稱。使用自簽憑證的受信任內網 GitLab 時，可在「GitLab 設定」勾選「忽略 TLS 憑證驗證」並儲存。此設定套用至該連線的專案清單、GitLab API 與 Git 操作，取消勾選並儲存即可恢復驗證。

## 開發者移卡與查看組版

1. 選取工作區並切換至對應服務。第一次 push 後，可在只追蹤分支的 local 欄位找到卡片。若找不到，先查看看板上方的分支同步狀態，再核對 repo、分支比對規則及 webhook 送達紀錄。
2. 拖卡到 dev 或 sit，依希望合併的先後排序。同一列表持續異動時，預設在最後一筆後 10 秒、最長 60 秒收集變更。已釋出的工作可能仍在等待上游或環境佇列。
3. 開啟本次組版紀錄，查看預覽使用的基底、繼承版本與各卡片 SHA。卡片抵達目標列表時，仍須查看部署結果才能判斷測試環境是否已納入該版本。
4. 從 DEV 拖到 SIT 後先看 SIT。SIT 成功會帶動 DEV 重建。在原分支繼續 push 時，系統依卡片當前所在列表重新計算。

GitLab 建置在部署 job 開始前失敗，或 pipeline 結束且確認部署 job 被略過、所有嘗試均未開始時，該次執行會顯示「CI 失敗」。Husky 核對目前環境後會釋放目標，接續處理排隊中的組版。

### 查看卡片與交接留言

1. 在服務看板雙擊卡片，或點觸卡片的「詳情」按鈕。也可以用 Tab 移到「詳情」後按 Enter。卡片網址可直接開啟同一張卡片，按 Esc 或「關閉」回到看板。
2. 核對服務、GitLab 專案與完整分支。規劃位置列出目前的部署線指派，已部署環境列出可確認包含該卡的現行版本。從合併衝突的組版連結可查看步驟、來源 SHA 與衝突檔案。
3. 「合併請求」列出以此分支為目標的 GitLab MR，包含來源分支、狀態及原始連結。清單暫時無法更新時會顯示上次查詢時間。可用「更多合併請求」翻頁，或重新整理該區段。
4. 具名登入後，在「討論串」輸入最多 4,000 字的純文字。送出失敗會保留本文，可直接重試。留言會在重新整理及重新登入後保留。同一主單在不同服務或分支上的卡片各有自己的討論串。

## 測試與正式發版

1. 建立或選擇對應的 release 列表，將本批工單移入並排序。新列表使用同一服務內唯一的識別碼，例如 `20261219`。不同 release 共用該服務的一個 UAT，依序部署。
2. 點看板右上方的「UAT 部署資訊」開啟對話框，測試前核對現行 release、組版編號、SHA 與產物。例如 A #3 是最近成功版本、B #4 正在部署時，等待 B 有明確結果，再開始 B 的 UAT。
3. 對已驗證的 UAT 現行候選登記 UAT 結果。正式發版應選取同一批次與候選，確認 main 基底與列表內容仍相符。若已變動，依新候選重新部署、驗證。
4. 查看發版進度。「可續作發版」會顯示原因。若 GitLab 拒絕建立正式 pipeline，請修正 CI 的 workflow 或 job 規則，再點「續作同一批發版」。系統沿用原核准、已快轉的 main SHA 與驗收產物，開始一次新的部署嘗試。若已有 pipeline，先依頁面連結檢查失敗原因。
   - 「正式部署待核對」表示 Husky 正在以原派送操作查回 pipeline，或正在核對部署證據。請等待自動更新，可從頁面的 pipeline 連結查看上游進度。核對期間原目標仍由此發版占用。
   - 「需重新驗證」表示需依新候選完成 UAT 部署，再重新核准。[發版 API](../api/releases.md)
5. 正式發版完成後，點「查看封存快照」，或從服務看板的「發版封存」查閱。[查閱發版封存](#查閱發版封存)

### 放棄正式部署

main 已快轉而正式部署確定失敗、短期內無法修復時，在發版工作按「放棄正式部署」並填寫原因。放棄後該工作結案，看板可建立其他發版；本批列表與卡片保留、不建立封存，main 的內容不會復原。要再發版本批，等重新組版後部署驗收環境並重新核准。

部署中或結果未知時沒有這個按鈕，請先依 pipeline 連結核對結果。

### 退版

正式環境的新版本有問題時，可重新部署先前成功上線的產物。main 保持不變，不重新建置，也不受凍結期與雙人規則限制。部署未啟用退版時看不到入口。

1. 在服務看板的「發版封存」或「環境部署」按「退版」。先核對「正式環境現行版本」。清單只列同一正式目標上成功部署過、且與現行版本不同的版本；現行版本無法確認時，最後成功的版本也會列出。
2. 在要回復的版本按「退到此版本」，填「退版原因」，確認舊版本與目前資料相容後勾選，再送出。Husky 不會還原服務的資料庫遷移。
3. 在同頁「退版紀錄」追蹤進度，頁面會自動更新。退版進行中不能建立其他退版或正式發版。「退版部署待核對」表示正在查回部署結果，請從 pipeline 連結核對。
4. 「退版失敗」時依原因與 pipeline 修正後按「重試退版」。只有最近一次、且之後沒有新發版或退版的失敗紀錄可以重試。
5. 正式部署確定失敗而發版工作仍未結案時，在該批次發版頁按「放棄並退版」。送出退版會同時放棄該工作，退版原因也記為放棄原因。

退版完成，或部署失敗但環境可能已變動後，服務看板各頁顯示「正式環境落後 main」。下一次正式發版時：

- 送出後依提示填寫「退版處理說明」（本批如何處理問題），再送一次。說明記於發版工作與封存。
- 退版前的核准失效。回到發版頁重新核准要發版的候選；驗收環境已換版時，先重新部署再核准。
- 該正式目標部署成功後，提示自動解除。

退版要求與重試列在「操作紀錄」。

### 雙人規則

要求「核准者不得為發版者」時，在服務看板的「接入設定 → 發版治理」開啟並儲存。開啟後，發版與續作都須由該候選核准者以外的成員執行；核准者送出時會被拒並顯示原因。另一位成員直接發版，或另一位成員核准後再由原核准者發版皆可。發版封存會記錄當時是否啟用。

看板成員都能修改這個開關。需要全部看板強制且無法在畫面關閉時，請維運人員在 API 設定 `HUSKY_REQUIRE_SECOND_APPROVER=true` 並重新啟動；格式錯誤時啟動失敗。本機開發 Token 登入只有單一身分，啟用後無法自行核准又發版。

### 發版凍結期

1. 在服務看板的「接入設定 → 發版治理 → 發版凍結期」選適用範圍（本看板或整個工作區），填開始時間、結束時間與原因後建立。時間以瀏覽器時區輸入。
2. 凍結期內送出新的發版會被拒，發版頁顯示解除時間與原因。凍結開始前已建立的發版工作仍可續作完成。核准驗收與部署驗收環境不受影響。
3. 要提早解除時按「取消凍結期」並填原因；紀錄保留。建立與取消都列在「操作紀錄」。
4. 凍結期內只有 Hotfix 批次可以發版：送出時填「覆寫凍結期理由」，且發版者不得是核准者（即使看板未開雙人規則）。理由記於發版工作、封存與操作紀錄。

### Hotfix 批次插隊

1. 在 release 發版頁按「標為 Hotfix」。看板、部署佇列與批次清單會標示「Hotfix」。
2. 同一部署環境的等待佇列中，Hotfix 批次排在一般批次之前；已在進行的組版與部署不會中斷。Hotfix 仍在等待卡片異動穩定（debounce）時，佇列會等它。
3. 組版、部署驗收環境、核准與發版規則和一般批次相同。多個 Hotfix 之間依原本的先後順序。
4. 按「取消 Hotfix」恢復一般順序。批次有未結案的發版工作時不能變更。

自訂部署線也可建立 release。從該線的「新增 release」選擇驗收部署階段與正式發版階段，再把本批工單指派到新批次。驗收時由批次的管理按鈕開啟發版頁，核對指定環境上的現行組版與產物後，依序核准、發版與查閱封存。工單在其他線的指派可繼續部署。

### 相關服務提示

發版頁的「相關服務」列出本批主單在同工作區其他服務的最高已確認環境，只列你看得到的服務。尚未確認到 UAT 或正式環境者標示「未到 UAT」。這只是提示，核准與發版照常可用；請自行向該服務確認是否需要一起上線。顯示「部署位置無法確認」時，到該服務看板核對部署紀錄。

## 查閱發版封存

1. 在服務看板選「發版封存」。清單從最新的批次開始，每頁最多顯示 25 筆摘要。用「下一頁」查閱較早的批次，用「回到最新紀錄」回到第一頁，也可用瀏覽器的上一頁返回剛才查閱的頁次。
2. 展開一筆摘要，查看發版當時的工單順序、SHA、產物及 pipeline。「核准者」與「發版操作者」各自記錄當事人的 Husky 使用者 ID。即使 UAT 換版或工單分支已刪除，仍可用快照追溯。
3. 在「工單摘要」點 `release/<批次>` 可直接開啟對應的快照。分享該網址時，收件人須有該服務看板的可見權限。點「回到封存清單」可瀏覽該服務的最新封存。

## 查閱看板操作紀錄

1. 在服務看板選「操作紀錄」。清單由新到舊列出時間、操作者、動作與內容，每頁 25 筆，用「下一頁」與「回到最新紀錄」翻閱。
2. 目前記錄核准驗收、要求正式發版、續作發版、放棄正式部署（含原因）、要求與重試退版（含原因）、修改發版治理政策、建立與取消凍結期、變更批次優先權、凍結期覆寫理由、接入 GitLab 專案，以及儲存工作區 GitLab 連線。重複送出同一個核准或發版只記一次；停下的發版按續作時另記一筆。
3. GitLab 連線的紀錄標示「整個工作區」時，會出現在該工作區每個服務看板。只有看板管理者看得到連線紀錄。紀錄只含網址與參照名稱，不含權杖或密鑰。
4. 紀錄只能新增，無法修改或刪除。升級前的操作不會回補，請以發版封存查閱較早的核准者與發版者。

## 核對工作區的現行版本與跨服務工單

1. 點 Husky 回到目前工作區的「環境部署總覽」。每列對應一個服務看板，每格的數字是已核對的相異主單數。點版本可查看該實體部署目標的版本證據與完整工單。若一格超過五張，點「…」查看該環境欄的完整清單。
2. 點 LOCAL 的「本機開發」進入服務看板。環境顯示「未配置」、「尚無部署」或「待核對」時，可從可用的組版連結追查。展開「需要協作」中的衝突卡片或組版，可定位發生衝突的服務分支。
3. 從側欄開啟「跨服務開發進度」，依環境查看每張主單的服務位置。勾選「只看進度不同」縮小範圍。點服務開啟對應卡片，若有多條分支，先展開服務再選分支。點主單號可進入「工單摘要」，從同頁輸入其他主單號，或查看指派、組版與發版封存。
4. 分頁期間會保留原查詢快照。要核對剛完成的部署，點「重新載入總覽」或「重新載入主單」。快照到期時，依畫面提示取得最新資料。窄螢幕可在矩陣內左右捲動，最左欄會保留服務或主單名稱。

A/B 分別配置可獨立部署的目標，例如「部署槽 A」與「部署槽 B」。點開各欄位的部署目標，核對該槽的組版、候選 SHA、產物、部署 ID 和最近失敗。CI 若取得同一目標及候選的外部控制器回條，畫面會附部署時路由權重與觀測時間。

## 部署線的候選派送與重試

- 共用實體環境的階段共用同一份部署進度。查看目標的現行 SHA、產物及最近一次執行，核對正在部署的線與目前可驗收的版本。
- 上游組版或 CI 失敗時，下游保留現行部署並顯示等待。上游新版本成功部署且完成成功分支同步後，會帶動設定為繼承該目標的下游重新組版，空欄位也會納入排程。
- 候選取得成功部署證據後，可以從組版明細選取多個目標派送。各目標使用同一個 SHA 與產物識別碼，並有各自的執行紀錄。
- 某個目標失敗時，從該目標的執行明細重試。CI 回報不明時，重試會再次查詢原操作。固定分支待同步時，重試會補寫該次部署的 SHA。
- 接入自訂目標時，GitLab CI 使用 `HUSKY_ENVIRONMENT` 指定實體環境。收到 `HUSKY_ARTIFACT_ID` 時，部署 job 須取得該識別碼指向的既有產物並回報實際 SHA 與 digest。退版派送另帶 `HUSKY_DEPLOY_INTENT=rollback`，job 不得重新建置；各服務完成此調整後才可啟用 `HUSKY_ROLLBACK_ENABLED`。 [部署線執行 API](../api/deployment-line-runtime.md) · [GitLab Pipelines API](https://docs.gitlab.com/api/pipelines/#create-a-new-pipeline)

### 下載 CI 回傳的產物

1. 從服務看板開啟部署目標，或在「環境部署」展開對應的目標，再切到「產物下載」選擇執行與版本。也可從「組版紀錄」開啟組版明細，再展開「產物下載」。組版明細會列出該次執行各目標的收件紀錄。
2. 核對目標、候選 SHA 及 Pipeline／Job，點選附件的「下載」。可將畫面上的 SHA-256 與 `shasum -a 256 <檔案>` 的結果比對。收件時間和保存期限會隨附件顯示。
3. CI 剛結束時可按「重新整理附件」。舊組版可能只有部署用的產物識別碼，附件區會顯示空清單。過期附件保留收件紀錄與 SHA-256。實際部署結果可在「部署紀錄」核對。

管理員在目標的 CI/CD 設定填入 GitLab 部署 Job 完整名稱與 repo 相對檔案路徑，並在同一個 job 載入 CI 範本。檔案預設最多 100 MiB、保存 30 天。 [Runner 設定與重驗](../tracking/handoff/CC08.md) · [CI 範本](../../ci/husky-artifacts.gitlab-ci.yml)

## 使用 Web 部署工作台

### 具名登入

1. 從部署入口或同事提供的深連結開啟 Husky。點選「使用 SSO 登入」，在 Keycloak 使用維運人員核發的 Husky 帳號登入。若部署已啟用企業身分來源，可在身分提供者的登入畫面選用。
2. 登入後回到原頁，可從左下「功能選單」核對自己的顯示名稱。從部署入口進入時，Husky 會先確認最近開啟的工作區仍可存取。若工作階段失效，從「登入工作區」重新登入即可繼續。
3. 每位獲准成員都有全域管理權，可直接切換現有工作區或新增工作區，並管理服務看板、部署樣板、卡片、UAT 與正式發版。操作仍須遵守工作區資源歸屬、修訂版與候選驗證條件。操作紀錄使用個人的 Husky 使用者 ID，可在樣板版本歷史等畫面核對。
4. 使用完畢後從「功能選單」點選「登出」。若 Keycloak 顯示登出確認頁，完成確認以結束身分提供者的工作階段。

### 本機開發 Token 登入

先啟動 Husky API，並在 API 程序啟用開發管理員。從專案根目錄啟動前端。

```sh
cd web
npm ci
HUSKY_API_PROXY_TARGET=http://127.0.0.1:8080 npm run dev
```

開啟 Vite 顯示的本機網址，在登入畫面輸入 API 程序配置的開發管理員 Token。Token 保留在目前頁面的記憶體，重新載入頁面後需再登入。

### 使用工作台

1. 從「功能選單」切換工作區，再從導覽列選取服務。選單中的「接入服務」可從工作區的 GitLab 清單選取專案建立看板，也可手動接入；「工作區 GitLab 設定」可一併設定外部議題連結範本（如 `https://jira.example/browse/{ticketKey}`）。首頁與「跨服務開發進度」頂部皆提供全域工單搜尋欄，可依主單號直接跳轉。「發佈線設定」可透過頁首的「服務」欄位換到同一工作區的其他服務。從看板的「接入設定」可修改分支規則、對既有活動卡片執行「回溯重算單號」（支援預覽）、一鍵複製 webhook 路徑或送出環境核對要求。
2. 服務看板頂部支援依單號／分支文字與「僅看異常（衝突／分支已刪除）」篩選卡片。從卡片標題、分支名稱或空白處拖曳，依插入線確認排序或跨欄位置後放開；也可用卡片的「移動」按鈕選擇目的欄位與位置。雙擊卡片、點「詳情」或由跨服務／工單頁連結進入，均開啟同一個卡片詳情對話框，內含可編輯的主單標題／備註、外部議題連結、可直連操作的規劃位置（移動卡片／同時發佈）、部署證據、合併衝突、合併請求與可編輯／刪除本人留言的討論串。若遠端分支已刪除，詳情內提供「封存孤兒卡」（須填原因並留稽核）。
3. 在「環境部署」選取或展開實體目標，可查看已確認或最近確認的版本、SHA、部署時間及等待批次。從看板欄首、環境部署或發佈線實體目標皆開啟單一「部署目標對話框」，內含「環境與 CI/CD」、「產物下載」、「外部 Webhook」三個分頁。
4. 從「組版紀錄」、「發版封存」與「操作紀錄」可使用「上一頁」、「下一頁」與「回到最新紀錄」瀏覽游標分頁。切回「看板」時會重新取得卡片順序與部署資訊。
5. 從 release 欄位的管理按鈕進入 UAT 與發版頁。核對組版 SHA 與產物後送出核准或發版；退版若因外部結果不明處於 `unknown` 狀態，管理員於確認實際環境後可在退版頁執行「放棄退版」（須填原因並留稽核）解除看板鎖定。

### 設定外部 Webhook

1. 從看板欄首或「環境部署」開啟對應目標，再切到「外部 Webhook」。也可從「發佈線設定 → 實體目標」選取已儲存的目標。舊版正式環境若另有設定，可從同一頁的「正式部署的外部 Webhook」進入。
2. 按「新增 Webhook」，填寫名稱並選擇通知格式。「Husky（簽章 JSON）」填寫平台允許的 HTTPS URL 與簽章金鑰參照；「Slack」或「Microsoft Teams」改填網址參照（見下方說明）。勾選至少一個事件再儲存。同一實體目標可新增多個端點，各端點都能獨立啟用。若其他操作者已更新設定，畫面會保留草稿，供比對後再次儲存。
3. 點「投遞紀錄」可查結果、嘗試次數、HTTP 狀態及下次重試時間。仍在使用中的端點修訂若投遞失敗，可按「重試投遞」。移除端點後，展開「已移除的端點」查閱其投遞歷史。 [平台設定與接收端驗章](../tracking/handoff/CC09.md#平台設定及回切)

聊天網址取得者即可發訊息到頻道，因此不在畫面填寫。請平台人員把 Slack Incoming Webhook 或 Teams Workflows webhook 的完整網址存成 `HUSKY_WEBHOOK_SIGNING_KEY_DIR` 內的檔案（API 與 worker 都要掛載），並將網址主機加入 `HUSKY_WEBHOOK_ALLOWED_HOSTS`。檔名 `release-chat-url` 即填 `ref:release-chat-url`。儲存後畫面不顯示網址；退版結果以「退版成功」「退版失敗」呈現，沿用部署成功與部署失敗的勾選。

### 部署企業 LDAP 具名登入

Husky 直接透過加密連線（`ldaps://` 或 `ldap://` 搭配 `StartTLS`）對接企業 LDAP／Active Directory，採「服務帳號查詢 DN → 使用者 DN Bind 驗密 → 群組准入檢查」雙階段流程。瀏覽器於登入頁提交企業帳密至 `POST /auth/login`，驗證成功後由 Go API 簽發 `__Secure-husky_session` Cookie 與 CSRF Token。

| API 環境變數 | 設定 |
| --- | --- |
| `HUSKY_AUTH_MODE` | 設為 `ldap`。移除 `HUSKY_DEV_ADMIN_ENABLED` 與 `HUSKY_DEV_ADMIN_TOKEN` 的開發設定。 |
| `HUSKY_PUBLIC_BASE_URL` | 瀏覽器使用的 HTTPS 入口，例如 `https://deploy.example/husky/`。用於 Cookie `Path`、HSTS 與 `Origin` 驗證。 |
| `HUSKY_LDAP_URL` | 企業目錄位址，例如 `ldaps://ldap.corp.example:636`（使用 `ldap://` 時須設 `HUSKY_LDAP_STARTTLS=true`）。 |
| `HUSKY_LDAP_CA_FILE` | 選填。將企業 CA PEM 憑證加入 API 的系統信任根，強制 TLS 1.2+。 |
| `HUSKY_LDAP_BIND_DN` / `HUSKY_LDAP_BIND_PASSWORD_FILE` | 查詢用服務帳號 DN 與密碼檔路徑（權限 `0400` 或 `0600`）。 |
| `HUSKY_LDAP_BASE_DN` | 使用者搜尋基底 DN（例如 `DC=corp,DC=example,DC=com`）。 |
| `HUSKY_LDAP_USER_FILTER` / `HUSKY_LDAP_USER_ID_ATTR` | 依目錄調整：OpenLDAP 預設 `(&(objectClass=person)(uid=%s))` 與 `entryUUID`；Active Directory 設 `(&(objectClass=user)(!(objectClass=computer))(sAMAccountName=%s))` 與 `objectGUID`。 |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` | 准入群組 DN（可逗號分隔多個）。與 `HUSKY_LDAP_ALLOW_ANY_USER=true` 皆未設定時 API 啟動失敗（fail-closed）。 |
| `HUSKY_SESSION_TTL` | 選填。絕對工作階段效期，預設與上限為 `1h`，可依停權時限設為 `30m` 等較短的值。 |

部署前可執行 `husky-config check` 檢查 LDAP 設定、密碼檔權限與目錄 TLS／Bind 連線（絕不輸出密碼）。在 `web/` 執行 `npm run build -- --base=/husky/`，反向代理將 `/husky/auth/`、`/husky/api/v1/` 與 `/husky/healthz` 轉給 API 並移除 `/husky` 前綴。

API 回應與內建網頁（`HUSKY_BUNDLED_WEB_DIR`）帶 CSP（含 `frame-ancestors 'none'`）、`X-Content-Type-Options: nosniff` 與 `Referrer-Policy`，具名模式另帶 HSTS。到期或撤銷超過 7 天的工作階段由 worker 每小時分批刪除；登出固定回 `204` 並撤銷本地工作階段。停權時可透過 `husky-session disable <user-uuid>` 立即撤銷工作階段。[工作階段契約](../api/session.md)

## lab 具名登入驗收

### 維運準備

1. 記錄部署版本，備份路由、部署設定與資料庫，由維運人員安排切換與回切。使用 ID2 的 `lab/keycloak/provision.py apply` 佈建 專用 realm、`husky` client 與兩名具備 `husky.login` 角色的本機驗收帳號。回呼登記為 `https://deploy.example/husky/auth/callback`，登出返回入口 `/husky/`。[Keycloak 佈建手冊](../../lab/keycloak/README.md)
2. API 設定 `HUSKY_AUTH_MODE=oidc`、`HUSKY_PUBLIC_BASE_URL=https://deploy.example/husky/`、`HUSKY_OIDC_ISSUER=https://id.example/realms/husky`、`HUSKY_OIDC_CLIENT_ID=husky`、`HUSKY_OIDC_REQUIRED_ROLE=login` 與 `HUSKY_SESSION_TTL=15m`。以 `HUSKY_OIDC_CLIENT_SECRET_FILE` 指向私有 client secret，以 `HUSKY_OIDC_CA_FILE` 指向信任 Keycloak HTTPS 的 PEM 憑證。具名模式移除 `HUSKY_DEV_ADMIN_ENABLED` 與 `HUSKY_DEV_ADMIN_TOKEN`，在私有檔保留切換前的有效開發 Token 以驗證拒絕行為。
3. 確認 `/husky/healthz` 回 200，Keycloak issuer 和回呼經同一套 lab 路由可達。若切換失敗，保留本次資料與操作紀錄，再由維運人員回切已驗證的部署版本及設定。[切換契約](../tracking/implementation-plan.md#具名登入與全域管理)

### 執行瀏覽器驗收

在可連線至 lab 的工作站，準備現有的 edge 公開憑證 `edge.crt`，以及兩份放在工作樹外的私有檔案，權限可設為 `0600`。

- `HUSKY_ID5_ACCOUNTS_FILE` 指向 ID2 的帳號 JSON 檔。內容是兩筆物件的陣列，每筆含 `username`、`password`、`firstName`、`lastName`、`email`。使用已佈建、可直接登入且帳號與 Email 各異的測試帳號。
- `HUSKY_ID5_OLD_TOKEN_FILE` 指向存放切換前有效開發管理員 Token 的純文字檔。

將三個檔案變數設為工作站上的絕對路徑，再從整合版的專案根目錄執行。範例使用已安裝的 Chrome。若使用 `npm --prefix web exec -- playwright install chromium` 安裝的 Playwright Chromium，請省略 `PLAYWRIGHT_CHROMIUM_CHANNEL=chrome`。

```sh
npm --prefix web ci
PLAYWRIGHT_CHROMIUM_CHANNEL=chrome npm --prefix web run test:lab:login -- \
  --base-url https://deploy.example/husky/ \
  --issuer https://id.example/realms/husky \
  --edge-cert "$HUSKY_ID5_EDGE_CERT" \
  --accounts-file "$HUSKY_ID5_ACCOUNTS_FILE" \
  --old-token-file "$HUSKY_ID5_OLD_TOKEN_FILE"
```

`HUSKY_ID5_EDGE_CERT` 指向 lab edge 目前對外使用的憑證。腳本計算其 SHA-256 SPKI，僅在該次 Playwright Chromium 程序套用對應的憑證例外。[Chromium SPKI 憑證例外](https://chromium.googlesource.com/chromium/src/+/refs/heads/main/services/network/ignore_errors_cert_verifier.cc)

每次驗收建立兩個 `id5-qa-` 開頭的新工作區及其樣板，保留當次資料供核對。所有工作區資料寫入限於這兩個工作區和樣板。

| 驗收 | 瀏覽器操作與預期 |
| --- | --- |
| AUTH-01、AUTH-02 | A 從入口登入，B 從 A 的部署樣板深連結登入。B 回到原路徑、查詢參數和片段。重新整理維持 B 的顯示名稱與 Husky 使用者 ID。 |
| AUTH-03、AUTH-04 | 兩人各建立工作區與樣板，互相從畫面儲存對方樣板的新版本。版本歷史保留兩個不同的操作者 ID。跨區錯配與過期版本分別回 404、409。 |
| AUTH-02、AUTH-05 | 具名工作階段的寫入若缺少 CSRF Token，回 403。匿名、登出後及重送登出前的 Cookie 存取 session 與管理 API 均回 401。切換前的開發 Token 呼叫管理 API 回 401。 |

全部通過時，入口以狀態碼 `0` 結束，終端會顯示驗收批次、工作區識別碼及各步結果。維運交接可保存這些結果與部署提交。repo、卡片、部署及發版操作由 ID4 的隔離整合測試驗證。停權與工作階段最長失效時間、Webhook 和 Runner 驗證由維運人員在切換驗收時另行核對。[驗收規格](../requirements/spec.md#7-驗收情境)

## 管理工作區部署樣板

1. 從「功能選單」開啟「部署樣板」，選擇「新增樣板」。填寫樣板名稱、基底分支、工單分支比對規則，並設定部署線、階段與實體目標。目標可各自指定成功部署分支，例如 `deploy/staging`。
2. 第一份樣板會成為接入預設。可設定另一份樣板或清除預設。接入 GitLab 服務時會複製所選工作區樣板的最新版，也可改選「自訂接入設定」。
3. 用「編輯最新版」儲存新版本，再從「版本歷史」檢視舊版。既有服務由管理者選擇版本和看板，點選「檢視並套用」並確認。若看板修訂已變更，先檢查目前部署線再重新套用。若活動指派或批次仍使用待移除的階段，先處理該階段再套用。
4. 套用後可在該服務的「發佈線設定」及「接入設定」個別調整。工作區樣板頁會顯示所選看板最近一次套用的樣板版本。 [部署樣板 API](../api/deployment-templates.md)

### 設定成功部署分支

從服務或工作區導覽進入「發佈線設定」，選擇要調整的部署線。選取流程節點可調整用途、部署目標、組版來源及排序，節點會立即顯示草稿名稱與綁定。刪除空階段後儲存，仍可從「實體目標」查看原目標及其環境部署。活動指派、發版批次或最後一個階段會停用刪除，原因顯示於階段設定。

從看板欄位的「欄位設定」或目標部署紀錄的「環境設定」，開啟同一個設定對話框。於「成功部署分支」填入 Git 短分支名，例如 `deploy/staging`。儲存後，新建立的組版或多目標派送會在部署成功時，把同一個 SHA 寫到該分支。既有執行紀錄沿用建立時固定的分支。清空欄位會恢復預設，例如 UAT 批次 `20261205` 使用 `husky/release/20261205`。

使用獨立於基底、工單及其他部署目標的分支名稱，也要避開 `preview`、`husky` 和 `refs` 命名空間。正式發版目標沿用核准與基底快轉流程。

兩個目標的成功部署分支不可同名，也不能有一個是另一個的上層路徑，例如 `deploy/staging` 與 `deploy/staging/qa`。儲存部署線或樣板時，衝突提示會列出兩個目標與分支，並保留草稿。改用不同路徑的分支名稱後即可再儲存。若套用時與進行中的部署分支衝突，可調整樣板的分支，儲存新版後再套用。

### 設定實體目標的 CI/CD

1. 從服務看板的「欄位設定」，或進入「環境部署」選取目標再點「環境設定」。兩個入口使用同一個實體目標。LOCAL 入口顯示分支追蹤。
2. 填寫顯示名稱、完整 GitLab 環境及成功部署分支。一般目標可選「組版成功後自動派送」或「手動派送已驗證候選」。正式目標使用「發版核准」，由發版工作快轉基底分支。
3. 在「部署 Job」填寫 GitLab 完整 Job 名稱。每行填一個 repo 相對檔案路徑，例如 `dist/release-manifest.json`。留空 Job 與路徑可使用原有環境部署核對。按「儲存環境設定」。若其他操作已更新設定，先載入最新值再送出。
4. 手動目標保留看板上的規劃位置。從已驗證的「組版紀錄」開啟 run，選取目的環境並「派送候選產物」。可以從派送結果開啟新 run，查看原始候選、SHA、產物、目標快照和部署嘗試。
5. 「環境部署」顯示各目標的現行版本、最近執行和排隊作業。點「查看此目標的組版紀錄」可查該目標的分頁歷史。展開已綁定的正式目標可進入對應發版批次，或從已確認的正式版本開啟封存快照。快轉前若收到「需重新驗證」，核對環境及 CI 設定，再以批次的新候選完成驗收與核准。

GitLab 的部署 Job 可使用 `HUSKY_DEPLOYMENT_JOB` 選擇執行，並從 `HUSKY_TARGET_CONFIG` 讀取當次設定。部署證據仍由 Job 的 `husky-deployment.json` 核對。 [CI 設定快照](../api/deployment-line-runtime.md#ci-設定快照)

## 撤銷具名工作階段與停用帳號

在維運終端載入目標部署的 `HUSKY_DATABASE_URL`。資料庫須已套用 migration 0017，連線帳號須能讀寫使用者與工作階段。從 `GET /api/v1/session` 的 `user.id` 或既有操作紀錄取得目標使用者 UUID。下例請替換成實際 UUID。

在專案根目錄執行 `revoke` 可撤銷該使用者的所有工作階段。使用者可以重新登入。

```sh
husky_user_id='201c15a4-e7b8-4040-8e83-de1c31e7ad08'
go run ./cmd/husky-session revoke "$husky_user_id"
```

需要停用該使用者時，執行 `disable`。它會撤銷所有工作階段，並拒絕該身分再次登入。

```sh
go run ./cmd/husky-session disable "$husky_user_id"
```

維運主機若已安裝 `husky-session`，可直接執行同樣的子命令與參數。成功時會輸出操作、使用者 UUID 與 `ok`，失敗時會輸出錯誤並以非零狀態結束。被撤銷的工作階段下一次呼叫受保護的 API 時會收到 HTTP 401。

## 常見狀態與處理

| 畫面狀態 | 建議操作 |
|---|---|
| 工單合併衝突 | 開啟組版找到第一個衝突步驟，核對前序卡片與基底。修正工單分支後 push，查看新組版。後序卡片會等到衝突排除才處理。 |
| 上游衝突或等待 SIT | 開啟上游部署／組版紀錄，先修正上游衝突或失敗。上游成功後再看下游是否納入新 SHA。 |
| CI 或部署失敗 | 點開該次 pipeline，依失敗 job 修正程式或部署設定。查「最近成功」與實際環境結果，確認哪個版本仍可測試。 |
| UAT 狀態待確認 | 從「接入設定」送出環境核對，並核對 GitLab 的 pipeline、部署紀錄與實際產物。worker 以原操作識別碼續查，確認後才繼續佇列與 UAT。 |
| 已部署，分支待同步 | 查看組版明細記錄的成功部署分支及目前指向的 SHA，確認服務憑證具寫入權限後再重試。worker 以該次執行固定的分支補寫已部署的 SHA。 |
| 巡檢標記分支已刪除 | 如仍要納入此工單，確認並恢復正確分支；若本次部署應排除此工單，將卡片移回 local 再查看重建結果。 |
| 分支同步異常 | 在看板上方查看分支巡檢或 GitLab 事件處理的失敗原因，以及最後成功巡檢時間。核對 GitLab 連線、服務憑證及專案讀取權限。訊息指出參照或主機未列入白名單時，請維運人員依[白名單](#伺服器參照與-gitlab-主機白名單)處理。事件處理失敗時，也可查 webhook 送達紀錄。worker 會自動重試，恢復的項目會從警示消失。巡檢失敗時保留原有卡片。 |
| 尚無成功巡檢紀錄 | 等首次成功巡檢。若同時有分支同步異常，依畫面顯示的失敗原因處理。 |
| 暫時無法確認分支同步狀態 | 點看板的「重新整理」或等看板自動重讀。若持續出現，請管理員檢查 Husky API 連線與看板讀取權限。 |

產品行為與例外條件以規格為準，開發階段與驗證安排見實作計畫。[產品規格](../requirements/spec.md) · [實作計畫](../tracking/implementation-plan.md)
