# RF 整合交接｜2026-12-22

合併版 `d825ceb75025eed4956d956fff30a7af5df1bf92`。D1～D3、T1～T6、R1～R7 已整合。**RF-AC12 的專用 Linux 輸出留額仍開放**，PL16、PL19 的外部驗收維持原狀，外掛預設關閉。[分工與提交](../tasks.md#rf-分工) · [驗收命令](../devlog/RF18.md) · [規格](../../requirements/refactoring.md) · [PL 邊界](PL-integration.md)

## 行為驗收

| RF-AC | 結果與證據 |
| --- | --- |
| 01 | PASS。基線與整合版均通過 Git 物件及匯出檢查，保留來源 SPEC 衝突副本。[RF01](../devlog/RF01.md) |
| 02、03 | PASS。入口改為 development 與 LDAP，更新具名登入、PL 實況，歸檔舊指南。只驗文件及本機契約。[RF03](../devlog/RF03.md)、[RF04](../devlog/RF04.md) |
| 04 | PASS。CI 反例在單元階段失敗。系統 Chrome 三 worker 仍可能因更新程序持有輸出管線卡住，改以配套 Chromium 驗收，未加入強制退出。[RF02](../devlog/RF02.md)、[RF10](../devlog/RF10.md) |
| 05 | PASS。前綴、捕獲、保留名稱、父子分支與三個服務的主單彙整。[RF05](../devlog/RF05.md) |
| 06、07 | PASS。固定 YAML 拒絕順序、缺省與上限、LDAP URL、DN、Filter、群組、CA 與密碼檔。非法設定無連線。[RF06](../devlog/RF06.md)、[RF11](../devlog/RF11.md)、[RF12](../devlog/RF12.md) |
| 08 | PASS。兩工作區、憑證保留與換站、舊修訂、鎖競爭、兩處寫入失敗後重讀一致。未改 migration。[RF07](../devlog/RF07.md)、[RF17](../devlog/RF17.md) |
| 09、10 | PASS。相同事件時間點與步驟覆寫、跨組繫結和失敗前物件一致。同鍵競爭只寫一次，衝突、撤權、隔離與稽核失敗未新增資料。[RF08](../devlog/RF08.md)、[RF14](../devlog/RF14.md)、[RF15](../devlog/RF15.md) |
| 11 | PASS。重建 worker 重送未知及終態，派送、通知各一次。看板以共用 API 替身核對雙視窗、原位、409、切區、窄螢幕與鍵盤焦點。未接外部 GitLab。[RF09](../devlog/RF09.md)、[RF13](../devlog/RF13.md) |
| 12 | 本機 PASS，專用 Linux NOT_RUN。模擬準備、留額、建立、逾時、取消與移除未確認。實際 Docker 核對唯讀輸入、禁網、運算及暫存限制、結果與殘留。專用主機重跑條件見 [RF16](../devlog/RF16.md)。 |
| 13 | 本機 PASS。入口特徵、反例、回歸及逐套件量測見本頁和各批紀錄。未發現公開介面、錯誤格式、交易順序或資料庫結構差異。 |

## 改前改後

沿用 RF01 的 Go AST 計數，非測試函式 1,147 → 1,172，超過 40 行者 130 → 127。前端以 BoardWorkspace 到下一個函式宣告的行差計算。拆分後的入口涵蓋較少責任，函式覆蓋率須與套件結果一起閱讀。

| 入口 | 行數 | 入口敘述覆蓋率 | 原入口保留 |
| --- | ---: | ---: | --- |
| schema | 107 → 24 | 61.6% → 100% | 解碼、正規化與錯誤順序 |
| NewLDAPClient | 99 → 31 | 86.8% → 100% | 預設值與建構順序 |
| BoardWorkspace | 573 → 323 | 未量測 | 工作區、看板、篩選與呈現 |
| scope.compile | 96 → 33 | 71.8% → 86.4% | 完整群組才對後續可見 |
| api.route | 123 → 100 | 75.3% → 85.1% | 交易、鎖定、授權與稽核 |
| Docker.execute | 119 → 86 | 70.1% → 82.5% | 移除確認、釋放與目錄保留 |
| SaveWorkspaceGitLab | 118 → 71 | 0% → 91.7% | 列鎖、修訂與原子寫入 |

## 成熟度重評

依 RF00 八項等權平均，**76 → 83**（662 ÷ 8 四捨五入）。這是工程判斷。未達 85，不以分數代替驗收。

| 面向 | 前 → 後 | 判斷依據 |
| --- | ---: | --- |
| 架構 | 88 → 88 | 服務與資料責任維持原狀 |
| 套件 | 83 → 86 | 缺直接測試由七個降至一個，plugin-worker 只含程序入口 |
| 維護性 | 74 → 80 | 七個入口可分段核對，HTTP 與容器生命週期仍長 |
| 函式 | 70 → 76 | 七處縮短，但全專案長函式僅少三個 |
| 測試 | 78 → 85 | 新增合成反例、實際交易失敗與競態驗證，仍有外部缺口 |
| 前端 | 78 → 84 | 單元測試納入兩套 CI，雙視窗與焦點可重跑，未量前端覆蓋率 |
| 文件 | 61 → 86 | 登入與 PL 矛盾已修正，四條失效引用已排除，外部網址未查 |
| 維運 | 76 → 77 | 增加容器隔離實測入口，專用 Linux 留額待驗 |

## 全套回歸

**本機 PASS。** Go CI 和獨立覆蓋重跑皆退出 0，頂層 199 → 225、子測試 248 → 267，共 492 通過，5 項允許略過。Python 12 → 17、Vitest 由無入口到 8 項、型別與建置通過。Playwright 由 95 項勾選後退出 143，到配套 Chromium 96 項通過並正常退出 0。兩次瀏覽器不同，不能推論系統 Chrome 已修復。

同一組 32 套件，Go 1.27.4 的敘述覆蓋率由 **66.6%（8,841／13,265）到 71.3%（9,514／13,343）**。以各自套件測試計算，保留所有低覆蓋入口。測試、略過原因與額外跨套件觀察見 [RF18](../devlog/RF18.md)。

| 套件 | RF01 | RF18 |
| --- | ---: | ---: |
| cmd/api | 41.1% | 41.1% |
| cmd/husky-config | 69.1% | 69.1% |
| cmd/husky-session | 73.9% | 73.9% |
| cmd/plugin-runner | 0.0% | 41.5% |
| cmd/plugin-worker | 0.0% | 0.0% |
| cmd/worker | 0.0% | 16.7% |
| internal/application | 10.0% | 70.0% |
| internal/artifacts | 71.8% | 71.8% |
| internal/board | 65.5% | 65.5% |
| internal/branchref | 0.0% | 100.0% |
| internal/contractsample | 0.0% | 81.7% |
| internal/controlcenter | 89.3% | 89.3% |
| internal/domain | 80.8% | 80.8% |
| internal/gitexec | 81.7% | 81.7% |
| internal/gitlab | 77.0% | 77.0% |
| internal/gitlabsync | 79.0% | 79.0% |
| internal/governance | 0.0% | 80.5% |
| internal/lines | 84.6% | 84.6% |
| internal/metrics | 81.1% | 81.1% |
| internal/orchestration | 65.6% | 65.6% |
| internal/pluginrunner | 69.2% | 75.0% |
| internal/plugins | 62.1% | 68.2% |
| internal/pluginsource | 45.4% | 45.7% |
| internal/plugintransport | 69.7% | 69.7% |
| internal/provider | 0.0% | 100.0% |
| internal/release | 80.4% | 80.4% |
| internal/secrets | 92.1% | 92.1% |
| internal/server | 78.4% | 81.6% |
| internal/store | 14.9% | 39.6% |
| internal/templates | 81.7% | 81.7% |
| internal/webhooks | 80.9% | 80.9% |
| scripts/ci/skipgate | 72.9% | 72.9% |

## 剩餘風險與回退

Go 敘述覆蓋率未達 80%。下列為建議後續工單，尚未排期，未建立遠端 issue。

| 建議工單 | 風險 | 可驗收結果 |
| --- | --- | --- |
| RF-F01 | plugin-worker 入口、Runner 主機與來源取件仍可能在實際環境失敗 | 接續 PL16，在具備共用掛載的專用 Linux 跑 RF16 標籤測試，核對留額、卸載、重啟回收、固定版本取件與殘留 |
| RF-F02 | store 的分頁巡檢、租約與關聯讀取主要依賴消費端驗證 | 使用專用 PostgreSQL，直接重現重複游標、規則更新、舊租約與失敗後續掃，檢查跨區查詢 |
| RF-F03 | orchestration 的輪詢及查詢、board 的異常輸入與 plugins 交易錯誤仍有缺口 | 對 pollJob、GetRuns、看板錯誤回應、重送紀錄寫入失敗做注入，驗證狀態碼、零重複派送和回滾 |
| RF-F04 | 系統 Chrome 三 worker 持有管線，外部驗收與本機替身仍有差距 | 在更新後的 Chrome 重跑 RF02，配合 PL19 的隔離環境再驗外部通知、撤權和升級 |

回退依[分工表](../tasks.md#rf-分工)的提交編號，先撤 RF17、16、15、14，再依 RF13 紀錄反序撤寫入、拖曳、直接測試及規則，最後撤 RF12、11。保留仍可執行的特徵測試，若回退 Vitest 則在撤除相依測試後再反向提交 RF10。採 git revert 個別提交，勿重複回退整合提交，勿重寫歷史。沒有 schema 或旗標遷移。
