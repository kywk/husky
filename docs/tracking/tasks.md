# Husky 分工計畫

## 操作體驗與效能

| 任務 | 相依 | 範圍與驗收 | 狀態 |
| --- | --- | --- | --- |
| react-demo-1229 | rail-1229、UX03、PL03 | Pages 共用 React 工作區、合成身分與資料、Pointer 雙態圖示。CC-AC01～04、PL-AC14 導覽與互動 | 本機建置及 [展示回歸](../../web/tests/pages-demo.spec.ts)、[五分頁](../../web/qa/site-tabs.mjs)通過。未驗線上部署、真實登入及外部執行。 |
| rail-1229 | UX01、PL03 | 正式工作區與 Demo 側欄，含唯讀、開發與管理入口、抽屜與嵌入預覽。CC-AC01、PL-AC14 導覽部分 | 本機建置及 [Chrome 回歸](../../web/tests/product-rail.spec.ts)通過，權限採模擬 API，未驗實機 LDAP 與部署站。 |
| UX01 | CC03～05、RF13、HD09、TW07、TW09 | 工作區導覽、總覽與跨服務矩陣、看板移卡、環境部署頁、歷史部署查詢。CC-AC01～04、10，TW-AC06、08，HD-AC12 | Codex 實作與本機驗證，[量測與未驗項目](devlog/UX01.md) |
| UX02 | UX01 | 看板移卡預覽、大型看板互動、返回速度、輪詢 ETag、關閉後重開詳情。CC-AC04、05，HD-AC12 | 已完成本機驗證並合併，[量測與未驗項目](devlog/UX02.md) |
| UX03 | UX02 | 看板選線、矩陣鍵盤跳欄、發佈線草稿與相關服務查詢。CC-AC02～04、06、10，TW-AC01、07 | [本機驗證與限制](devlog/UX03.md) |
| UX04 | UX03 | 部署歷史收合、可存取名稱與標題、測試補強與重構、重製文件。CC-AC02、03、10，HD-AC12 | 已完成本機驗證並合併，[量測與未驗項目](devlog/UX04.md) |
| UX05 | UX04 | 首頁平行讀取、外掛頁標題與多行輸入、展示操作紀錄修正、看板頁拆分、測試補強、工具鏈與套件升級。CC-AC02～04，PL-AC14 | 本機驗證完成，待審閱合併，[量測與未驗項目](devlog/UX05.md) |

## HA 分工

[開工交接](handoff/HA00.md) · [規格與 HA-AC](../requirements/service-ha.md) · [分批計畫](implementation-plan.md#ha-實作計畫) · [流程圖](../architecture/service-ha.md) · [機器契約](../api/service-ha.md)

本表是 HA 唯一進度來源。2026-12-22 建立。認領填執行者與進行中，完成附提交與驗收紀錄，受阻填原因及重驗條件。相依完成後才認領，無衝突的項目可分開交付。

| 任務 | 批／主責 | 相依 | 範圍與交付 | HA-AC | 狀態 |
| --- | --- | --- | --- | --- | --- |
| HA00 | 設計／整合 | 無 | 規格、決策、流程、契約、計畫與[交接](handoff/HA00.md) | 01～10 | 文件完成 |
| HA01 | A／測試 | HA00 | 雙 API、雙一般與外掛 Worker、雙 Runner 身分、可控 GitLab 與外送接收端。保存主線及故障基線 | 01～10 | 完成（Claude Code） 2ad41ea。[紀錄](devlog/HA01.md)，缺口指派 HA02／04／05／06／07／09 |
| HA02 | A／平台 | HA01 | 啟用設定、角色就緒、資料遷移與版本相容測試，分配後續 schema 編號 | 09、10 | 完成（Claude Code） 07000d5。[紀錄](devlog/HA02.md)，0044～0047 已分配 |
| HA03 | B／事件 | HA02 | 核對收件交易、一般同步、觀察補查與事件唯一性，修補併發與歸屬缺口 | 01、02、10 | 完成（Claude Code） 011328b。[紀錄](devlog/HA03.md)，無缺口，新增並行觀察回歸 |
| HA04 | B／身分 | HA02 | 共用限流、來源信任、工作階段與撤權跨節點回歸 | 07 | 完成（Claude Code） 9f6e91c。[紀錄](devlog/HA04.md)，0044 |
| HA05 | B／儲存 | HA02 | 一般產物掛載驗證、原子發布、下載、清理與中斷復原，外掛輸出回歸 | 08 | 完成（Claude Code） d21cd6b。[紀錄](devlog/HA05.md)，0045；實機共享掛載待 HA10 |
| HA06 | C／派送 | HA03 | 競領與排空、開始確認、代次驗證、完成重播、回收與錯誤分類 | 03～05 | 完成（Claude Code） d30ace9。[紀錄](devlog/HA06.md)，暫時錯誤 503 |
| HA07 | C／執行 | HA06 | 單機完整計畫、有限續租、取消與容器清理，驗版本及步驟順序 | 03～05 | 完成（Claude Code） e2f5096。[紀錄](devlog/HA07.md)，實機 Docker 待 HA10 |
| HA08 | C／核對 | HA06 | 代理收據、遺失回應、未知處置與手動重試，驗遲到回報 | 05、06 | 完成（Claude Code） f111a6b。[紀錄](devlog/HA08.md)，0046；修正失敗收據無法重試 |
| HA09 | D／維運 | HA04、HA05、HA07、HA08 | 撤離與依賴故障、跨副本追查、排隊原因、一般部署與通知回歸，更新部署及操作指南 | 03、07～10 | 完成（Claude Code） 5ee197f。[紀錄](devlog/HA09.md)，排隊原因 API、撤離與 DB 中斷情境、部署文件 |
| HA10 | D／整合 | HA09 | 全套主線與故障注入、實機驗收、升級回退與整合交接 | 01～10 | 整合完成（Claude Code） 39a7321、6816f11。[交接](handoff/HA-integration.md)，嚴格模式 0 GAP；實機 NOT_RUN，HA 尚未驗收 |

## RF 分工

[開工交接](handoff/RF00.md) · [分批計畫](implementation-plan.md#rf-實作計畫) · [RF 驗收條件](../requirements/refactoring.md)

本表是 RF 唯一進度來源。2026-12-22 建立。認領時將狀態改為進行中並填執行者，完成時附驗收紀錄連結與提交。相依已完成才可開始，受阻寫明重試條件。相同檔案由整合負責人依序合併。

| 任務 | 批／主責 | 相依 | 範圍與交付 | RF-AC | 狀態 |
| --- | --- | --- | --- | --- | --- |
| RF00 | 0／整合 | 無 | 規格、流程、計畫與[交接](handoff/RF00.md) | 01–13 規劃 | 已完成（文件） |
| RF01 | 0／整合 | RF00 | 確認 Git、環境及全套基線，建立結果紀錄 | 01、04 | [已完成基線](devlog/RF01.md) bfbd1f7 |
| RF02 | 0／前端 QA | RF01 | 重現並定位 Playwright 收尾，獨立驗證修正或記錄無法重現條件 | 04 | [已完成](devlog/RF02.md) 7bb7752（配套 Chromium） |
| RF03 | 1／文件 | RF01 | D1、D2 更新登入、PL、API、部署與操作入口 | 02、03 | [已完成](devlog/RF03.md) dc0a583 |
| RF04 | 1／文件 | RF03 | D3 文件清冊、歷史歸檔、刪除過期重複說明與斷鏈檢查 | 03 | [已完成](devlog/RF04.md) 094a2f4 |
| RF05 | 2／Go | RF01 | T1 internal/branchref 表格測試與跨服務案例 | 05 | [已完成](devlog/RF05.md) 3a7c002 |
| RF06 | 2／Go | RF01 | T2 plugins/schema 與 server/ldap_config 特徵測試 | 06、07 | [已完成](devlog/RF06.md) 36f8610 |
| RF07 | 2／資料層 | RF01 | T3 store 工作區設定與 PostgreSQL 回滾測試 | 08 | [已完成](devlog/RF07.md) 8217772 |
| RF08 | 2／外掛 | RF01 | T4 flows、http、pluginsource 與 pluginrunner 失敗注入及並發測試 | 09、10、12 | [已完成](devlog/RF08.md) 20840b9、d0e808b |
| RF09 | 2／部署 | RF01 | T5 orchestration 派送與恢復，盤點其餘 Go 套件及 Python 缺口並補測 | 11、13 | [已完成](devlog/RF09.md) 18d9769、753f0dd、8727d12、521ffa6 |
| RF10 | 2／前端 | RF01 | T6 Vitest、lockfile、純函式測試、看板特徵與 CI | 04、11 | [已完成](devlog/RF10.md) f973006 |
| RF11 | 3／外掛 | RF06 | R1 拆 schema，保留驗證順序 | 06 | [已完成](devlog/RF11.md) 7874ade |
| RF12 | 3／認證 | RF06 | R2 拆 NewLDAPClient | 07 | [已完成](devlog/RF12.md) c10461d |
| RF13 | 4／前端 | RF02、RF10 | R3 先移卡判斷後拖曳與寫入，補抽出函式測試 | 11 | [已完成](devlog/RF13.md) 790ca43、8917483、e9d3582、3f0ecd2 |
| RF14 | 4／外掛 | RF08、RF11 | R4 拆 scope.compile | 09 | [已完成](devlog/RF14.md) 76e0714 |
| RF15 | 4／外掛 | RF14 | R5 拆 api.route，重驗同鍵競爭 | 10 | [已完成](devlog/RF15.md) f5f7631 |
| RF16 | 4／執行環境 | RF08 | R6 拆 Docker.execute，核對取消與清理 | 12 | [本機完成](devlog/RF16.md) b10b589、2166724，專用 Linux 輸出留額待驗 |
| RF17 | 5／資料層 | RF07 | R7 重評後拆 SaveWorkspaceGitLab | 08 | [已完成](devlog/RF17.md) 868291e |
| RF18 | 6／整合 | RF04、RF05、RF09、RF12、RF13、RF15、RF16、RF17 | 全套回歸、重新評分、交付 RF-integration.md | 01–13 | [本機已交付](handoff/RF-integration.md) d825ceb，[回歸紀錄](devlog/RF18.md)，AC12 專用 Linux 待驗 |

## PL 交接入口

本機整合｜[PL 分工](#pl-分工) · [開工交接 PL00](handoff/PL00.md)。

## 工單增強、介面精進與企業 LDAP 分工

狀態更新於 2026-12-12：TW01～TW10 已完成實作、合併並通過完整整合驗證（見[整合交接](handoff/TW-integration.md)）。依[實作計畫](implementation-plan.md#工單增強介面精進與企業-ldap-實作計畫)的批次與合併順序認領，驗收依[產品規格](../requirements/spec.md#工單增強介面精進與企業-ldap-規格) `TW-AC01`～`TW-AC14`。

### 第 1 批：企業 LDAP 取代 OIDC

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [TW01 企業 LDAP 認證核心與移除 OIDC](handoff/TW01.md) | Go；無相依；已完成並整合 | 移除 `oidc_client.go`、`oidc_config.go`、`login_attempt.go`、`/auth/callback` 及 `go-oidc`/`oauth2` 依賴；導入 `go-ldap/ldap/v3` 雙階段 Bind 驗證器、限流與 `ExternalIdentity`。 | TW-AC09、10、11、12 |
| [TW02 LDAP 設定檢查與部署範本](handoff/TW02.md) | Go／平台；依 TW01；已完成並整合 | 擴充 `cmd/husky-config check` 檢查 LDAP 設定、密碼檔權限與 TLS/Bind；更新 `deploy/README.md` 與 `deploy/compose.ldap.example.yaml`。 | TW-AC09 |
| [TW03 前端企業 LDAP 登入畫面與 E2E](handoff/TW03.md) | React；依 TW01 契約；已完成並整合 | 改為企業帳密表單 `POST /auth/login`、`204` 登出、`auth_not_enabled` 開發模式、Vite `/auth` proxy 與 `session.spec.ts`。 | TW-AC10、11、12 |

### 第 2 批：工單功能後端增強

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [TW04 工作區主單中繼資料與外部連結](handoff/TW04.md) | Go／PostgreSQL；無相依；已完成並整合 | migration `0034_workspace_tickets.sql`；工作區外部連結範本與主單標題／備註讀寫端點與跨頁投影。 | TW-AC01 |
| [TW05 孤兒卡封存、單號重算與留言編輯刪除](handoff/TW05.md) | Go／PostgreSQL；無相依；已完成並整合 | migrations `0035`、`0036`；孤兒卡手動封存、單號規則回溯重算（含 `dryRun`）與作者留言編輯／軟刪除。 | TW-AC02、03、04 |

### 第 3 批：UI/UX 設計對齊與操作升級

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [TW06 主題統一、部署目標三分頁對話框與死碼清理](handoff/TW06.md) | React；無相依；已完成並整合 | 收斂 A 方案深藍變數至 `styles.css` `:root`、單一部署目標三分頁對話框、點遮罩關閉、減少動態偏好與死碼清理。 | TW-AC05、08（遮罩部分） |
| [TW07 全域搜尋、看板篩選與詳情直連操作](handoff/TW07.md) | React；依 TW04、TW05、TW06；已完成並整合 | 全域工單搜尋、看板文字／異常篩選、詳情編輯主單／直連移卡／孤兒卡封存／留言編刪、範本與重算設定、Webhook 複製。 | TW-AC01～04、06、07 |

### 第 4 批：事故脫困、細節打磨與整合驗收

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [TW08 未知狀態退版手動放棄（前後端）](handoff/TW08.md) | Go／React；無相依；已完成並整合 | migration `0037_rollback_abandon.sql`、`POST /api/v1/rollbacks/{rollback}/abandon` 與 `RollbackPage` 放棄操作。 | TW-AC13 |
| [TW09 前端互動細節打磨](handoff/TW09.md) | React；依 TW06；已完成並整合 | 首頁重載防閃爍、凍結期時區標示與 `CursorPagination` 上一頁導覽。 | TW-AC08 |
| [TW10 整合驗收、HD00 與操作指南同步](handoff/TW-integration.md) | QA／Tech Lead；依 TW01～TW09；已完成 | Go `-race`、PostgreSQL 17 整合測試（`0001`～`0037`）、前端建置與 Playwright 94/94 通過；同步 HD00 與操作指南。 | TW-AC01～TW-AC14 |

### 下一階段獨立架構簡化

| 任務 | 主責／相依／狀態 | 交付與完成條件 | 驗收 |
| --- | --- | --- | --- |
| [TW11 收斂部署線單一模型（移除 `board_lists` 雙軌）](handoff/TW11.md) | Go／PostgreSQL；依 TW10；已完成並通過 PostgreSQL 17 整合測試 | 收斂組版、發版、衝突警示與工單摘要至部署線單一來源，保留最小批次與相容邊界（詳見 `TW11.md`）。 | AC、DL、CC-AC、HD-AC、TW-AC 整合回歸 |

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

## PL 分工

需求編號指 [PL-AC](../requirements/plugin-pipelines.md)，批次依[實作計畫](implementation-plan.md)與[開工交接](handoff/PL00.md)。PL00 為文件基準。下表為原分工。六批已整合，PL16、PL19 及各批需要外部環境的驗收仍開放，詳見[整合結果與差異](handoff/PL-integration.md)。

| 工單 | 批次／主責 | 相依 | 交付與完成條件 | PL-AC |
| --- | --- | --- | --- | --- |
| PL01 | 1／契約整合 | 無 | 凍結角色、事件鍵、狀態列舉、YAML 解析範例、Go/TS 共用正反樣本、旗標與 migration 順序 | 01、02、08、19 |
| PL02 | 1／Go 身分 | PL01 | 加入範圍能力、首位管理員佈建、預設拒絕及稽核。既有全域身分不自動取得新權限 | 01、16 |
| PL03 | 1／React 導覽 | PL01 | 共用側欄、服務分頁、深連結與快取鍵；接 PL02 驗權後驗收空集合及無權狀態 | 01、14 |
| PL04 | 2／平台 | PL02 | 映像隔離匯入、驗摘要、核准、Runner 登記、池綁定及儲存預留 | 03、17 |
| PL05 | 2／Go 目錄 | PL04 | 解析及驗證 YAML、表單 schema、發布不可變版、引用查詢、憑證範圍與停用 | 02、03、16 |
| PL06 | 2／React 設定 | PL03、PL05 | 元件庫、版本差異、映像與憑證管理、錯誤定位及預覽表單 | 02、03、16 |
| PL07 | 3／Go 流程 | PL05 | 三層有效值、實例引用、版本區間、修訂衝突、階段改名及刪除處理 | 04、05、06 |
| PL08 | 3／React 編排 | PL06、PL07 | 桌面三欄、拖曳及鍵盤、草稿、觸發設定、輸入綁定及衝突重載 | 04、06、14 |
| PL09 | 3／看板整合 | PL08 | 欄首批次摘要、範本反查、分頁往返與跨服務快取驗收，LOCAL 保持純追蹤 | 05、14 |
| PL10 | 4／Runner | PL04、PL07 | 專用執行池、身分、領取與租約、容器隔離、逾時、資源上限及孤兒回收 | 10、20 |
| PL11 | 4／GitLab 與產物 | PL07 | 固定 SHA、準備腳本、附件與 job 核對、快取及唯讀掛載清單 | 09、10 |
| PL12 | 4／Go 排程 | PL10、PL11 | 合成試跑、手動快照、分組屏障、輸出收件、檢查結果及異常重試 | 09、11、12、20 |
| PL13 | 4／React 執行 | PL12 | 試跑、實例明細、增量日誌、下載及鎖定、人工操作與原 run 連結 | 12、14、15 |
| PL14 | 5／事件整合 | PL12 | 影子收集、派送歸屬、補查游標、去重與終態訂閱，原流程無外掛寫入依賴 | 05、07、08 |
| PL15 | 5／平台整合 | PL10、PL12 | 外送代理、動作授權、遮罩、撤權、回執及不明結果核對，接收端驗次數 | 10、13、16 |
| PL16 | 5／全端驗收 | PL13、PL14、PL15 | 從真實 CI 到看板結果、調閱與人工核對，覆蓋斷線和重啟 | 07、08、13、14、18 |
| PL17 | 6／Go 維運 | PL12、PL15 | 配額、排程、鎖定、預覽與實刪、引用競爭、清理失敗續作 | 15、17、20 |
| PL18 | 6／React 維運 | PL17 | 工作區儲存與清理、平台總覽、容量告警、Runner 排空及稽核查詢 | 15、17、19 |
| PL19 | 6／整合負責人 | PL16、PL18 | 完整回歸、舊版升級與停派實演，更新部署文件、操作指南、最終證據及開放清單 | 01–20 |
