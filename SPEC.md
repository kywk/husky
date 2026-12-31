# Husky 重製與驗收入口

以[產品規格](docs/requirements/spec.md)的端到端情境與各節驗收條件判定行為，以 [DESIGN.md](DESIGN.md) 判定畫面與互動。實作順序可依下表重建。保留既有 URL、資料識別與錯誤語意，歷史交接與原型僅作參考。

| 階段 | 重建結果 | 可比對的依據 |
| --- | --- | --- |
| 身分與工作區 | 登入後回原頁，切區重查權限，清除前一區的資料 | [工作階段](docs/api/session.md)、[工單與 LDAP](docs/api/ticket-ux-ldap.md) |
| 服務與規劃 | 接入 repo，分支產生來源卡，多線指派與批次可獨立排序 | [部署線](docs/api/deployment-lines.md)、[系統邊界](docs/architecture/overview.md) |
| 組版與發版 | 以固定快照執行，核對候選與產物，經核准發版，結果未知時先核對 | [部署執行](docs/api/deployment-line-runtime.md)、[發版](docs/api/releases.md)、[治理](docs/architecture/hardening-and-governance.md) |
| 讀取與追溯 | 從兩張矩陣追到同一張卡、版本與封存，驗證換版、切區與分頁 | [對接契約](docs/api/control-center.md)、[多工作區測資與預期結果](docs/api/control-center-cc01.json) |

建置細節從以下依據取得，避免從畫面反推。

- **執行狀態**：組版與派送狀態見[部署執行](docs/api/deployment-line-runtime.md)，發版與退版的轉移圖見[治理架構](docs/architecture/hardening-and-governance.md)。
- **資料結構**：以依序套用的 [migration](internal/store/migrations/) 為準，新建資料庫也由此產生。
- **回應欄位**：以[契約樣本](web/tests/contracts/)逐欄比對，欄位省略與 null 的差異也算在內。
- **CI 整合**：Job 收到的變數與回報檔見[設定快照](docs/api/deployment-line-runtime.md#ci-設定快照)，檔案上傳見[產物上傳](docs/api/README.zh-TW.md#ci-產物上傳)。
- **設定**：環境變數與預設值見[正式安裝](deploy/README.zh-TW.md)與[設定範例](deploy/husky.env.example)。

重製時最容易偏離的語意如下，任一項不符即視為行為落差。

- **規劃與實際分開**：移卡只改規劃。環境版本只採已核對的部署證據，無法證實時顯示待核對，不推測。
- **固定快照**：組版固定設定修訂、基底、卡片順序與 SHA。遇到第一個衝突即停，不部署。
- **先核對再重試**：外部結果未知時，以原操作識別碼查回結果，不重新派送。
- **同一產物**：正式發版沿用 UAT 核准的 SHA 與產物。內容或基底改變須重新驗收。
- **修訂衝突**：過期寫入回 409，保留使用者草稿並提供重新載入。
- **讀取成本**：總覽與主單索引的耗時不隨部署紀錄累積，見[歷史收合](docs/architecture/recovery-and-reads.md#部署歷史的收合)與 HD-AC12。

先驗證預設單機流程。啟用[外掛](docs/requirements/plugin-pipelines.md)或[高可用](docs/requirements/service-ha.md)時，另跑各專題驗收。依[驗收原則](.agent-rules/verification.md)區分瀏覽器模擬、資料庫整合和實機證據。
