# Husky 實作計畫

## HA 實作計畫

[需求與驗收](../requirements/service-ha.md) · [架構](../architecture/service-ha.md) · [資料與協定](../api/service-ha.md) · [任務與狀態](tasks.md#ha-分工) · [開工命令](handoff/HA00.md)

以可重播的端到端案例逐批交付。批次為整合順序，認領依分工表相依。整合者統一管理 migration 編號、共用啟動設定、測試入口和分工表。先合併共用契約，再整合使用端。各項附反例，合併後重跑受影響案例。

| 批次 | 交付 | 出批條件 |
| --- | --- | --- |
| A | HA01 建立雙副本測試與故障基線，HA02 固定設定、遷移及健康檢查介面 | 從空庫與既有版本都可啟動，重現缺口並逐一指派。單機預設不變。 |
| B | HA03 收件至計畫，HA04 共享登入限制，HA05 共享產物 | A 寫入後停機，B 可查、可補查、可清理，錯誤歸屬及掛載異常有反例。 |
| C | HA06 機器服務端，HA07 Runner，HA08 外送收據與核對 | 分別切斷 claim、started、續租、投遞與完成回應。可重播操作不產生第二次效果，失去執行權立即停止新動作。 |
| D | HA09 服務撤離與維運，HA10 整合與發布演練 | 雙副本故障矩陣、單機回歸、實機證據、回退與未驗清單齊備。未驗項不得宣告通過。 |

### 上線與回退

1. 記錄版本、資料量、待辦與在途工作，備份並在隔離環境驗證還原。確認共用儲存雙向寫讀、時間同步、mTLS、代理來源、映像摘要與各池容量。逐角色測試依賴失效時退出就緒。
2. 先套相容遷移，HA 關閉升級所有服務及 Runner。凍結新領取，排空在途工作，核對既有一般產物並移至共用根目錄，逐檔比摘要。保持自動外掛原設定，先以隔離工作區驗證，避免在正式資料回放。
3. 所有副本設定一致後啟用 HA，再開放入口和領取。逐台切換，記錄接單、續租、待辦消化及查詢恢復時間。若重複執行、錯誤歸屬、舊代寫入或檔案摘要不符，立即停止受影響派送與清理。
4. 回退時先隔離新流量、停發新工作，讓現有機器通道完成續租和回報。未能排空的工作依到期規則核對。保留新資料、收據、共用儲存及新增 schema，確認相容再縮回單副本、關閉 HA，重驗查詢與去重後恢復。不得將舊快照覆寫新收件或重新排送 unknown。若舊版無法讀取新資料，維持新版單副本修復。

## RF 實作計畫

[規格](../requirements/refactoring.md) · [架構](../architecture/refactoring.md) · [任務與狀態](tasks.md#rf-分工) · [開工與命令](handoff/RF00.md)

每批產出可獨立檢閱的提交與驗收紀錄。批次為預設合併順序，實作以任務相依為準。基線失敗只阻擋受影響的工作。整合負責人依序合併，更新分工並在合併後重跑相關測試。

| 批次 | 先後與交付 | 出批條件 |
| --- | --- | --- |
| 0 基線 | RF01 確認物件與可重建來源。RF02 分離 Playwright 程序收尾問題。 | 可重現的環境清單、命令退出碼及失敗證據。瀏覽器未正常退出時保持 RF02 開放，可先處理文件或後端。 |
| 1 文件 | RF03 先核對現行 LDAP 與 PL，再由 RF04 分類歷史文件、修正引用。 | 從 README、部署手冊、操作指南及 AGENTS 入口走查，核對文件清冊與連結。 |
| 2 測試 | RF05～10 按模組補測。各自先證明測試可辨識錯誤輸出，再還原合成反例並確認全綠。 | 各項留下改前樣本與直接測試。Go、Python、前端單元各有可獨立執行入口。 |
| 3 純規則 | RF11、12 分別拆 YAML、LDAP。先 #26 抽取函式 Extract Function，再視需要 #37 拆分處理階段 Split Phase。 | 各步比對既有正反樣本、錯誤與預設值，無新增公開符號。 |
| 4 互動與執行 | RF13、14、16 各自驗證。RF15 待 RF14 整合後再碰相同外掛路徑。 | 看板瀏覽器驗收、流程快照、並發交易、Runner 生命週期分開交付。實機限制逐項保留。 |
| 5 儲存 | RF17 先依 RF07 的覆蓋率與失敗注入結果重評安全網。安全網仍 ≤2/5 時只交測試，保留拆分任務。 | 同一 PostgreSQL 資料集核對鎖、衝突與回滾，確認沒有 schema 差異。 |
| 6 整合 | RF18 以同一合併版本重跑全套，重評成熟度並核對所有 AC。 | 交付整合報告、未驗清單與回退點。未滿足的條件不得標成完成。 |

**提交與回退**。測試、工具設定、文件、重構及缺陷修正分批提交。每次只改一個行為邊界，提交前依 smart-commit 掃描。紅燈先保留失敗證據，只撤回自己本步的差異。已合併時建立反向提交，依相依反序回退，保留可通過的特徵測試。禁止重寫共用歷史。

## PL 計畫入口

[PL 工作區 CI/CD 外掛六批交付](#pl工作區-cicd-外掛實作計畫) · [工單](tasks.md#pl-分工)。

## 工單增強、介面精進與企業 LDAP 實作計畫

本期（TW 期）聚焦四項主軸：工單中繼資料與生命週期補強、前端設計落差修復與操作體驗升級、全面改接企業 LDAP／AD 取代 OIDC，以及補齊未知退版放棄脫困路徑。行為以[產品規格](../requirements/spec.md#工單增強介面精進與企業-ldap-規格) `TW-AC01`～`TW-AC14` 為準，架構與流程見[架構文件](../architecture/ticket-ux-ldap.md)，契約與 migration 佔號見[契約文件](../api/ticket-ux-ldap.md)與[工作階段契約](../api/session.md)。認領順序見[分工任務](tasks.md#工單增強介面精進與企業-ldap-分工)。

> **開發期原則**：本專案尚無正式歷史資料轉移需求，不保留 OIDC 或舊版資料相容層；新寫程式碼一律以最新需求架構為主。後端「舊版固定列表 `board_lists` vs 部署線 `deployment_line_assignments`」雙軌收斂則獨立排於下一階段（`TW11`），避免與本波功能交錯放大風險。

### 分批交付

```mermaid
flowchart LR
    B1A["第 1 批 A：企業 LDAP 後端與設定檢查 (TW01、TW02)"] --> B1B["第 1 批 B：企業 LDAP 前端登入與測試 (TW03)"]
    B2["第 2 批：工單中繼資料、孤兒卡、重算與留言 (TW04、TW05)"] --> B3B["第 3 批 B：工單搜尋、篩選與詳情直連 UI (TW07)"]
    B3A["第 3 批 A：主題統一、部署目標三分頁與死碼清理 (TW06)"] --> B3B
    B3B --> B4["第 4 批：細節打磨、退版放棄與整合驗收 (TW08、TW09、TW10)"]
    B1B --> B4
    B4 -. 下一階段獨立架構簡化 .-> TW11["TW11：收斂部署線單一模型"]
```

第 1 批 A（LDAP）、第 2 批（工單後端）、第 3 批 A（前端主題與目標對話框）彼此無資料表衝突，可**三軌平行開工**。

| 批次 | 任務 | 可獨立交付的成果 | 驗收門檻 |
| --- | --- | --- | --- |
| 1 | TW01～TW03 | 企業 LDAP 雙階段驗證、登入限流、移除 OIDC、`husky-config check` LDAP 檢查、登入表單 UI 與 E2E | TW-AC09～TW-AC12 |
| 2 | TW04～TW05 | 工作區外部連結範本、主單標題／備註與投影、孤兒卡手動封存、單號規則回溯重算、留言編輯／刪除 | TW-AC01～TW-AC04 |
| 3 | TW06～TW07 | 統一深藍主題與單一三分頁部署目標對話框、死碼清理、全域工單搜尋、看板篩選、詳情直連移卡／編輯主單 | TW-AC05～TW-AC07 |
| 4 | TW08～TW10 | 未知狀態退版手動放棄（前後端）、首頁防閃爍與表單／分頁細節打磨、HD00／操作指南更新與全量回歸 | TW-AC08、TW-AC13、TW-AC14 |
| 下階段 | TW11 | 移除 `board_lists` 舊版雙寫觸發器與雙軌查詢，全面收斂至部署線單一模型 | 既有 AC、DL、CC-AC、HD-AC、TW-AC 全量回歸 |

### 檔案責任與衝突控制

| 共用熱點 | 處理方式 |
| --- | --- |
| `internal/server/browser_auth.go`、`cmd/api/auth.go`、`go.mod` | `TW01` 專屬，移除 `go-oidc`/`oauth2` 並導入 `go-ldap/ldap/v3`。 |
| `cmd/husky-config/main.go` | `TW02` 專屬，接續 `TW01` 的 LDAP 設定結構體。 |
| `internal/store/migrations/` | 依契約嚴格佔號：`0034`（TW04）、`0035`、`0036`（TW05）、`0037`（TW08）。 |
| `internal/controlcenter/projection.go`、`internal/board/card_detail.go` | `TW04` 統一擴充主單標題與外部連結投影，避免與 `TW05` 衝突。 |
| `web/src/styles.css`、`ui.tsx`、`TargetSettingsDialog.tsx`、`TargetPanel.tsx` | `TW06` 先合併，完成主題統一與部署目標三分頁對話框後，`TW07` 與 `TW09` 再疊加頁面互動。 |
| `web/src/api.ts`、`contracts.ts` | 依批次指定整合者合併，維持 Go 契約樣本與前端型別同步（HD-AC22）。 |

### Agent 分工

| 角色 | 任務 | 完成時交付 |
| --- | --- | --- |
| Go 後端（認證／平台） | TW01、TW02 | LDAP 驗證器、限流、移除 OIDC、`husky-config check`、單元與模擬 LDAP 整合測試 |
| Go 後端（工單／治理） | TW04、TW05、TW08 | migrations `0034`～`0037`、API 與投影、稽核事件、PostgreSQL 整合測試 |
| React 前端 | TW03、TW06、TW07、TW09 | 登入表單、主題統一與目標三分頁對話框、搜尋／篩選／詳情直連、細節打磨、Playwright 測試 |
| 整合與文件驗收 | TW10 | 跨模組回歸（`go test -race`、PostgreSQL 測試、Playwright、型別契約檢查）、更新 HD00 與操作指南 |

### 驗證標準
- **後端**：`go test ./...`、`go test -race ./internal/server/... ./internal/board/... ./internal/release/...`，以及隔離 `HUSKY_TEST_DATABASE_URL` 下的完整 PostgreSQL 整合測試；LDAP 測試須涵蓋 AD `objectGUID` 與 OpenLDAP `entryUUID` 替身、空密碼、注入字元、群組拒絕與限流。
- **前端**：`npm ci`、`npm run build`、`npm test`（Playwright 涵蓋根路徑與 `/husky/` 子路徑、桌面與 390 px 窄螢幕、LDAP 表單登入、三分頁目標對話框、搜尋篩選與詳情直連移卡）。
- **契約與文件**：執行 HD19 契約一致性檢查，確認 Go 回應欄位與前端型別完全對齊；實作完成後同步更新 [HD00](handoff/HD00.md) 與[操作指南](../guides/user-guide.md)。

## 上線強化與發版治理實作計畫

本期處理上線前的安全缺口、交付維運、效能與事故處理能力。行為以[產品規格](../requirements/spec.md#上線強化與發版治理規格) HD-AC01～HD-AC22 為準，機制見[架構](../architecture/hardening-and-governance.md)，端點、設定與 migration 佔號見[治理契約](../api/governance.md)。認領順序見[分工](tasks.md#上線強化與發版治理分工)，開工前確認見 [HD00](handoff/HD00.md)。

### 分批交付

```mermaid
flowchart LR
    HD00["HD00 開工前確認"] --> B1["第 1 批 安全止血與 CI"]
    B1 --> B2["第 2 批 交付與可觀測性"]
    B1 --> B3["第 3 批 效能"]
    B1 --> B4["第 4 批 發版治理"]
    B4 --> B5["第 5 批 事故處理"]
    B4 --> B6["第 6 批 協作補強"]
```

第 2、3、4 批可平行。第 5 批依賴第 4 批的稽核與檢查點，以及 HD00 的平台條件。

| 批次 | 任務 | 可獨立上線的成果 | 上線門檻 |
| --- | --- | --- | --- |
| 1 | HD01～HD04 | 機密與主機白名單、登入防護、前端韌性、CI | HD-AC01～06。HD01 先單獨出版 |
| 2 | HD05、HD06 | 映像、Compose、指標與健康檢查 | HD-AC07～09 |
| 3 | HD07～HD09 | Git 快取、發版併發、查詢與傳輸 | HD-AC10～12，附改前改後數據 |
| 4 | HD10～HD12 | 稽核、雙人規則、凍結期 | HD-AC13～15（HD-AC15 的 hotfix 覆寫隨第 5 批） |
| 5 | HD13～HD16 | 放棄部署、退版、hotfix 插隊 | HD-AC16～19，含 lab 實機演練 |
| 6 | HD17～HD19 | 相依提示、聊天通知、契約檢查 | HD-AC20～22 |

每批上線前另跑既有回歸（AC、RR、CC-AC 受影響項目），並更新[操作指南](../guides/user-guide.md)。

### 檔案責任與衝突控制

| 共用熱點 | 處理方式 |
| --- | --- |
| `internal/release/commands.go`、`types.go`、`postgres.go` | HD10 → HD11 → HD12 → HD13 → HD14 → HD16 依序合併。HD08 只動 worker 迴圈、逾時與租約，先合併。 |
| `internal/store/connections.go`、`workspace_gitlab.go`、`internal/gitlab/http.go` | HD01 專屬。HD07 在其後修改 `internal/gitexec`。 |
| `cmd/api/main.go` | HD02（標頭）→ HD06（worker 開關、管理埠）→ HD09（壓縮、快取）。 |
| `web/src/ReleasePage.tsx`、`api.ts`、`contracts.ts` | 第 4 批起每批指定一位整合者。 |
| migration | 依治理契約佔號，不得改動已合併的檔案。 |

### Agent 分工

總指揮只做任務切分、派工、合併順序與驗收，不寫業務程式。每個任務給執行者的 context 限於：本計畫該列、對應 HD-AC、架構與契約的相關章節、列出的檔案。

| 角色 | 任務 | 完成時交付 |
| --- | --- | --- |
| Go 後端 | HD01、HD02、HD07、HD08、HD10～HD14、HD16、HD18 | 程式、PostgreSQL 整合測試、交接 |
| React | HD03、HD15、HD17 與各治理畫面 | 程式、Playwright、桌面與窄螢幕檢查 |
| 平台 | HD04～HD06、HD09 量測環境 | 腳本、CI、映像、部署文件 |
| 驗收 | 每批結束 | 依 HD-AC 逐條記錄，分列實機、替身與未驗 |

資安相關任務（HD01、HD02）與事故處理任務（HD13、HD14）合併前須由未參與實作者審查。

### 相容與回切

| 變更 | 影響 | 回切 |
| --- | --- | --- |
| 白名單預設拒絕 | 升級前未設定會中斷同步與部署。先執行 `husky-config check`，並同步更新 lab 與 `scripts/qa`。 | 回切映像。 |
| OIDC 准入角色必填 | 未設定者啟動失敗。 | 補角色或明確宣告開放。 |
| 登入嘗試改 cookie | 升級當下進行中的登入需重試。 | 回切映像。 |
| Git 快取、發版併發 | 僅效能行為。 | 移除快取目錄設定；併發設 1。 |
| 治理與退版 migration | 新增欄位與資料表，`abandoned` 為新 phase。 | 回切前確認沒有 `abandoned` 工作與未完成退版；否則舊版無法辨識。 |

### 已知風險

- 退版依賴 GitLab 設定、產物保留與服務自身 CI，任一不符即無法使用。HD00 未通過前，退版以 `HUSKY_ROLLBACK_ENABLED=false` 維持關閉。
- 佇列優先權修改資料庫 view 與兩條認領查詢，須以既有 AC-04、AC-07、AC-08、DL-04 回歸。
- 具名成員可修改看板政策。需要不可自行解除的雙人規則時，使用部署層強制設定。

## 本期控制中心實作計畫

本期將[互動原型](../../lab/ui-options/index.html)的核定流程接入正式 React、Go API、worker、PostgreSQL、GitLab 與 Runner。功能以[產品規格](../requirements/spec.md)的 CC-AC01～CC-AC10 為準，視覺依[設計規範](../../DESIGN.md)，契約差異依[控制中心對接規格](../api/control-center.md)。以下是待實作工作。舊版的 T、DL、ID、FR 驗收紀錄僅作既有能力基線。認領順序見[本期任務](tasks.md#本期控制中心分工)。

### 畫面與正式系統接點

| 操作面 | 現有正式入口與能力 | 本期實作與相容要求 |
| --- | --- | --- |
| 登入、選工作區 | `web/src/Session.tsx`、`App.tsx`、`api.ts` 與 `internal/server` 已提供 OIDC、session、CSRF、登出與工作區列表。[具名登入契約](../api/session.md) | 將品牌登入入口接到既有重導，LDAP 帳密交由身分提供者處理。左下選單攤平 API 傳回的可見工作區，帶回合法深連結；快取、最近使用的工作區及非同步回應依使用者與工作區隔離。沿用目前具名使用者全域管理政策；前端依服務端回應呈現。 |
| 首頁、跨服務開發進度 | `TicketPage.tsx` 與 `api.ticket` 支援依單號查活動及封存，`internal/board` 提供工單摘要，`internal/orchestration`、`internal/release` 保存部署與正式發版證據 | 增加工作區批次讀取與分頁。首頁依各服務／實體目標的已確認現行版本列工單，取版本快照實際納入的單號、去重總數、前五筆及續查入口；由 run 的衝突步驟連到卡片。跨服務用同一主單合併多個 repo，按部署證據放置服務。以動態部署線／目標建立欄位，保留共用目標、平行槽與無可比較順序的資訊。未知或不完整證據與確定尚未部署的 LOCAL 分開顯示。 |
| 服務看板及發版 | `BoardPage.tsx`、`BoardCardDialogs.tsx`、`lineBoard.ts`、`TargetPanel.tsx`、`RunPages.tsx`、`ReleasePage.tsx`、`ArchivePage.tsx`；可移卡、指派、建批次、重試、派送、核准、發版及封存 | 以現有看板名稱及 repo 導覽各圖示分頁。拖曳完成只送一次既有命令，沿用 revision、重算、目標互斥與失敗復原。環境部署整合 target runtime、UAT 批次及正式版本；保留多條部署線的活動指派、deep link 與按需讀取。 |
| 卡片詳情 | 現有 card ID、repo 分支、run 快照與 merge steps 可定位衝突。`internal/provider` 與 `internal/gitlab` 管理平台介面與實作 | 同一主單下每個 repo／分支可有不同卡片。以可見看板與穩定卡片 ID 查詳情，新增具名留言的持久化與分頁，以及以該分支為目標的 GitLab MR 查詢。provider 預留 GitHub 能力。MR 暫時失敗時，討論與衝突仍可讀。 |
| 工作區、接入及部署線進階設定 | `WorkspaceGitLab.tsx`、`BoardSettings.tsx`、`DeploymentLineSettings.tsx`、`DeploymentTemplatesPage.tsx`、`internal/lines` 與 `internal/templates`；含 GitLab 搜尋接入、分支規則／巡檢、對帳、跨線目標共用、樣板版本／預設／套用 | 低頻功能集中到功能選單，服務接入設定留頁籤。重用設定草稿、revision、分支前綴衝突提示與活動指派／批次／末階段刪除保護。階段節點即時顯示追蹤或所綁目標；刪除階段並儲存後仍能查目標及歷史 run。新目標欄位由同一設定來源供流程圖與環境對話框讀寫。 |
| 環境 CI/CD、檔案及通知 | `internal/orchestration` 已存 run、SHA、candidate／artifact ID、派送與核對，`internal/release` 管正式發版。既有 GitLab 入站 webhook、Runner 回報各有驗證 | 擴充目標觸發模式及 Job 等設定，於建立 run 時固定其版本；沿用候選、核准、claim、重試語意。新增 CI 對 Husky 的檔案上傳、授權下載及依條件的多端點外送，分別記錄檔案收件與通知投遞。artifact ID 仍供部署核對；檔案傳輸或通知失敗可各自重試。 |

### 開工、整合與上線順序

1. **契約與基準。** CC01 由既有路由、DTO、SQL、CI 回報和原型建立案例對照。先固定樣本再動程式，涵蓋兩個 workspace 同名 repo／同主單、同服務多分支、一單跨 CMS／Staff／CRM、DEV 超過五單、共用目標、多槽、舊 run 缺欄、資料為空與讀取失敗。用現有 FR9 基準量測查詢次數及首頁資料量。於對接規格補齊新增 DTO、錯誤、分頁、事件與識別碼的 fixture，前後端共同消費。
2. **可平行開工。** 契約固定後，分別進行工作區聚合讀取、看板與設定搬接、卡片協作、環境執行設定、CI 檔案傳輸、外送通知。React 可先用契約替身驗畫面，完工條件包含正式 API 串通。資料表及 migration 編號由整合主責統一分配；前後端各自擁有單一 DTO 映射入口，避免複製原型資料模型。
3. **資料升級與並存。** PostgreSQL 採可向後讀取的新增欄位／表與索引。舊目標沿用現行派送預設；舊 run 缺檔案時回空清單，外送端點預設空。利用現有 run／archive 快照建立可核對的讀取結果；找不到證據時保留未知狀態。回填可分批續跑且重跑結果一致；API／worker 先部署，驗證新舊路由與舊資料後切換前端。下載存放位置、容量／保留策略與出站目的地政策在對應功能啟用前由平台交接。
4. **整合與回切。** 使用同一版 API、worker、前端與 lab CI 範本走通 CC10。發布時先啟用工作區與讀取頁，再接入具名寫入、CI 上傳及投遞。發生回歸可先回切前端，暫停新外送或收件入口，保留資料、既有工作與 pending 投遞；核對恢復進度後按唯一識別重啟。正式發版與重試仍依[復原契約](../api/recovery-and-reads.md)處理。

### 驗證與交付

- **後端與資料庫。** 執行 `go test ./...`，設置隔離的 `HUSKY_TEST_DATABASE_URL` 後確認 PostgreSQL 測試確實執行。測試既有資料升級、同主單多卡去重、舊修訂遭拒、跨區 ID 查詢與變更、併發留言／CI 重送／worker 重啟。每次執行記錄略過的外部條件。
- **正式前端。** 在 `web/` 執行 `npm ci`、`npm run build`、`npm test`。擴充既有 shell、session、board、deployment-evidence、deployment-lines、deployment-templates、run、archive 與 workspace-gitlab 測試，涵蓋鍵盤與觸控、雙擊與拖曳的區別、40 px 表單控制項、390 px 手機及桌面、帳號與工作區切換後的延遲回應。保留舊網址、具名登入子路徑及封存深連結。
- **服務整合。** 以[隔離 lab](../../lab/README.md)、[QA 工具](../../scripts/qa/README.md)及[企業來源交接](handoff/ID6.md)走完 push → 移卡 → 組版衝突 → 解決後 CI → 已確認部署 → UAT 核准 → 正式發版 → 封存。核對同一 workspace、repo、run、SHA、版本、產物及主單，實際上傳／下載並比對雜湊，讓測試接收器驗證三種事件的條件分流與重送。Keycloak 本機帳號、企業目錄、GitLab／Runner 與通知接收器的證據分開記錄。
- **完成定義。** 每個任務在 handoff 或 devlog 留下編號、對應 CC-AC、提交版本、測試資料、操作、預期、實際與未驗證項；正式行為交付時同步修訂[操作指南](../guides/user-guide.md)。瀏覽器 fixture 的結果與 lab 端到端結果各自列明；企業環境不可用時記錄具體依賴與接手人。


## 初版與既有交付紀錄

產品行為與驗收情境見 [產品規格](../requirements/spec.md)，可分派工作見 [分工任務](tasks.md)。

## 系統組成

採 Go 模組化單體，共用領域邏輯，提供 API 與 worker 兩個啟動入口。前端採 React 與 TypeScript；背景工作的持久化、租約與排程直接使用 PostgreSQL。

| 邊界 | 輸入、輸出與責任 |
| --- | --- |
| Web | 切換工作區與看板、拖放與排序、查詢跨服務工單。先以輪詢取得活動部署、每卡合併進度與佇列，頁面離開即停止輪詢。 |
| Go API | 驗證身分與 repo 可見性、執行看板命令、接收 GitLab 事件。以同一筆交易寫入看板異動及待辦工作。 |
| Worker | 巡檢、合併事件、執行 Git 組版、啟動與核對 pipeline、更新成功指標及封存。每次外部呼叫前保存操作識別碼。 |
| Git 執行器 | 在隔離的暫存 checkout，以固定 SHA 依序合併。只在指定 repo 與受控 ref 上寫入，執行完成後清理工作目錄。 |
| Provider 介面 | Repository 介面負責 repo 身分、分支清單與 ref 查詢；CI 介面負責觸發、查詢、部署結果與產物證據。簽章／token 與 webhook payload 的正規化由 GitLab adapter 處理。 |
| 身分與授權 | 身分介面回傳使用者主體，既有開發模式使用開發管理員。具名登入版本以 OIDC 建立個人主體，共用全域管理政策；限制型策略保留為可替換的授權契約。 |

## 資料與交易邊界

| PostgreSQL 資料組 | 重要欄位、約束與用途 |
| --- | --- |
| 工作區、連線、repo、看板 | workspace ID、provider 端點與不可變 project ID、主要分支、工單分支比對規則、工單編號擷取規則。每個 repo 只接受一個活動看板控制部署，工作區查詢帶入授權範圍。手動接入使用機密參照，工作區 GitLab 連線也支援加密儲存 Access Token。 |
| 列表、卡片 | 列表保存看板、種類、位置、release key；卡片保存完整 branch ref、工單編號、分支最新 SHA、存在狀態、列表與順序。每個看板的活動分支卡唯一。看板修訂版用於移卡與排序的樂觀鎖。 |
| 事件與工作佇列 | 來源、project ID、外部事件識別碼組成去重鍵。工作保存目標修訂版、首次與最後異動時間、到期時間、租約、嘗試次數及上次錯誤。依目標合併尚未開始的異動。 |
| 組版與合併步驟 | 每個 run 保存來源列表、目標環境、基底與繼承 SHA，以及依序排列的卡片 ID、分支、固定 SHA。逐步紀錄結果、衝突檔案及候選 SHA；輸入清單自建立起固定。 |
| 部署、環境指標 | 每次嘗試保存 run、外部 pipeline/deployment ID、產物 digest 或不可變 ID、環境、時間與結果。每個 repo 的各環境保存最近成功部署、目前觀察狀態與進行中嘗試。 |
| UAT 與封存 | UAT 保存決議、操作者、時間、候選 SHA 與產物。封存保留當次卡片順序、來源 SHA、產物、UAT、main 結果 SHA 與 pipeline 連結；記錄來源採該次組版快照。 |

Git 與 CI 的網路呼叫在資料庫交易外執行。worker 短交易領取到期工作（row lock 與 SKIP LOCKED），以租約及遞增執行代數避免過期 worker 寫回；另以每個 repo、環境唯一的進行中部署紀錄防止併發。重啟先續查外部工作，再決定是否有可安全重試的步驟。

## 前後端與 CI 合約

所有 API 路徑置於版本化前綴。下表以路徑尾段列出初版契約，board、run 與 release 查詢皆從路徑識別碼回查 workspace 並套用授權。

| 方法與資源 | 請求與主要回應 |
| --- | --- |
| GET /workspaces、GET /workspaces/{id}/boards | 只列出可見範圍。 |
| GET／PUT /workspaces/{id}/gitlab、GET /workspaces/{id}/gitlab/projects | 全域管理員維護工作區 GitLab 設定及查詢該範圍的可見專案。透過既有看板建立端點送出選定的專案 ID 及工作區連線修訂版。 |
| POST /workspaces、POST /workspaces/{id}/boards、PATCH /boards/{id}/settings | 具管理權的使用者建立工作區、綁定 GitLab project 與憑證參照、設定分支規則及環境映射。拒絕同 repo 重複接管。 |
| POST /boards/{id}/environments/{env}/reconcile | 管理員要求重新核對目標，依 GitLab deployment 與實際產物證據更新環境狀態；無法證實則保持等待。 |
| GET /boards/{id} | 列表與有序卡片、修訂版、UAT 最近成功與目前實況、各環境等待原因。 |
| POST /boards/{id}/releases、PATCH /boards/{id}/cards/{card} | 建立 release 列表；以 expectedRevision、目的列表、相鄰卡片位置執行移卡或同欄重排。過期版本回傳 409，前端重新讀取。 |
| GET /boards/{id}/runs、GET /runs/{id} | 取得活動與歷史組版、每步狀態、部署證據與可追查的 pipeline 連結。 |
| POST /runs/{id}/retry | 重新核對外部狀態後安排重試；內容已變更時建立新快照與 run。 |
| POST /releases/{id}/approvals、POST /releases/{id}/publish | 指定候選 run 與產物；回傳核准紀錄或可查詢的發版工作。 |
| GET /workspaces/{id}/tickets/{key}、GET /boards/{id}/archives | 工單摘要依可讀 repo 列出列表、組版與部署進度；封存可開啟當次快照。 |
| POST /hooks/gitlab/{connection} | 驗證 secret 與來源 project 綁定，保存事件後快速回應；重送相同事件沿用原紀錄。 |

看板、移卡與組版明細的初版欄位和回應範例由 T01 固定。[API 範例](../api/README.md)

GitLab 測試 repo 應提供可識別的部署 job 與產物 ID。Husky 將 run ID、候選 SHA、目標環境與操作識別碼傳給 CI；部署前由 runner 核對候選版本與有效部署請求，同一操作識別碼須可重查及防止重複部署。只有 CI 證實預期產物成功部署到預期環境後，才更新成功狀態。忽略 Husky 自有 ref 的 push，CI 規則明定由 Husky 啟動的部署入口，避免更新成功分支時再觸發部署。

## 從事件到可追查版本

1. **接收與巡檢**。收到符合條件的分支 push 或定期巡檢時，以 GitLab 現行 ref 校正事件的新舊順序。初見分支進 local；既有卡更新 SHA。完整且成功的分頁掃描才可確認分支消失；同步錯誤另行記錄。分支消失保留卡與歷史，含遺失分支的活動組版指出阻擋卡。
2. **合併異動**。每次拖拉先儲存，再將受影響的來源與目的列表標為待處理，local 只更新資訊。到期時間取「最後異動加 10 秒」與「首次異動加 60 秒」的較早者。上游有待辦時，下游等待上游新成果；同一次移卡用交易保存依賴。不同 release 各保留請求，同一 release 的待辦合併。
3. **建立快照**。release 從 main 開始。SIT 從 main 合入目前確認的 UAT 成功候選，再合入本欄卡片；DEV 同理繼承 SIT。首次尚無上游部署可單用 main；上游狀態未知或必要更新失敗時，保留既有下游部署並顯示等待。組版繼承的是固定 SHA，各次執行不追隨變動中的分支。
4. **依序合併**。預覽分支採 preview/release/{key}/{run-id}、preview/sit/{run-id} 或 preview/dev/{run-id}。逐卡保存結果；已包含的 SHA 視為該步已完成。繼承版本衝突標示上游步驟，工單衝突標示確切卡片；保留其餘步驟的「尚未處理」，整次停止。
5. **部署與復原**。同一 repo 的 UAT 一次只執行一個 release，SIT、DEV 也各自序列化。部署前再次比較目標修訂版與繼承版本，過期 run 記為已被取代。開始部署後等外部結果確定才釋放該環境。逾時、回呼遺失或啟動回應遺失時，以操作識別碼核對；無法確認時停在待核對，保留最近成功紀錄。可證實回滾時才恢復舊版現行標示。
6. **發布成功分支**。成功後將 husky/release/{key}、husky/sit 或 husky/dev 指到候選 SHA。更新使用預期舊值與執行序號，避免較早工作蓋過新成果。外部部署已成功而 ref 寫入失敗時，保存部署事實與待補寫狀態，復原只重試 ref 寫入。成功後按 UAT → SIT → DEV 逐層觸發；固定 ref 與紀錄核對一致再放行依賴。
7. **UAT、發版與封存**。核准當下確認 UAT 上的候選與產物，保存不可變的核准證據。發版鎖定該組候選與產物，要求 release 內容仍對應核准版本。以預期 main SHA 比對並原子更新 main（可 fast-forward 至含該基底的候選）；若 main 已前進，重新組版、部署 UAT 與核准。正式發布沿用相同產物。外部更新成功後如遇重啟，依候選與 main 歷程查證已執行步驟，封存命令重送仍只建立一份快照。main 更新後重新計算受影響的環境。

## 里程碑與交付順序

| 階段 | 實作與完成證據 |
| --- | --- |
| M1 基礎 | 建立 API、worker、React 與 PostgreSQL migration；交付 provider、身分、授權與 CI 合約。以開發管理員在兩個工作區驗證隔離，可用假 provider 模擬拒絕讀取。 |
| M2 看板事件 | 完成 webhook、巡檢、去重、看板操作與 summary；用兩個 repo 的同工單演示不同進度、重送、過期拖卡與刪除分支。 |
| M3 組版部署 | 完成去抖、依賴、合併步驟、pipeline 核對、UAT 現行與固定分支；在隔離 GitLab repo 驗證兩個 release 競逐 UAT、衝突與重啟。 |
| M4 UAT 發版 | 交付核准、main 更新與封存；證明 main 前進會要求重驗，已驗產物可由封存追溯，部分成功可續作。 |
| M5 整合驗收 | 實際走完 local → DEV → SIT → release → 封存，驗證直接 URL、摘要與歷史的可見性，以及失敗狀態與恢復。保存候選 SHA、pipeline、產物和資料庫紀錄供比對。 |

M1 先凍結 API 欄位與事件範例，讓 React、GitLab adapter 與領域模組可並行。M2 之後用同一組測試資料串起 M3、M4。接上真實部署前，先備妥隔離 GitLab 專案、runner、受控分支寫入權、可辨識的部署結果與固定產物 ID；以假 provider 通過的測試另列為模擬驗證。

## 可配置部署線

由 feature/deployment-lines 整合，每個 wave 從上一個整合點建立工作樹。既有 release 核准與歷史查詢持續可用。設計與範例見[部署線架構](../architecture/deployment-lines.md)。

| Wave | 交付 | 必要驗證 |
| --- | --- | --- |
| 1 | 部署線與指派的 PostgreSQL 模型、API；並行完成 React 看板與設定介面 | 檢查遷移、資料隔離、修訂衝突與前端建置，核對兩端欄位 |
| 2 | 目標排程、Git 組版與 CI、快照重試、共用目標仲裁、多目標產物晉級、摘要與發版銜接 | 針對共享目標、並行目標及既有發版驗證 |
| 3 | 正式與內測雙線、多部署槽、升級與操作指南 | 同一整合版本執行 PostgreSQL、瀏覽器及隔離 GitLab/Runner 驗證，合回 develop |

DL-09 與 Wave 1 平行準備樣板及分支契約。Wave 2 串入 repo 接入、設定、排程快照、固定分支更新及 React 設定頁；Wave 3 核對兩個 repo 的差異與實際 Git ref。

## 具名登入與全域管理

依[產品規格 §1.1 與 AUTH-01 至 AUTH-05](../requirements/spec.md) 交付；工作包與相依見[分工任務](tasks.md)。先用本機帳號打通完整流程，再接企業來源。

| 邊界 | 實作契約 |
| --- | --- |
| 平台與身分提供者 | 在身分提供者建立專用 realm 與 confidential client，設定允許登入的對象、精確 callback 與登出網址。部署設定含 public base URL、issuer、client ID、secret 參照及信任 CA。Keycloak 管理本機密碼、重設及 MFA；LDAP 使用唯讀 federation 並驗證 LDAPS／StartTLS 憑證；上游 OIDC／SAML 由 broker 驗證。直接 OIDC 部署沿用同一契約。 |
| Go API 與瀏覽器 | 在部署前綴提供 `GET auth/login`、`GET auth/callback`、`GET api/v1/session`、`POST auth/logout`。回呼由後端交換授權碼，使用 PKCE S256、一次性 state、nonce，驗證簽章、issuer、audience 及效期。只接受本部署內的返回路徑。React 以 session API 還原使用者，顯示姓名與登出入口。 |
| 身分與工作階段 | PostgreSQL 保存使用者、具唯一約束的（issuer, subject）綁定，以及可撤銷、有絕對到期時間的 session。首次登入或併發回呼以交易建立同一使用者。瀏覽器僅持有隨機 session ID，資料庫保存其摘要；Cookie 設 Secure、HttpOnly、SameSite=Lax 與部署路徑。寫入請求驗證 CSRF。於 lab 切換前記錄停權時限，將上游撤銷／重新驗證及本地 session 最大效期納入計算與實測。 |
| 授權與稽核 | 沿用 Identity 與 Authorization 邊界，將「已驗證的人員有全域管理權」集中為可替換政策。盤點 server、board、orchestration、release 直接判斷 DevelopmentAdmin 的分支，以及列表、摘要的 SQL 過濾與前端能力欄位。各入口依同一政策決定能否操作，操作紀錄使用本人的 subject ID。保留可注入的限制策略測試；本期不建立角色矩陣、群組同步或個人 GitLab 綁定。 |
| 機器入口 | GitLab webhook、Runner callback 與 worker 維持各自驗證／服務憑證；人員 session 僅適用人員 API。 |

**lab 切換。** 先在隔離環境驗證兩位具名帳號及資料遷移。備份現行部署與資料庫，設定 Nginx 將 `/husky/auth/` 導向 API，確認瀏覽器與 API 信任對應 TLS 憑證。以 OIDC 模式啟動並關閉開發 Token；兩位帳號從指定網址完成 AUTH 驗收後交接。設定缺失或 issuer 無法驗證時拒絕登入；切換失敗由維運人員明確回切已驗證版本，保存切換後資料與操作紀錄。

**企業來源交接。** 平台方提供測試目錄或 IdP、Husky 准入範圍、企業 CA、測試帳號與停權操作窗口。登入來源無法實測時分列模擬證據、已驗證來源與待驗項目；本機帳號驗收可先獨立完成。

本機帳號與 AUTH 驗收結果已記入[具名登入整合紀錄](devlog/named-login.md)。企業來源實測條件見[ID6 交接](handoff/ID6.md)。

## 發版復原與查詢改善交付計畫

批次 0 開工文件已交付，批次 1 至 4 的實作已整合。產品判定依[主規格](../requirements/spec.md#發版復原與查詢效能改善) RR-01 至 RR-08，持久化與讀取責任依[架構設計](../architecture/recovery-and-reads.md)，端點及相容條件依[API 契約](../api/recovery-and-reads.md)。各批驗收與實機接續見 [FR9 交接](handoff/FR9.md)。

| 批次 | 交付內容與順序 | 驗收狀態 |
| --- | --- | --- |
| 1 發版復原 | FR1 先補拒絕／遺失回應案例與 guard 相容遷移，再接正式發版 worker、畫面與操作指南。 | RR-01、RR-02 通過 PostgreSQL 與受控 GitLab HTTP 驗收，涵蓋舊 claim、重啟及重複重試。真實 GitLab／Runner 已驗證拒絕、同批續作及下一批發版。 |
| 2 看板可觀測性與查詢 | FR2 完成同步警示，FR3 批次取得工單摘要，FR4 拆開看板頁與子路由的訂閱。 | RR-03 至 RR-05 通過本機驗收，涵蓋授權、未辨識卡、恢復後移卡、冷開請求及修訂衝突。已記錄 SQL 往返與瀏覽器基準。 |
| 3 封存分頁 | FR5 先交付相容 API，再接 FR6 封存清單、展開明細與既有深連結。 | RR-06 通過舊客戶端與新介面驗收，已記錄首屏傳輸量與 DOM 節點數。 |
| 4 管理設定與整合 | FR7 完成部署線與樣板的繁中錯誤，FR8 注入 GitLab 專案目錄，FR9 執行正式建置及瀏覽器整合驗收。 | RR-07 通過瀏覽器及 PostgreSQL 驗收。RR-08 通過 HTTP fixture、替身及真實 GitLab 19.6.2 的分頁、範圍異動、版本衝突與接入驗收。 |

**效能驗收方法。** 在同一機器、相同資料與登入範圍保存基準提交及修改後提交。工單以 3 個 repo、每 repo 1 與 20 條同工單分支、每卡 2 個指派及舊封存比對 SQL 往返、回傳內容與 p95。先暖機 5 次，再各測 30 次；另保存慢查詢的 EXPLAIN (ANALYZE, BUFFERS)。瀏覽器測冷快取直達頁面、前景停留 60 秒、再切回看板，記錄請求順序與完整看板 GET 次數。封存以 100 批、每批 50 卡比較清單傳輸位元組、初次 DOM 節點數及深連結可用性。先驗固定查詢數、零背景看板抓取與每頁上限，再報實測差值。正式環境 p95 需另行觀測。

**整合與回切。** API 與資料庫擴充先上，前端再切新端點；前端可先回切至舊清單。發版 worker 回切應依架構文件保留 claim 與既有正式操作。各批在 devlog 留操作、預期、實際與證據，清楚標示替身、PostgreSQL、瀏覽器、GitLab／Runner 各自的驗證範圍。

## PL｜工作區 CI/CD 外掛實作計畫

[需求與驗收](../requirements/plugin-pipelines.md) · [架構](../architecture/plugin-pipelines.md) · [契約](../api/plugin-pipelines.md) · [分工](tasks.md#pl-分工) · [驗收及復原](handoff/PL00.md)

六批程式已整合，詳見[各批提交與未驗項目](handoff/PL-integration.md)。下列為原定交付計畫。每批在前一批已整合的版本上驗收。批內依任務表相依平行，資料庫、事件語意及共用導覽各有單一整合者。所有開關初始關閉，按工作區及看板逐級允許。

```mermaid
flowchart TD
  A["第 1 批 契約、授權與空殼"] --> B["第 2 批 可發布的元件庫"]
  B --> C["第 3 批 看板流程可儲存"]
  C --> D["第 4 批 手動唯讀執行"]
  D --> E["第 5 批 事件核對與受控外送"]
  E --> F["第 6 批 清理、灰度與交接"]
```

| 批次 | 工單與責任界線 | 可獨立驗收的結果 | 開關與退回 |
| --- | --- | --- | --- |
| 1 | PL01–03，契約、Go 身分、React 導覽 | 雙工作區登入、授權與空狀態，舊部署流程照常使用 | catalog 僅測試區，關閉隱藏入口 |
| 2 | PL04–06，映像與範本供應、憑證政策 | 上傳或匯入、驗證表單、發布兩版、查看引用，試跑入口明示尚未啟用 | catalog 開放指定管理員，可停用版本 |
| 3 | PL07–09，流程資料與看板 UI | 在 CMS 編排、儲存、重載、處理衝突，跨線與跨服務查驗。自動執行仍關閉 | design 僅啟用配置，關閉保留版本 |
| 4 | PL10–13，專用 Runner、輸入及執行證據 | 先合成測資，再指定一個已核對版本手動掃描，下載報告。實際外送仍關閉 | manual 限隔離測試池，先測租約與磁碟硬限 |
| 5 | PL14–16，事件對帳及外送 | 先影子比對，再對測試接收端自動觸發。驗證漏訊、重送及待核對。未通過清理演練不得對一般工作區開放 | observe、automatic、egress 分開控制，先關外送及自動 |
| 6 | PL17–19，保留、維運及整合驗收 | 清理預覽、鎖定競爭、容量告警、完整非干預回歸及回復。通過後單一非正式看板灰度，再逐區擴大 | housekeeping 先預覽後執行，平台停派優先於各區設定 |

### 整合邊界

- Go 延伸 server、store、lines、provider、artifacts 的既有入口，外掛設定、觸發判斷及執行狀態獨立模組。React 延伸 WorkspaceShell、ServiceNavigation 與 BoardPage，元件表單共用一份型別。原型只作畫面基準。
- PL01 統一契約樣本、migration 與路由登記。現有最後編號為 0037，暫排 0038 權限、0039 目錄、0040 流程、0041 執行與物件、0042 事件與外送、0043 清理。合併前確認實際序號，不重寫已套用 migration。
- 新增表及索引先部署，舊程式可共存。舊工作區未設定時回空清單，既有部署零補觸發。不得把外掛可用性列為原 API 或原 worker 的必要健康條件。
- 第一批鎖定測試樣本與對接。後續批次交接必須標示已用真實服務的部分、替身範圍、剩餘風險和下一批先決條件。每批檢查本批改動，最終才跑跨批全量回歸。
