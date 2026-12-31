# 驗收原則

依[產品規格](../docs/requirements/spec.md)及相關專題選取受影響的 AC，記錄操作、預期與實際結果。交接更新[分工表](../docs/tracking/tasks.md)，未驗項目附重驗條件。

## 控制中心對接

每個交接列出對應的 CC-AC、既有 AC、執行環境、命令及結果。可操作原型用來比對導覽、字級、配置與互動；正式功能的證據取自 React 入口、Go API、資料庫與所需的 GitLab／Runner 整合。

- **導覽與查詢**：用兩個工作區、重名 repo、同一主單跨多服務走查。從首頁數量、前五張與展開結果一路核對至服務卡片，切換工作區後重查快取與直接網址。部署結果未知時核對現行版本、最近成功及缺少證據三種顯示。
- **看板與設定**：以兩個瀏覽器工作階段驗證移卡與設定修訂衝突、跨欄或批次移動及重新載入。一起核對桌面、窄螢幕、鍵盤操作及雙擊的替代入口。
- **CI 與外部系統**：用本機 GitLab、Runner 與測試接收端追蹤同一次部署的識別碼、檔案下載及各端點投遞。涵蓋錯誤歸屬、重送、結果未知與部分失敗，確認不重複部署。環境或帳號尚未就緒時記錄未驗項與重驗條件。

現有啟動方式與實機驗證入口見[本機開發](../docs/guides/development.md#本機開發)、[整合驗收](../scripts/qa/README.zh-TW.md)及[具名登入 lab](../docs/guides/user-guide.md#lab-具名登入驗收)。

## 讀取模型與介面回歸

- 改動總覽、主單索引或部署證據的 SQL 時，執行 `TestPostgresHistoryMatchesRecompute` 與 `TestPostgresScaleMeasurements`（設 `HUSKY_HD09_BENCH=1`），附改前改後數字。
- 新增或改名按鈕與連結時，以[名稱檢查](../web/tests/accessibility.ts)確認可存取名稱包含畫面文字。

## 上線強化與發版治理

交接列出對應的 HD-AC。安全項目以負向測試斷言沒有外部請求與機密讀取。涉及派送的項目（退版、放棄部署、併發）須包含 worker 重啟與重複回報。PostgreSQL 整合測試因缺少 `HUSKY_TEST_DATABASE_URL` 而略過時，記為未驗。
