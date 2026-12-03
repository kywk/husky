# CC01 契約與回歸基準

2026-12-03（台灣時間），基準 `7be7c09ddf438172f6bdaa8f9d984de0c67a97e9`，分支 `task/cc01-baseline`。完成 CC-AC01～10 的原型對照及既有前端回歸。FR9 的 RR-05、RR-06 已取得同機比較數值。RR-04 的 PostgreSQL 量測、真實 GitLab／Runner 和企業登入待補驗。CC02～CC10 的正式功能仍依各自的驗收條件判定。

[CC01 分工](../tasks.md#本期控制中心分工) · [實作計畫](../implementation-plan.md#本期控制中心實作計畫) · [驗收原則](../../../.agent-rules/verification.md#控制中心對接) · [CC-AC01～10](../../requirements/spec.md#發佈總控制中心交付規格) · [控制中心對接契約](../../api/control-center.md)

## 執行環境與證據

- macOS 27.2.1（26B131）arm64，Go 1.27.2，Node 22.23.5，npm 10.9.9，Vite 8.4.0。正式前端測試使用 Playwright 1.59.1，原型使用 Python 3.13.15 與 Playwright 1.65.1。兩者皆用 Chromium Headless Shell 158.0.8127.18、新瀏覽器設定檔。
- 使用 `git archive` 取基準版本的 Go、前端、原型及前端所需的 `docs/api/*.json` 試件到 `/private/tmp/husky-cc01-evidence.omGmNd`（下文的 `$qa`）。測試以 `env -i` 填入必要路徑及選項，依賴來自本機快取。真實 `TOKEN`、服務機密與 lab 狀態檔讀取次數為 0。
- 本機沙箱拒絕 TCP bind、暫存目錄的 Unix socket bind 及 OrbStack Docker API 連線。標準 Chrome 啟動也遇到 Mach port 權限限制。可執行的瀏覽器替代方式是 Chromium Headless Shell，參數為 `--single-process --no-zygote --disable-gpu`。暫存目錄保留日誌、量測程式與畫面。

## 原型對照

以 `file://` 載入基準版原型。桌機為 1440 × 900，手機為 390 × 844，開啟行動版及觸控模擬，兩者的裝置像素比皆為 1。截圖檔名為 `prototype-{desktop,mobile}-{home,workspace-menu,login,warning,environment,line-settings}.png`，實際操作值見兩份 `prototype-*.jsonl`。[可操作原型](../../../lab/ui-options/index.html) · [設計規範](../../../DESIGN.md)

```sh
python3 "$qa/prototype.py" "$qa/src/lab/ui-options/index.html" "$qa" "$chromium" desktop > "$qa/prototype-desktop.jsonl"
python3 "$qa/prototype.py" "$qa/src/lab/ui-options/index.html" "$qa" "$chromium" mobile > "$qa/prototype-mobile.jsonl"
python3 "$qa/prototype-keyboard.py" "$qa/src/lab/ui-options/index.html" "$chromium" > "$qa/prototype-keyboard.log"
```

以上使用快取中的 Python Playwright，以 `PYTHONPATH` 載入，`$chromium` 為 Headless Shell 執行檔路徑。

| 驗收 | 操作與預期 | 桌機與手機實際結果 |
| --- | --- | --- |
| CC-AC01 | 從功能選單切區並重整，再走登出與品牌登入。選取工作區應一致。 | 選單列出交易平台與身分平台，目前項目有勾選。切到身分平台後，3 個 repo 路徑均改為 `identity/*`，主單從 8 張變 4 張，重整仍在身分平台。登出進入品牌頁，示範登入回到環境總覽。 |
| CC-AC02 | 核對 CMS DEV 總數、前五張、完整清單及合併警示。 | CMS DEV 總數為 7。格中依序顯示 COM-248、247、246、245、244。`...` 展開 7 張，另含 COM-243、242，對應 `v2.8.4`、Run #428、SHA `42b6ed8`。警示開啟 CMS 的 COM-246。 |
| CC-AC03 | 一張主單跨三服務，切換「只看進度不同」並下鑽。 | COM-248 占 1 列，DEV 為 Staff、CRM，SIT 為 CMS。篩選後總列數 8 → 6，點 CMS 開啟該服務的 COM-248。 |
| CC-AC04 | 核對五個分頁、指標移卡及鍵盤操作，移卡後看實際部署。 | CMS 與 `commerce/cms` 同時顯示，五個分頁均可進入。滑鼠與模擬觸控都將 COM-241 從 LOCAL 拖到 DEV，卡片仍顯示「尚未部署」，首頁 CMS LOCAL／DEV 總數仍為 1／7。桌機以 Enter 開 COM-247，原生選單輸入 `l` 再按 Enter，規劃位置成為 LOCAL，部署仍是 DEV。手機用詳情按鈕開卡成功。 |
| CC-AC05 | 從警示、雙擊、鍵盤或詳情按鈕開卡，檢查衝突、MR、留言。 | 警示卡顯示 `ticket/com-246` 與 `src/validation.ts`。組版分頁另見 Run #429。卡片列出 `!184`、`!183` 兩筆示範 MR，連結數為 0。送出後在同頁重開可讀到 1 筆新留言，整頁重整後為 0。 |
| CC-AC06 | 新增階段、改名並綁定 SIT，刪除階段後儲存，再檢查保護條件。 | 新節點即時顯示「CC01 驗證／目標 · SIT」。刪除儲存後修訂 #3 → #4，還有 5 個節點，SIT 目標仍可開啟。LOCAL 顯示僅追蹤。UAT 顯示活動工單與發版批次的停用原因。另一條線只剩一個階段時也禁止刪除。 |
| CC-AC07 | 核對看板和部署紀錄共用設定，以及 LOCAL／DEV／PROD 觸發選項。 | DEV 原值為 `dev`、`husky/dev`、`deploy-dev`、`dist/release-manifest.json`。改成 `dev-cc01` 後可從部署紀錄讀回。LOCAL 觸發控制項為 0，DEV 有組版後和手動派送兩種選項，PROD 只有發版核准。 |
| CC-AC08 | 從 CMS DEV 的版本紀錄下載示範產物並核對內容。 | 兩種尺寸均取得 254 B 的瀏覽器 Blob `release-manifest.json`，內容對應 `commerce/cms`、DEV、`v2.8.4`、Run #428、SHA `42b6ed8` 與 7 張工單。SHA-256 為 `7b10b67ad0285215094e35294788dcc46ca29894d34916ac51784e5aac6dc26c`。 |
| CC-AC09 | 增加第 2 個端點，試零條件，再修改和移除。 | 零條件顯示「請選擇至少一個通知條件。」儲存後原端點為部署失敗，新端點為合併失敗及部署成功。重開可讀回 2 筆。新端點改為只選部署成功後移除，剩 1 筆。 |
| CC-AC10 | 從品牌入口走查，核對焦點、表單、局部捲動、空資料及錯誤。 | 桌機常駐側欄，手機以頂列導覽及左下功能按鈕操作。警示和環境對話框以 Esc 關閉都回焦。桌機矩陣寬 1,159 px，手機可視寬 356 px、內容寬 760 px，實測局部捲動 160 px，整頁寬仍是 390 px。抽查的兩個同列輸入欄、部署線下拉及三個設定分頁按鈕均為 40 px。桌機兩欄下緣同為 401.84 px，手機兩欄改為同一左緣的單欄。切換減少動態偏好，兩種偏好的抽查節點均為 0 s、捲動為 `auto`。清空本機試件後顯示 0 張主單及空白文案，接入規則輸入 `[` 顯示繁中錯誤。兩種尺寸的頁面執行錯誤均為 0。 |

## 測試替身與本機回歸

### 建置及主要回歸

| 命令（測試副本） | 實際結果 |
| --- | --- |
| `npm ci --offline --no-audit --no-fund --cache "$qa/npm-cache"`、`npm run build`（`web/`） | 離線安裝 36 個套件。TypeScript 與 Vite 正式建置通過。同一份 lockfile 也建置 `ebb2318`、`ca20943` 各一次，供同機比較。 |
| `PLAYWRIGHT_CHROMIUM_CHANNEL=chrome npm test -- --workers=1` | Vite 綁定 `127.0.0.1:4179` 回 `EPERM`，0 案執行。`playwright-standard.log` |
| `npm test -- --config playwright.cc01.config.ts --workers=1 --reporter=list` | 暫存副本透過 Playwright 攔截讀取正式 `dist/` 及 API fixture。首次根路徑 34 通過、1 失敗，`/husky/` 的登入子集 2 通過、1 失敗。失敗皆在模擬 303 後的導覽落到 `chrome-error://chromewebdata/`。把暫存測試的 303 替身改成同網址的 `location.replace` 後，根路徑 **35/35**、`/husky/` 登入子集 **3/3** 通過。實際 HTTP 303 與 IdP 回呼待實機驗證。 |
| `go test -count=1 -json ./...` | 執行到 `TestGitHTTPSVerificationIsPerRepository` 與 `TestOIDCBrowserRejectsInvalidCallbacks` 時，兩個套件的 `httptest` 因 TCP bind 被拒而中止。排除這兩案後，再確認 `TestOIDCBrowserConfigurationFailsClosed` 也遇到同一限制。`go.json`、`go-recovered.json` |
| 排除三個依賴 TCP listener 的案例後重跑 `go test`（命令如下） | 13 個套件通過、4 個無測試檔。測試及子測試合計 147 通過、57 略過。略過包含 PostgreSQL、真實 GitLab 及未啟用的量測子案例。`go-offline.json` |
| `HUSKY_TICKET_BENCH_DIR="$qa/fr3-current" go test ./internal/board -run '^TestPostgresTicketSummaryBenchmark$' -v -count=1` | `/1` 與 `/20` 均因缺少隔離 PostgreSQL 的 `HUSKY_TEST_DATABASE_URL` 而略過。外層測試顯示 PASS。實際執行的 SQL 量測樣本為 0。`fr3.log` |

```sh
go test -count=1 -json \
  -skip '^(TestGitHTTPSVerificationIsPerRepository|TestOIDCBrowserRejectsInvalidCallbacks|TestOIDCBrowserConfigurationFailsClosed)$' \
  ./... > "$qa/go-offline.json"
```

瀏覽器替身透過暫存的 `playwright.cc01.config.ts` 與 `tests/cc01-browser-fixture.ts` 啟動 Chromium。`CC01_CHROMIUM_PATH` 指向同一 Headless Shell。子路徑以 `./node_modules/.bin/vite build --base=/husky/ --outDir=dist-husky` 建置，再帶 `HUSKY_PLAYWRIGHT_SUBPATH=1 CC01_DIST=dist-husky` 執行同一命令的 `session.spec.ts`。原始及重驗紀錄分別為 `playwright-fixtures*.log`、`playwright-husky*.log`。

此次通過的瀏覽器案例涵蓋工作區空集合與異區網址、401 回到登入、具名身分與 CSRF、長看板名稱的 1440／390 px 呈現、兩線指派及移卡 409 後回讀、巡檢恢復後移卡（RR-03）、組版衝突明細、A/B 槽證據、發版與待核對（RR-01、RR-02）、舊封存與工單連結（RR-06）、部署線及樣板錯誤（RR-07）、GitLab 專案搜尋接入（RR-08）。服務端的 TLS、PostgreSQL 資料隔離、派送續作及專案目錄契約仍待重跑。[正式前端案例](../../../web/tests) · [FR9](FR9.md)

### RR-04 工單摘要 SQL

本次沒有可用的隔離 PostgreSQL。以下為 FR3／FR9 的歷史數值，供下一輪比對。原量測用 PostgreSQL 17.11 與 Go 1.27.2，3 個 repo，各 1 或 20 條同主單分支、每卡 2 個指派、每 repo 1 條舊封存分支，暖機 5 次、量測 30 次。SQL 筆數為摘要資料查詢，排除授權與交易指令。重驗時依 FR3 使用相同的 `jit=off`、`join_collapse_limit=1`、`from_collapse_limit=1`、`plan_cache_mode=force_generic_plan`，保存 4 組 JSON 與 20 條分支／3 repo 的 `EXPLAIN (ANALYZE, BUFFERS)`。[FR3 原量測與命令](FR3.md#固定資料集基準)

| 分支／repo | 可見 repo | 歷史 SQL 筆數 | 歷史 p95（ms） | 歷史 JSON（B） |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 3 | 25 → 5 | 327.57 → 16.88 | 9,742 |
| 1 | 2 | 17 → 5 | 552.15 → 11.10 | 6,732 |
| 20 | 3 | 196 → 5 | 831.38 → 34.25 | 175,954 |
| 20 | 2 | 131 → 5 | 1,154.36 → 29.71 | 122,062 |

僅封存與未命中各 1 筆 SQL 也是歷史結果。待補本提交的查詢數、回應大小、p95、JSON 比對及執行計畫。正式環境 p95 另待觀測。

### RR-05 冷開、前景 60 秒及回看板

每次使用新的瀏覽器環境。畫面可見且網路閒置後開始計時，兩端的 `document.visibilityState` 均為 `visible`。計數對象為 `GET /api/v1/boards/payments`。共同冷開順序為 `/session`、兩次 `/workspaces` 與 `/workspaces/commerce/boards`。現版接著直接讀組版歷史或指定封存快照。回看板後兩版皆取得試件修訂 15 並顯示「等待核對 UAT」。現版回看板的 GET 依序為完整看板、同步、部署線、組版摘要。

| 直達位置 | `ebb2318` 冷開／前景／回看板 | `7be7c09` 冷開／前景／回看板 | 前景實測（舊／現，秒） |
| --- | ---: | ---: | ---: |
| `/runs` | 1／12／1 | 0／0／1 | 60.006／60.009 |
| `/archives?archive=archive-056` | 1／12／1 | 0／0／1 | 60.004／60.007 |

### RR-06 封存首屏與正式入口資料量

取 100 批封存、每批 50 張卡及 4 組發布時間。第 56 筆含舊格式與已刪分支 `refs/heads/ticket/FR-5607-deleted`。同一組資料供兩版讀取，表中位元組為替身回傳的原始 UTF-8 JSON。封存 DOM 計算封存區後代元素。攔截模式下的 HTTP 壓縮、標頭及資源傳輸量待真實 HTTP 重量測。

| 指標 | `ca20943` | `7be7c09` |
| --- | ---: | ---: |
| 首屏封存 JSON | 841,610 B | 2,604 B |
| 首屏封存區／整頁 DOM 元素 | 24,402／24,517 | 254／369 |
| 首屏封存批次／已掛載卡片 | 100／5,000 | 25／0 |
| 直達第 56 筆的封存請求數／JSON | 1／841,610 B | 1／8,436 B |

現版 4 頁各 25 筆，順序與完整清單一致，100 筆無重漏。第 56 筆展開取得 1 次單筆快照，掛載 50 張卡，收合後為 0。直達時保留該已刪分支。另從正式 React 的 `/` 冷開，在替身登入後導到 `/workspaces/commerce/boards/payments`，從工作階段探測到首個看板完成共 8 筆 API GET、4,023 B 原始 JSON（含探測的 404），其中完整看板為 2,266 B。工作區首頁聚合的回應大小待 CC03／CC05 接入後量測。

```sh
# 於 "$qa/src/web" 執行。$dist 為 dist 或相對應的舊版正式建置目錄。
CC01_CHROMIUM_PATH="$chromium" CC01_DIST="$dist" CC01_VIEW="$view" \
  npm test -- --config playwright.measure.config.ts --workers=1 --reporter=list -g "$scenario"
```

RR-05 以 `RR05` 篩選，`$view` 分別為 `runs`、`archives`，`$dist` 為現版 `dist` 或 `$qa/before-rr05/web/dist`。RR-06 以 `RR06` 篩選，舊版使用 `$qa/before-rr06/web/dist`。根路徑採現版 `dist` 並以 `正式入口` 篩選。輸入及攔截程式在 `measure/cc01-measure.spec.ts`，逐次請求、計時及原始大小在 `rr05-*.log`、`rr06-*.log`、`home-current.log`。

## 真實 GitLab／Runner 與待驗項

| 涉及驗收 | 可追溯的舊版證據 | 本次缺少的驗證及重驗條件 |
| --- | --- | --- |
| CC-AC01、10／AUTH-01～05 | ID2 的隔離 Keycloak 本機帳號已走過登入、停權與 TLS 信任。 | 本次 OIDC／LDAP／AD 尚未測。由身分平台依 ID6 提供隔離 IdP、測試身分、准入與信任設定，驗證部署子路徑的真實回呼、失效、重登及工作區深連結。 [ID6](ID6.md) |
| CC-AC02、03、04、06、10／RR-03～08 | FR9 的 GitLab CE 19.6.2、PostgreSQL 16 已驗證巡檢恢復後移卡及工單到封存。真實專案目錄分頁、移轉後拒絕、過期修訂及有效接入亦有紀錄。 | 本次實機呼叫 0 次。由 API／QA 在隔離 PostgreSQL 重跑 Go 與 FR3，再以同一版 API、worker、前端與 lab 核對首頁快照、跨區延遲回應、拖曳取消後的位置、兩個工作階段的 409、階段刪除保護及舊網址。 [FR9 實機](FR9.md#pm-實機驗收) |
| CC-AC05 | 既有 run 提供衝突步驟、檔案與卡片識別。 | 具名留言持久化、跨 repo 的 incoming MR 分頁、零筆與上游失敗待 CC06 實作。平台需提供隔離 GitLab repo，建立指向同一目標分支的多個來源 MR。 |
| CC-AC07、10／RR-01、RR-02 | FR9 在 `ed44545` 的 project 12、Runner 7、pipeline 8、deployment 8 核對拒絕後同批續作、唯一封存及下一批發版成功。 | 本次真實 pipeline／Runner 執行均為 0。由平台與 QA 以同一候選、SHA、核准及產物重跑自動／手動派送、重試與正式發版，記錄目標互斥、operation ID 及最終部署證據。 [FR9 實機](FR9.md#pm-實機驗收) |
| CC-AC08、09、10 | 既有 `artifactId` 可追到部署產物，既有 GitLab webhook 是入站通知。 | 真實 CI 收件、授權下載、重送／部分失敗／過期與跨 repo／跨區拒絕待驗。CC08 需要隔離儲存、Runner 收件權限與可比對 SHA-256 的檔案。CC09 需用可注入故障的接收端驗證三種事件只送符合條件的端點，並核對單一端點故障及重試期間其他端點與發版照常運作。 [對接契約](../../api/control-center.md#新增能力的前後端交接) |

## 供 CC02～CC10 共用的試件

下列為後續前後端驗收資料定義。本次已觀察的原型、FR9 替身與歷史 lab 各有自己的試件。

沿用的讀取起點為 `/api/v1/workspaces/{id}/boards`、`/api/v1/workspaces/{id}/tickets/{key}`、`/api/v1/boards/{id}/lines` 及組版與封存。工單查無或不可見都回 `200 []`。封存 `/archives/page` 預設每頁 25 筆，以發布時間降冪與 ID 升冪排序，游標綁定看板。原完整清單及單筆快照均可讀取，跨看板明細回 404。這組讀取行為保留為新聚合端點的相容性對照。[既有發版復原與查詢契約](../../api/recovery-and-reads.md)

| 範圍 | 固定輸入與應核對的結果 |
| --- | --- |
| 工作區、識別、權限（CC-AC01～05、10） | 保留 `commerce` 的 CMS、Staff、CRM、COM-248 與 CMS DEV 的七張主單。另以 `identity` 的同名 CMS 與同一主單號做隔離對照，使用不同 board、project 與 card ID。`commerce/cms` 新增 COM-248 第二條分支，維持不同 card ID。首頁對單格去重，跨服務頁同區同主單一列，摘要仍可辨識分支。先切區再讓舊請求回來，檢查標題、卡片、快取與直接網址均使用目前可見範圍。 |
| 實體目標與版本（CC-AC02～04、06、07） | CMS 確認到 SIT，Staff／CRM 確認到 DEV。CMS DEV 快照保留七張主單及前五筆，加入兩線共用的 SIT 實體目標、A/B 平行槽、缺目標資訊的舊 run，以及最近失敗但仍有現行回條的目標。每個實體目標只計一次，同格按主單去重，先固定快照再翻頁。區分無部署的 LOCAL、已配置空集合、讀取失敗及待核對。 |
| 寫入與復原（CC-AC04～07、10） | 兩個工作階段共讀同一修訂，第一個提交後，第二個以舊修訂應收到 409 並能重載。保留看板修訂與發佈線修訂各自的命令邊界。以 `boardId`、`cardId`、`branchRef` 追衝突與留言，以固定 `configRevision`、run、candidate、SHA、目標及產物關聯追部署。舊工單、組版、發版及 `?archive=` 深連結沿用既有資源範圍。 |
| 升級及儲存交接（CC-AC07～10） | 新增 schema 採可向後讀取的遷移，舊目標使用既有觸發預設，舊 run 的檔案清單為空，舊目標的外送端點為空。檔案中繼資料核對 repo、run、job、目標、長度與摘要，檔案與通知重送各用獨立識別及結果。CC08 由儲存／Runner 確認存放位置、容量與保留期，CC09 由平台確認可送目的地與接收器，整合主責統一配置 migration 編號。 |

[發佈線與指派](../../api/deployment-lines.md) · [部署執行](../../api/deployment-line-runtime.md)

## PM 補驗

在 feature/control-center 的 71d1634，以隔離 PostgreSQL 16 設定 HUSKY_TEST_DATABASE_URL，執行 `env -u GOROOT /opt/homebrew/opt/go/bin/go test -p 1 -count=1 ./...`。13 個含測試套件通過，4 個套件無測試檔，程序結束碼為 0。這次允許本機 listener 並包含資料庫套件。GitLab／Runner 專用 QA 情境仍另列實機驗收。
