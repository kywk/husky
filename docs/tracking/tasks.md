# Husky 分工計畫

## 工單增強、介面精進與企業 LDAP 分工

狀態建立於 2026-12-12：已完成需求對齊、規格與契約定稿，待認領開工。依[實作計畫](implementation-plan.md#工單增強介面精進與企業-ldap-實作計畫)的批次與合併順序認領，驗收依[產品規格](../requirements/spec.md#工單增強介面精進與企業-ldap-規格) `TW-AC01`～`TW-AC14`。完成時在 `handoff/` 留下 `TWxx.md` 記錄改動、執行命令、結果與未驗項目。

### 第 1 批：企業 LDAP 取代 OIDC

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| TW01 企業 LDAP 認證核心與移除 OIDC | Go；無相依；待認領 | 移除 `oidc_client.go`、`oidc_config.go`、`login_attempt.go`、`/auth/callback` 及 `go-oidc`/`oauth2` 依賴；新增 `go-ldap/ldap/v3` 雙階段 Bind 驗證器（強制 LDAPS/StartTLS、支援 AD `objectGUID` 與 OpenLDAP `entryUUID`、fail-closed 群組准入）；實作 `POST /auth/login`、`POST /auth/logout`（固定 204）、Origin 檢查、空密碼與注入防護、IP＋帳號限流；`OIDCIdentity` 更名 `ExternalIdentity`；更新 `deploy/husky.env.example`。 | TW-AC09、10、11、12 |
| TW02 LDAP 設定檢查與部署範本 | Go／平台；依 TW01；待認領 | 擴充 `cmd/husky-config check` 檢查 LDAP 必填項、TLS/StartTLS 規則、准入規則、Bind 密碼檔權限與目錄連線測試（不輸出機密）；更新 `deploy/README.md` 與本機測試用 OpenLDAP Compose 範本。 | TW-AC09 |
| TW03 前端企業 LDAP 登入畫面與 E2E | React；依 TW01 契約；待認領 | 更新 `Session.tsx`、`LoginPage.tsx`、`api.ts`、`vite.config.ts`（補 `/auth` proxy）：改為帳密表單提交 `POST /auth/login`、處理 `auth_not_enabled` / `invalid_credentials` / `forbidden` / `rate_limited`、保留深層連結；改寫 `web/tests/session.spec.ts` Playwright 測試。 | TW-AC10、11、12 |

### 第 2 批：工單功能後端增強

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| TW04 工作區主單中繼資料與外部連結 | Go／PostgreSQL；無相依；待認領 | migration `0034_workspace_tickets.sql`；實作 `GET/PUT /api/v1/workspaces/{workspace}/settings`（外部連結範本與協定驗證）與 `GET/PUT .../tickets/{key}/metadata`；於總覽、跨服務進度、看板、卡片詳情與發版相關服務提示統一投影 `title`、`notes`、`externalUrl`；寫入 `workspace.settings_updated` 稽核。 | TW-AC01 |
| TW05 孤兒卡封存、單號重算與留言編輯刪除 | Go／PostgreSQL；無相依；待認領 | migrations `0035_card_orphan_archive.sql`、`0036_card_comment_edits.sql`；實作 `POST /api/v1/boards/{board}/cards/{card}/archive`（限 `branch_present=false`、檢查修訂版與稽核）、`POST .../reextract-ticket-keys`（支援 `dryRun`、僅重算活動卡、寫稽核）、`PATCH/DELETE .../comments/{comment}`（限作者本人）；補齊 PostgreSQL 整合測試。 | TW-AC02、03、04 |

### 第 3 批：UI/UX 設計對齊與操作升級

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| TW06 主題統一、部署目標三分頁對話框與死碼清理 | React；無相依；待認領 | 收斂 A 方案深藍變數至 `styles.css` `:root`，清除 5 份 CSS 重複宣告與舊墨綠殘留；將 `TargetSettingsDialog`、`TargetPanel` 與 `DeploymentLineSettings` 的目標設定整合為單一三分頁對話框（環境與 CI/CD、產物下載、外部 Webhook）；刪除未使用之 `WorkspaceHomePage.tsx` 與重複 helper；補齊 `prefers-reduced-motion` 與 `<dialog>` 點遮罩關閉。 | TW-AC05、08（遮罩部分） |
| TW07 全域搜尋、看板篩選與詳情直連操作 | React；依 TW04、TW05、TW06；待認領 | 首頁與跨服務頁新增全域工單搜尋框；看板新增單號／分支／異常狀態篩選與卡片主單標題、操作鈕語意改善；卡片詳情整合編輯主單標題／備註、外部連結、直連「移動卡片／同時發佈」、孤兒卡手動封存與本人留言編輯／刪除；統一各處卡片連結直接開啟詳情；於接入設定新增外部連結範本與單號重算操作。 | TW-AC01～04、06、07 |

### 第 4 批：事故脫困、細節打磨與整合驗收

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| TW08 未知狀態退版手動放棄（前後端） | Go／React；無相依；待認領 | migration `0037_rollback_abandon.sql`；實作 `POST /api/v1/rollbacks/{rollback}/abandon`（僅 `unknown` 允許、須填原因、解除看板退版鎖定、寫入 `rollback.abandoned` 稽核）；前端 `RollbackPage.tsx` 補齊放棄操作與狀態呈現；整合測試含 worker 重啟與放棄後重新發版。 | TW-AC13 |
| TW09 前端互動細節打磨 | React；依 TW06；待認領 | 首頁重載保留舊資料防閃爍（非侵入式更新指示）、凍結期時間欄標示本機時區、Webhook 路徑一鍵複製、組版紀錄／封存／操作紀錄游標分頁補「上一頁」。 | TW-AC08 |
| TW10 整合驗收、HD00 與操作指南同步 | QA／Tech Lead；依 TW01～TW09；待認領 | 執行 Go 全量測試、PostgreSQL 整合測試、契約型別檢查（HD-AC22）與 Playwright 全套測試；更新 [HD00](handoff/HD00.md) 補齊 LDAP 盤點項與[操作指南](../guides/user-guide.md)；產出 `handoff/TW-integration.md`。 | TW-AC01～TW-AC14 |

### 下一階段獨立架構簡化

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| TW11 收斂部署線單一模型（移除 `board_lists` 雙軌） | Go／PostgreSQL／React；依 TW10；排程於下階段 | 移除舊版固定列表 `board_lists` 與 `deployment_line_assignments` 的雙寫觸發器及雙軌查詢路徑（如 `queries.go`、`related.go`、`release/postgres.go`），全面以部署線為單一事實來源並通過全量回歸。 | AC、DL、CC-AC、HD-AC、TW-AC 全量回歸 |

## 上線強化與發版治理分工

狀態更新於 2026-12-08：HD01～HD19 已併入並通過本機整合驗證，實機與平台項目見[整合交接](handoff/HD-integration.md)。依[實作計畫](implementation-plan.md#上線強化與發版治理實作計畫)的批次與合併順序認領，驗收依[產品規格](../requirements/spec.md#上線強化與發版治理規格)。完成時在 `handoff/` 留 `HDxx.md`：改動、執行命令與結果、未驗項目。下方控制中心與更早期的待驗項目仍保留。

### 第 0 批

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD00 開工前確認](handoff/HD00.md) | Tech Lead、維運；無相依；僅回歸基準完成，其餘待維運 | 填完升級輸入值、平台條件、交付環境、效能基準與回歸基準。平台條件可晚於第 1 批，須早於第 5 批。 | — |

### 第 1 批：安全止血與 CI

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD01 機密與主機白名單（P0）](handoff/HD01.md) | Go；無相依；已併入，實機待驗 | 新增 `internal/secrets` 單一解析與主機檢查入口，套用寫入與使用兩端（連線、工作區設定、看板接入、webhook 驗證、Git executor、專案目錄）。`cmd/husky-config check`。更新 lab、`scripts/qa`、README 本機開發。負向測試斷言零外部請求。單獨出版。 | HD-AC01、02 |
| [HD02 登入與瀏覽器防護](handoff/HD02.md) | Go；無相依；已併入，實機待驗 | 無狀態登入嘗試、准入角色檢查、安全標頭 middleware、工作階段清理工作。更新 Keycloak 手冊。 | HD-AC03、04 |
| [HD03 前端韌性](handoff/HD03.md) | React；無相依；已併入，實機待驗 | 路由層 Error Boundary、chunk 載入失敗提示、總覽與跨服務頁顯示 `asOf` 與過期提示。 | HD-AC05 |
| [HD04 CI 流程](handoff/HD04.md) | 平台；HD00 交付環境；已併入，實機待驗 | `scripts/ci/` 共用腳本、`.gitlab-ci.yml`、`.github/workflows/ci.yml`。PostgreSQL 整合測試須實際執行，略過視為失敗。 | HD-AC06 |

### 第 2 批：交付與可觀測性

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD05 映像與 Compose](handoff/HD05.md) | 平台；HD04；已併入，實機待驗 | 非 root 多階段映像（含 git）、`deploy/compose.yaml`、環境範本、備份／升級／回切文件、CI 發布步驟。更新目錄結構規範。 | HD-AC07 |
| [HD06 指標、健康檢查與 worker 開關](handoff/HD06.md) | Go、平台；HD02；已併入，實機待驗 | `HUSKY_METRICS_ADDR`、背景迴圈心跳、佇列與發版指標、`HUSKY_EMBEDDED_WORKER`。 | HD-AC08、09 |

### 第 3 批：效能

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD07 Git 物件快取](handoff/HD07.md) | Go；HD01；已併入，實機待驗 | 快取、檔案鎖、alternates、重建與整理。以本機 repo 比對啟用前後 SHA 與傳輸量。 | HD-AC10 |
| [HD08 發版併發](handoff/HD08.md) | Go；無相依；已併入，實機待驗 | 多迴圈、可設定逾時與租約；併發與重啟測試。 | HD-AC11 |
| [HD09 查詢與傳輸](handoff/HD09.md) | Go、React、平台；HD00 基準、HD06；已併入，實機待驗 | 固定資料產生器與量測、壓縮、靜態快取、看板 ETag 與前端 304 處理。超標才改查詢或加投影。 | HD-AC12 |

### 第 4 批：發版治理

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD10 稽核事件](handoff/HD10.md) | Go、React；第 1 批；已併入，實機待驗 | migration 0027 的事件表、寫入點、查詢 API、看板操作紀錄畫面。 | HD-AC13 |
| [HD11 雙人規則](handoff/HD11.md) | Go、React；HD10；已併入，實機待驗 | migration 0028、看板政策 API、部署層強制、發版與續作檢查、政策快照、畫面原因提示。 | HD-AC14 |
| [HD12 凍結期](handoff/HD12.md) | Go、React；HD11；已併入，實機待驗 | migration 0029、凍結期 API 與設定畫面、發版檢查、續作放行。hotfix 覆寫隨 HD16 交付。 | HD-AC15（覆寫除外） |

### 第 5 批：事故處理

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD13 放棄正式部署](handoff/HD13.md) | Go、React；HD10；已併入，實機待驗 | migration 0030；檢查 `release/`、`board/mutations.go`、`lines/assignments.go`、`store/settings.go` 的所有 phase 判斷；放棄後再發版的整合測試。 | HD-AC16 |
| [HD14 退版後端](handoff/HD14.md) | Go、平台；HD13；啟用前須完成 HD00 平台條件；已併入，實機待驗 | migration 0031、`HUSKY_ROLLBACK_ENABLED`（預設關閉）、狀態機與 worker、派送與證據接點、退版保留、通知。更新 lab CI 支援 `HUSKY_DEPLOY_INTENT`。 | HD-AC17、18 |
| [HD15 退版畫面](handoff/HD15.md) | React；HD14 契約；已併入，實機待驗 | 版本清單、確認與資料相容性勾選、進度與重試、保留狀態提示、發版時的處理說明。 | HD-AC17、18 |
| [HD16 Hotfix 插隊](handoff/HD16.md) | Go、React；HD12；已併入，實機待驗 | migration 0032、佇列 view 與認領查詢、批次優先權 API 與標示、凍結期的 hotfix 覆寫。回歸 AC-04、07、08、DL-04。 | HD-AC19、HD-AC15 覆寫部分 |

### 第 6 批：協作補強

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [HD17 相依服務提示](handoff/HD17.md) | Go、React；第 4 批；已併入，實機待驗 | 查詢 API 與發版頁提示，沿用工作區可見性。 | HD-AC20 |
| [HD18 聊天通知](handoff/HD18.md) | Go、React；HD14 之後以涵蓋退版；已併入，實機待驗 | migration 0033、Slack／Teams payload、網址參照、設定畫面。 | HD-AC21 |
| [HD19 契約一致性](handoff/HD19.md) | Go、React、平台；HD04；可提前；已併入，實機待驗 | Go 樣本 JSON 產生與前端型別檢查，納入 CI。 | HD-AC22 |

## 本期控制中心分工

此表用於認領正式環境工作，狀態以 2026-12-03 文件交付時為準。原型提供操作與視覺依據，正式程式位於 `web/`、`internal/` 與 `cmd/`。先按[實作計畫](implementation-plan.md#本期控制中心實作計畫)固定現況與契約；業務驗收依[產品規格](../requirements/spec.md) CC-AC01～CC-AC10。先前版本的完成與待驗事項保留於下方各期紀錄。

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| CC01 契約與回歸基準 | 已完成，見[契約](handoff/CC01-contract.md)、[回歸紀錄](handoff/CC01-baseline.md)與[PostgreSQL 實測](handoff/CC01-query.md) | 依[控制中心對接規格](../api/control-center.md)對照正式路由與舊版回應，固定試件、revision、證據歸屬及分頁契約，提出 migration 與儲存交接。保存查詢基準與桌機／手機原型對照；兩邊測試可使用同組資料啟動。 | CC-AC01～CC-AC10 的契約與基準 |
| CC02 品牌登入、工作區外殼與導覽 | React、身分平台；依 CC01，已合入 develop，整合結果見 CC10（[交接](handoff/CC02.md)） | 品牌資產進正式建置，Logo 回首頁，功能選單直接列可見工作區及設定／登出，服務頁顯示看板名稱。串接現有 OIDC、session、CSRF；失效、子路徑、深連結與切換後舊資料清除通過。企業 LDAP 的可用條件沿用 ID6。 | CC-AC01、CC-AC10 |
| CC03 工作區聚合與部署證據查詢 | Go、PostgreSQL；依 CC01，已合入 develop，整合結果見 CC10（[交接](handoff/CC03.md)） | 交付首頁與跨服務矩陣批次查詢、完整清單與警示定位。含兩區隔離、同主單多分支、動態目標、未知證據、最近失敗仍保留現行版，以及大於五單時總數正確的 DB 測試；量測 SQL 與回應大小。 | CC-AC02、CC-AC03 |
| CC04 服務看板與進階設定接入 | React、部署線；依 CC01，串整體導覽依 CC02，已合入 develop，整合結果見 CC10（[交接](handoff/CC04.md)） | 將現有看板、環境部署、組版、封存、接入及設定路由接入圖示分頁和選單。保留拖卡／排序、鍵盤移卡、批次、樣板、修訂衝突與服務端刪除保護。測新增階段綁 SIT、刪除並儲存後實體目標仍可用，及活動指派／批次無法刪除。 | CC-AC04、CC-AC06、CC-AC10 |
| CC05 首頁與跨服務矩陣 | React；已合入 develop，整合結果見 CC10（[交接](handoff/CC05.md)） | 首頁每格最多五張及總數，從「…」進精確目標清單，點衝突可定位卡片；主單跨服務矩陣可看 CMS 已在 SIT、Staff／CRM 在 DEV，篩選進度不同。狀態與版本依證據，切換區域的舊請求不可覆蓋新結果。卡片跳轉與 CC06 合驗。 | CC-AC02、CC-AC03、CC-AC10 |
| CC06 卡片協作與平台 MR | Go、GitLab adapter、React；依 CC01，整合入口依 CC04，已合入 develop，整合結果見 CC10（[交接](handoff/CC06.md)） | 以同區可見的穩定卡片 ID 開啟明細；持久化具名留言、衝突步驟／檔案及指向該 repo 工單分支的 MR。驗證相同主單不同服務、重送留言、MR 分頁及平台錯誤；保留 GitHub adapter 擴充點。 | CC-AC05 |
| CC07 環境設定與 CI/CD 執行對接 | Go、worker、平台、React；依 CC01，整合入口依 CC04，已合入 develop，整合結果見 CC10（[交接](handoff/CC07.md)） | 統一環境設定、目標執行與部署紀錄入口。串接觸發時機、Job、設定快照與既有派送／核對；多人改設定回修訂衝突。候選／正式核准綁定、重試不產生第二次有效派送，同 repo 共用目標的互斥維持。 | CC-AC06、CC-AC07 |
| CC08 CI 產物收件與下載 | Go、儲存／Runner、React；依 CC01，環境面板合驗依 CC07，已合入 develop，整合結果見 CC10（[交接](handoff/CC08.md)） | 定稿檔案儲存介面、Runner 驗證、run／產物關聯、保留與清理規則；新增 CI 範本、授權下載與舊 run 空狀態。真實 pipeline 上傳後檔案雜湊一致，演練半途失敗、重送、大小超限及跨 repo／跨區拒絕。 | CC-AC08 |
| CC09 條件式外送 Webhook | Go、worker、React；依 CC01，環境面板合驗依 CC07，已合入 develop，整合結果見 CC10（[交接](handoff/CC09.md)） | 每個實體目標支援多端點與各自條件，串接已確認的合併失敗、部署失敗、部署成功事件。持久化投遞、簽章／憑證與出站限制、重試及結果；驗證重複回報、端點故障不妨礙其他端點或正式發版、既有入站 GitLab 路徑可用。 | CC-AC09 |
| CC10 整合發版與交接 | QA、平台、Tech Lead；CC02～CC09 已合併，整合回歸、具名登入、專用 Runner 與發版回切已通過，待核准 HTTPS 接收端驗證送達與 503 重試（[實機交接](handoff/CC10-live.md)） | 以同一提交執行 Go／PostgreSQL、React build、Playwright 與隔離 GitLab／Runner 全流程；具名登入、批次核准／發布／封存、下載／投遞與回切均留證據。同步操作指南與上線配置，分列已驗證環境、受控替身及待驗企業條件。 | CC-AC01～CC-AC10 |

CC01 完成後，CC02、CC03、CC04 的元件工作、CC06～CC09 的契約實作可平行；各列指明合驗時需要的入口。共享檔案（前端 API client、路由註冊、server 路由、migrations）由整合者協調套入。跨區資料、派送結果或核准候選不一致時應先在該功能修復並重驗，再交付受影響路徑。


## 初版與既有交付紀錄

T01 至 T11 已完成實作、整合與驗收。各任務連結指向實作交接與驗證證據，整體結果見 [分波紀錄](devlog/v1-integration.md)。表中的角色是工作責任人，可由同一人或不同 Agent 擔任。總指揮依相依欄派工，整合時用 [產品規格](../requirements/spec.md) 的 AC 編號核對行為。技術介面與資料交易詳見 [實作計畫](implementation-plan.md)。

| 任務 | 階段／主責 | 前置任務 | 交付與完成條件 | 對應驗收 |
| --- | --- | --- | --- | --- |
| [T01 定義整合契約](handoff/T01.md) | M1／Tech Lead | 無 | 定義看板修訂版、run、部署證據、授權主體及 provider 介面；提供 UAT 部署中、狀態不明及衝突卡的 API 範例給前後端共用。 | AC-01、AC-05、AC-07、AC-12 |
| [T02 建立儲存與授權基礎](handoff/T02.md) | M1／Go 與資料庫 | T01 | 建立 Go API、worker 入口與 PostgreSQL migrations；驗證一 repo 一看板、workspace 隔離與開發管理員開關。 | AC-01、AC-12 |
| [T03 整合 GitLab 事件與巡檢](handoff/T03.md) | M2／平台整合 | T02 | 驗證 webhook、正規化事件、逐頁掃描、以現行 SHA 核對。示範重送不重複建卡、已封存卡不因巡檢復活、分頁失敗不誤判刪除。 | AC-02、AC-10、AC-12 |
| [T04 看板命令與查詢](handoff/T04.md) | M2／Go 應用 | T02 | 實作列表、排序、跨欄移動及摘要查詢；異動與來源／目的重算意圖同交易寫入。以兩個客戶端驗證舊修訂版遭拒。 | AC-01、AC-03、AC-11 |
| [T05 看板與跨服務摘要畫面](handoff/T05-T09.md) | M2／React 前端 | T01；串接需 T03、T04 | 先用契約範例製作切換、拖卡、衝突重新載入及摘要；串接後從工單開啟對應服務卡片。 | AC-01、AC-02、AC-03、AC-11 |
| [T06 排程與工作復原](handoff/T06.md) | M3／Go 排程 | T03、T04 | 以可控制的時鐘驗證 10／60 秒、等待上游與每環境部署互斥；重啟後核對既有部署，保留較新請求。 | AC-04、AC-07、AC-08 |
| [T07 Git 組版執行器](handoff/T07.md) | M3／Git 整合 | T01；持久化需 T02 | 用含三卡與上游的測試 repo 依 SHA 合併，保存逐步結果；卡片或上游衝突均能停止且可定位。 | AC-05、AC-08 |
| [T08 部署與成功分支同步](handoff/T08.md) | M3／CI 整合 | T06、T07 | 在隔離 GitLab 專案部署候選產物；核對環境、產物與 SHA，區分部署失敗、結果未知及 ref 待同步；證明補寫不會再次部署。 | AC-04、AC-06、AC-07、AC-08 |
| [T09 UAT 與組版狀態畫面](handoff/T05-T09.md) | M3／React 前端 | T05；串接需 T08 | 顯示 UAT 現行／最近成功與排隊批次、版本及時間；能點開 run 看到已合入、阻塞與待處理卡。 | AC-05、AC-06、AC-07 |
| [T10 UAT、正式發版與封存](handoff/T10.md) | M4／Go 發版＋React 前端 | T08、T09 | 核准綁定候選與產物，原子更新 main；示範基底漂移要求重驗、部分成功可續作，封存可由工單摘要追溯。 | AC-09、AC-10、AC-11 |
| [T11 整合驗收與交接](handoff/T11.md) | M5／QA 主責，平台與前端協作 | T03 至 T10 | 依 12 個情境記錄結果，區分模擬與實機證據；完成操作指南走查、異常復原演練及未通過項目的交接。 | AC-01 至 AC-12 |

## 派工與整合

1. 先交付 T01。前端依範例開始 T05，Git 整合開始 T07，後端建立 T02。資料表與外部事件格式各由單一主責維護；需要改契約時先更新範例，再通知相依任務。
2. T02 完成後並行處理 T03、T04。M2 的示範資料沿用到 M3：同一工單分布在多個 repo，單一 repo 內另有兩個競逐 UAT 的 release。
3. T06 與 T07 完成後接 T08；T09 可先依契約畫面驗證，再用真實部署取代範例。T10 須以 UAT 確認過的同一個產物完成整合。
4. 每項交接留下任務 ID、已完成的驗收編號、證據位置及剩餘阻塞。T11 以隔離 repo、runner、PostgreSQL 及兩種可見範圍的身分驗收。實機條件不足的項目標「待實機驗證」，開發用管理員的結果與模擬一般成員的結果分列。

派工時可直接指定：「執行 T06；讀取本列及實作計畫的排程與復原段落，依 AC-04、AC-07、AC-08 提交實作與驗證結果。」日常紀錄放在 devlog，跨次工作接續放在 handoff。

## 可配置部署線分工

| 任務 | Wave | 主責範圍 | 相依與交接 |
| --- | --- | --- | --- |
| DL1 | 1 | PostgreSQL 遷移、既有與新看板的預設值、設定與指派交易、授權 API、push 觸發 | 交給 DL3 真實資料表、事件入口與版本語意 |
| DL2 | 1 | React 部署線頁籤、看板設定、多目標指派與觀測 | 與 DL1 共用 API 契約，交給 DL4 串接執行與摘要 |
| DL3 | 2 | 目標鎖與佇列、候選組版、CI dispatch guard、固定產物多目標部署及重試 | 依 DL1，與既有環境及 release 協調 |
| DL4 | 2 | 執行結果與工單摘要、既有發版銜接、A/B 槽之可追溯結果 | 依 DL1、DL2，與 DL3 對齊查詢 |
| DL5 | 3 | GitLab／Runner 實機與瀏覽器整合、使用指南、清理及合併 | 全部任務完成後執行 |
| DL6 | 2 | Workspace 樣板版本、建立與套用、repo 覆寫與授權、workspace 管理 UI | 使用 DL1 拓撲模型與修訂契約，DL7 提供分支欄位 |
| DL7 | 2 | repo 實體目標對應 Git 分支、驗證、執行快照與 CAS 更新，目標編輯 UI | 與 DL1、DL2、DL3、DL6 共用 target.successBranch 欄位 |

各 wave 的整合結果與跨任務驗收記錄在[部署線整合紀錄](devlog/deployment-lines.md)。DL1 的儲存契約及 DL3 的執行契約分別見[看板部署線](../api/deployment-lines.md)與[部署執行](../api/deployment-line-runtime.md)。

## 程式審查修正

| 任務 | Wave | 範圍與驗收重點 |
| --- | --- | --- |
| RV1 | 1 | 部署排程。依 AC-08、DL-04 檢查上游失敗、派送前狀態改變、空下游與正式目標席位。 |
| RV2 | 1 | GitLab 同步。依 AC-02、AC-10 檢查變更規則後的活動卡、跨看板領取工作與大型巡檢續作。 |
| RV3 | 1 | React 設定與看板。依 DL-02、DL-03 檢查目標 ID 逐字編輯、拖曳插入位置與首屏載入。 |
| RV4 | 1 | 基底分支。依 DL-09 檢查看板、樣板及 Git 執行器對保留分支名稱的判定。 |
| RV5 | 1 | 工單摘要。依 AC-10、AC-11 檢查授權範圍內的批次查詢與舊封存資料。 |
| RV6 | 2 | 組版紀錄。串接看板最新狀態與歷史分頁，檢查舊列表、明細及部署線資料。 |

兩個 wave 均已完成。提交、測量結果及實機驗收見[程式審查修正與驗收](devlog/review-remediation.md)。

## 具名登入與全域管理分工

ID1 至 ID5 已完成，實機證據見[具名登入整合紀錄](devlog/named-login.md)。ID6 已交付[驗收程序](handoff/ID6.md)，企業來源實測待取得核准的測試端點、身分與操作窗口。產品決策見[具名登入規格](../requirements/spec.md)，端點、資料與切換契約見[實作計畫](implementation-plan.md)。

| 任務 | 主責／相依 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| ID1 身分與工作階段契約 | Go／資料庫；可開始 | 定義具名 subject、身分綁定、session API 與 migration。驗證併發首次登入、改名、同信箱不同身分、過期與依使用者撤銷；既有操作者紀錄可讀。交付前後端共用的回應範例。 | AUTH-02、04、05 |
| ID2 身分來源與環境 | 平台；可開始 | 準備 Keycloak 專用 realm、OIDC client、兩位本機帳號與准入政策。交接 issuer、CA、子路徑與機密參照。分別準備 LDAP／企業 SSO 啟停、停權與來源故障案例。 | AUTH-01、05 |
| ID3 OIDC 與登入畫面 | Go／React；依 ID1，實機串接依 ID2 | 串接登入、回呼、session、登出、CSRF 與前端載入流程。驗證深層連結、重新整理、失效後返回登入，拒絕異常回呼與站外返回網址。 | AUTH-01、02、05 |
| ID4 全域管理與稽核 | Go／應用；依 ID1，可與 ID3 並行 | 集中授權政策，逐一驗證跨 workspace 管理、repo 接入、看板設定、任務卡、摘要、UAT 與發版。以兩位成員對照各自的操作紀錄；保留限制策略替身及業務條件測試。 | AUTH-03、04；AC-03、09、11、12 |
| ID5 lab 切換與交接 | 平台／QA；依 ID2 本機來源、ID3、ID4 | 在隔離資料驗證後，以本機部署腳本切換目標部署的路由與登入模式。由兩位具名成員走查後台，核對舊 Token 失效、機器入口驗證、備份與回切程序；更新操作指南並留下驗收結果。 | AUTH-01 至 AUTH-05（本機來源） |
| ID6 企業來源驗收 | 平台／QA；依 ID5 及對應 IdP 測試條件 | 逐一驗證已啟用的 LDAP／SSO 來源、未獲准帳號、停權時限與來源中斷；記錄實際設定、結果與仍待驗證的來源。 | AUTH-01、02、04、05（企業來源） |

## GitLab 專案接入

| 任務 | 前置任務 | 交付與驗收 | 對應驗收 |
| --- | --- | --- | --- |
| GL1 工作區 GitLab 連線與專案選取 | T03、DL6、ID4 | 儲存群組範圍及共用憑證，搜尋、分頁並選取專案建立看板。驗證授權、權杖輪替、跨工作區隔離及一 repo 一看板。 | AC-01、AC-12、AUTH-03 |

GL1 已完成實作。Go 全套測試使用隔離 PostgreSQL，GitLab 呼叫使用 API 替身。Playwright 共 23 項通過，包含 390 px 視窗的設定與接入流程。實機 GitLab 串接尚待部署後驗收。

| 驗收 | 操作與預期 | 實際結果 |
| --- | --- | --- |
| AC-01 | 儲存群組連線、搜尋及分頁，選取子群組專案建立看板。同一專案再接入時收到 409。 | 看板保存 GitLab 專案 ID、路徑和預設分支，重送回 409。 |
| AC-12、AUTH-03 | 以管理員輪替權杖，再用一般成員與其他工作區查詢。 | 原看板取得新權杖，一般成員回 403，其他工作區的專案清單沒有原看板連結。 |

## 部署工作台介面

UX1（依 GL1、DL6）涵蓋服務導覽、看板與部署結果、查詢及管理頁。以桌面與手機檢查工作區切換、工單排序、部署結果和設定流程。設計依據見[介面規範](../../DESIGN.md)。

UX1 已完成本機驗收。前端正式建置、26 項 Playwright 回歸與桌面／手機畫面檢查通過。390 × 844 的測試資料可在首屏看到工單，切換回桌面後會顯示全部欄位。待部署後確認 lab 實機畫面。

## 發版復原與查詢改善分工

批次 0 的[開工交接](handoff/FR0.md)已完成。FR1–FR8 的實作已合併至 `d1e2e18`，實機派送修正整合於 `ed44545`。各批交付順序見[實作計畫](implementation-plan.md#發版復原與查詢改善交付計畫)。本機驗收、量測與實機證據見 [FR9 交接](handoff/FR9.md)。

| 任務 | 批次／主責 | 前置任務與目前狀態 | 交付與驗收 |
| --- | --- | --- | --- |
| [FR1](handoff/FR1.md) | 1／GitLab、orchestration、release | 已整合，受控驗收與真實 GitLab／Runner 通過 | guard 遷移、判別明確拒絕、同批續作與下一批發版，涵蓋 RR-01、RR-02、AC-09。 |
| [FR2](devlog/fr2-board-sync.md) | 2／看板前端 | 已整合，瀏覽器、PostgreSQL 與 GitLab 巡檢恢復後移卡通過 | 顯示同步狀態與恢復，涵蓋 RR-03、AC-10。 |
| [FR3](handoff/FR3.md) | 2／board、orchestration 查詢 | 已整合，固定資料集量測與授權比對通過 | 工單摘要批次讀取及回應比對，涵蓋 RR-04、AC-11、AC-12。 |
| [FR4](devlog/FR4.md) | 2／前端路由與快取 | 已整合，瀏覽器驗收通過 | 訂閱隨路由掛載，涵蓋 RR-05、AC-03。 |
| [FR5](handoff/FR5.md) | 3／board API、PostgreSQL | 已整合，PostgreSQL 驗收通過 | 封存摘要分頁、明細與舊契約，涵蓋 RR-06、AC-10、AC-12。 |
| [FR6](devlog/FR6.md) | 3／封存前端 | 已整合，瀏覽器驗收與量測完成 | 封存分頁、按需展開與既有深連結，涵蓋 RR-05、RR-06。 |
| [FR7](handoff/FR7.md) | 4／store、管理畫面 | 已整合，瀏覽器與 PostgreSQL 驗收通過 | 結構化分支衝突與繁中提示，涵蓋 RR-07、DL-09。 |
| [FR8](handoff/FR8.md) | 4／server、GitLab adapter、cmd/api | 已整合，PostgreSQL 與真實 GitLab 19.6.2 契約通過 | 專案目錄注入、搜尋與重新查核，涵蓋 RR-08、AC-01、AC-12。 |
| [FR9](handoff/FR9.md) | 4／整合與交接 | 本機整合、真實 GitLab／Runner 與 Chrome 走查通過 | 正式建置、完整瀏覽器回歸、巡檢恢復後移卡與工單直達封存。彙整同批續作後下一批發版、各 RR 量測與操作指南。 |
