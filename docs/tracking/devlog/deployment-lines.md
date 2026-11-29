# 可配置部署線整合紀錄

| Wave | 整合範圍 | 驗收方式 |
| --- | --- | --- |
| 1 | DL1、DL2 將既有看板移轉為預設線，新增部署線頁籤、一張來源卡的多筆指派及目標資訊對話框。 | PostgreSQL 驗證舊資料移轉、同時更新與跨 repo 隔離。瀏覽器驗證移卡與修訂衝突。 |
| 2 | DL3、DL4、DL6、DL7 串接實體目標排程、固定產物派送、發版核准、工單摘要、workspace 樣板與 repo 分支設定。 | PostgreSQL 與 bare Git 驗證跨線佇列、指定批次、固定分支與重試。瀏覽器驗證 A/B 回條及樣板版本選擇。 |
| 3 | DL5 以隔離 GitLab、專案 Runner 與 PostgreSQL 執行端到端驗收。 | 從同一 SHA 建置 API、worker 與前端，逐筆比對五筆 pipeline 的目標、產物與部署收據。 |

## 驗收涵蓋範圍

- 兩條線各自持有同一工單的指派，輪流部署共用 DEV。只有最近完成部署的線可成為該目標的現行版本。
- 兩個 UAT 使用同一候選 SHA 和相同 SHA-256 的原始產物。內測失敗時可獨立重試，成功後才更新該 repo 的 `deploy/qa-canary`。
- Workspace 樣板透過 PostgreSQL 和瀏覽器驗證。兩個 repo 可獨立覆寫分支，更新樣板後由 repo 明確選版套用。
- A/B 部署證據與外部導流回條以自動化測試驗證。實機場景使用兩個 UAT 和測試部署服務。外部流量控制器負責實際權重。
- 發版續作回歸涵蓋 main 快轉後中斷、產物不符及單筆重試。只有完成候選與產物核對的正式部署才寫入目標的已確認版本。

操作與重跑方式見[使用指南](../../guides/user-guide.md)及[實機驗收手冊](../../../scripts/qa/README.md)。

## 2026-11-29 驗收結果

| 項目 | 固定版本與結果 |
| --- | --- |
| 後端 | 使用 PostgreSQL 16 完成 `go test -race -count=1 ./...` 與 `go vet ./...`。在含 `4a8c751` 的整合版單跑 `TestPublishRecoversAfterMainFastForward`，含正式目標互斥斷言，通過。 |
| 前端 | `37f7460` 的正式建置與 15 項 Chrome Playwright 測試通過，含工作區樣板、跨線摘要、自訂批次核准與 A/B 觀測。 |
| DL5 GitLab | `37f7460`，隔離專案 14。共用 DEV 使用 pipeline 22、23。正式 UAT 使用 25，內測 UAT 的 24 刻意失敗後由 26 單獨重試成功。兩個 UAT 的產物 SHA-256 均為 `8cf2f88c7aca4ae7c870785489362c51ec55fc9a3d2791a80886f530a698340d`。雙線看板與工單摘要的真實 API 瀏覽器走查通過。 |
| DL-09 雙 repo | `6c4eecf`，專案 17 與 18 套用同一份樣板。Pipeline 27 部署至 `dl5/staging`，`deploy/staging` 指向 `507da5c`。專案 18 獨立覆寫後，pipeline 28 部署至 `dl5/canary`，`deploy/canary` 指向 `e4e6d81`。結束時重讀兩個 repo 的設定與 ref，皆與個別部署一致。 |
