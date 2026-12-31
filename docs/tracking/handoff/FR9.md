# FR9 發版復原與查詢改善整合交接

整合基準為 `d1e2e18`，包含 FR1–FR8。FR9 完成本機驗收與交接。PM 已完成 PostgreSQL 上的 Go 全量 `-race`，實機結果見本頁最後一節。[分工表](../tasks.md#發版復原與查詢改善分工) · [產品規格](../../requirements/spec.md#發版復原與查詢效能改善)

## 正式建置與整合回歸

macOS arm64，Node 22.23.3、npm 10.9.9、Playwright 1.59.1、Chrome 158.0.8127.91。確認兩個 checkout 的 `web/package-lock.json` 相同後，將主 checkout 的 `node_modules` 複製至 FR9，`npm ls --all` 通過。Playwright 使用專案的 Vite 測試伺服器、根路徑與 API fixture。

| 驗收 | 執行 | 實際結果 |
| --- | --- | --- |
| 前端正式建置 | 在 `web/` 執行 `npm run build`。 | TypeScript 與 Vite 8.4.0 正式建置通過。 |
| 完整 Playwright | Chrome 在 `127.0.0.1:43919`，3 個 workers，執行完整套件一次。 | 34 通過，1 失敗，無略過。長看板名稱案例顯示「看板無法開啟」。FR4 開始核對看板摘要的 `workspaceId`，該案例的 fixture 漏了正式 API 回傳的欄位。 |
| 定向重驗 | Chrome 在 `127.0.0.1:43921`，1 個 worker，重驗長名稱與巡檢恢復後移卡。 | 2 項通過。補齊 `workspaceId` 後，1440 px 與 390 px 都顯示截斷名稱、完整 `title` 及正確連結。巡檢恢復後，以目前修訂版提交移卡，原卡出現在指定批次。 [長名稱案例](../../../web/tests/board.spec.ts) · [同步案例](../../../web/tests/board-sync.spec.ts) |
| Go 與 PostgreSQL | PM 執行全量 `-race`。後續 FR6 合併交付前端、文件及瀏覽器走查腳本。 | 13 個有測試的套件全數通過，4 個套件無測試檔。結果沿用 PM 的 `/private/tmp/husky-fr-integrated-go.log`。 |

本機證據位於 `/private/tmp/husky-fr9-evidence.Fn6Mio/`。`build.log` 為建置輸出。`playwright-chrome.log`、`playwright-full.json` 與 `playwright-full/` 保存全量結果及失敗當下的截圖、頁面狀態與 trace。`playwright-targeted.log` 及 `playwright-targeted.json` 保存定向驗證。

## RR 驗收與量測

| 驗收 | 操作與預期 | 本機結果與證據 |
| --- | --- | --- |
| RR-01、AC-09 | main 快轉後讓 GitLab 明確拒絕建立正式 pipeline。重啟 worker 並對同一批發版重試兩次，應沿用核准、SHA 與產物。 | PostgreSQL、本機 Git、受控 GitLab HTTP 與 Chrome 通過。工作回到 `retryable` 並釋放席位。兩筆重試只新增一次派送，同批封存一次，下一批成功。 [FR1](FR1.md#本機驗證) |
| RR-02 | 模擬 GitLab 已受理但回應遺失，重啟後暫時查無 pipeline 或讀不到產物。應以同一 operation 核對。 | PostgreSQL 與受控 GitLab HTTP 通過。保留目標席位與查回的 pipeline，證據恢復後以原操作封存。遲到或重複回報沿用結果。Chrome 驗證待核對原因、pipeline 連結及進度更新。 [FR1](FR1.md#本機驗證) · [發版頁案例](../../../web/tests/operations.spec.ts) |
| RR-03、AC-10 | 巡檢第二頁失敗後恢復，另模擬事件失敗與 `/sync` 回 503。應保留原卡、顯示最後成功時間並在恢復後可移卡。 | PostgreSQL 與分支 provider 替身驗證部分巡檢保留原卡及 SHA，完整巡檢後才更新缺失與待辨識分支。Chrome 驗證各自的警示、狀態暫無法確認及恢復後提交移卡。 [FR2](../devlog/fr2-board-sync.md) · [FR9 定向案例](../../../web/tests/board-sync.spec.ts) |
| RR-04、AC-11、AC-12 | 工單橫跨 3 個 repo，涵蓋多分支、雙指派、僅封存及尚未組版，用全可見及部分可見身分比對。 | 四組摘要 JSON 與基準逐位元組相同。各 repo 活動分支從 1 增至 20，皆維持 5 筆摘要資料查詢。僅封存與未命中各 1 筆。每 repo 20 分支時，全可見 SQL 196 → 5 筆、p95 831.38 → 34.25 ms，部分可見 SQL 131 → 5 筆、p95 1,154.36 → 29.71 ms。為同機 PostgreSQL 17.11 固定資料集，暖機 5 次後各測 30 次，正式環境 p95 待觀測。 [FR3 基準與執行計畫](FR3.md#固定資料集基準) |
| RR-05、AC-03、AC-07 | 冷開組版紀錄或封存，前景停留 60 秒再切回看板。應只在切回後重新讀取完整看板。 | FR4 兩頁的完整看板 GET 在冷開均為 1 → 0，前景 60 秒均為 11 → 0。FR6 封存前景 60.028 秒仍為 0 次，摘要 GET 1 次。FR9 的測試時鐘覆蓋 60 秒後回看板、部署狀態更新，另驗拖曳及處理 409 後以最新修訂移卡。 [FR4](../devlog/FR4.md#驗收) · [FR6](../devlog/FR6.md#驗收) |
| RR-06、AC-10、AC-12 | 翻過兩頁，跨頁含同時發布的紀錄，翻頁中插入新封存。透過工單直達第三頁的舊快照，再以舊清單及受限身分比對。 | FR5 的 51 筆 PostgreSQL 資料依序回 25、25、1 筆，無重漏。FR6 的 100 筆資料以 4 頁各 25 筆取得。每批 50 張卡時，首屏封存 JSON 1,052,559 → 3,991 bytes，封存區 DOM 25,402 → 254，整頁資源傳輸 1,169,066 → 120,916 bytes。深連結只取 1 筆 10,469 bytes 的快照，保留舊順序、已刪分支及 SHA。舊清單仍可讀取，跨看板明細回 404，FR9 Chrome 通過翻頁及工單直達。 [FR5](FR5.md#驗收) · [FR6 首屏量測](../devlog/FR6.md#首屏量測) · [封存案例](../../../web/tests/archives.spec.ts) |
| RR-07、DL-09 | 分別在部署線及手機上的樣板輸入同名或路徑前綴衝突，修正後再次儲存。 | Chrome 顯示兩個目標及分支的繁中訊息，保留草稿，修正後成功。PostgreSQL 驗證建立、更新、套用樣板及部署線設定均回 400 與四個結構化欄位。無效套用回滾，原設定可讀回。 [FR7](FR7.md) |
| RR-08、AC-01、AC-12 | 對照正式 adapter 搭配 GitLab HTTP fixture 與目錄替身。搜尋兩頁並嘗試選取，另模擬專案移出群組、過期修訂及平台錯誤。 | PostgreSQL 受控契約通過。兩種實作的 HTTP 狀態、JSON、授權與分頁相符。專案移出回 400、舊修訂回 409，均未建板。Chrome 驗證儲存連線、搜尋與選取。GitLab 19.6.2 實機的兩頁查詢、移轉後拒絕接入、過期修訂、有效接入和重複接入均通過。 [契約案例](../../../internal/server/workspace_project_catalog_test.go) · [FR8](FR8.md) |

操作指南涵蓋發版續作與待核對、分支同步警示、封存分頁與工單深連結、部署分支衝突，以及工作區 GitLab 設定過期後重新選取。[操作指南](../../guides/user-guide.md)

## PM 實機驗收

使用隔離 QA 的 GitLab CE 19.6.2、專案 Runner 與 PostgreSQL 16。[QA 環境](../../../lab/README.md)

| 範圍 | 操作與證據 |
| --- | --- |
| RR-01、AC-09 真實發版 | **PASS**。`ed44545`、project 12，拒絕原因為 `workflow_filtered`。操作 `publish-3fc48567-615f-4ec3-bcaa-fe8b329cc9af-1` 在拒絕後結束；重啟 worker 並續作兩次只派送 `-2`。Runner 7、pipeline 8、deployment 8 核對核准 SHA `980cfb133766be3e937d318340240475d8458e42` 與產物 SHA-256 `f23e59d48b40eaa42d7b0b48d138f0e18f50469091877a9bb985281ad985c4a5`。同批唯一封存，下一批亦完成。 [FR1 實機步驟](FR1.md#最終整合實機) |
| RR-03、RR-06 實機走查 | **PASS**。巡檢恢復後以新修訂移卡成功。Chrome 由三服務工單摘要直達固定快照，回清單後按需展開。 [最終實機結果](T11.md#最終實機結果) [巡檢共用情境](T11.md#ac-12-共用巡檢情境) · [瀏覽器走查](../../../scripts/qa/README.zh-TW.md#情境與證據) |
| RR-08 真實 GitLab 專案目錄 | **PASS**。專案 4、5 與隔離 PostgreSQL schema 完成驗收（66.91 秒）。以 `HUSKY_TEST_GITLAB_CATALOG_QA_STATE` 指向共用 QA，執行 `go test -count=1 -v ./internal/server -run '^TestWorkspaceProjectCatalogGitLabQA$'`。兩頁結果、專案移轉、舊修訂拒絕及最終建板結果均符合預期。 [FR8 實機步驟](../devlog/workspace-project-catalog.md#在共用-qa-重跑) |

真實巡檢、分支清查與移卡（RR-03、AC-10）通過。受控無效憑證使真實 GitLab 回 401；恢復後僅標記遠端已刪分支，舊修訂回 409，新修訂成功移卡。另在 smoke project 執行實際 GitLab 與替身共用的巡檢案例，兩者均建一張 local 卡、零重算意圖。[巡檢與移卡實機證據](../devlog/fr2-board-sync.md)
