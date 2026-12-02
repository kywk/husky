# FR1 正式發版復原

`work/fr1` 已完成實作與本機驗證，已合入整合分支。共用 QA 以 GitLab CE 19.6.2 與專案 Runner 完成 RR-01、AC-09 實機驗收。

Migration 0019 為原派送 claim 加入可空的 `rejection_code`。GitLab 的建立端點使用不保存驗證失敗 pipeline 的模式。Husky 只對該次 POST 明確回報的 workflow 過濾或 job 規則清空驗證結果保存原因碼。一般 HTTP 錯誤與缺失證據維持原 operation ID 和目標席位。 [GitLab 建立 pipeline 原始碼](https://gitlab.com/gitlab-org/gitlab/-/blob/master/lib/api/ci/pipelines.rb#L114-129)

升級時先套用 migration 並更新 API 的 Runner 核對入口，再以新 worker 領取工作。升級前已領取的操作保留空原因碼，依原 operation ID 查核。回切前停止新 worker 領取，保留欄位與嘗試歷史。若舊 worker 遇到尚未消化的明確拒絕紀錄，恢復新 worker 後可接續處理。

## 本機驗證

後端以 PostgreSQL 17 的獨立測試 schema、本機 bare Git repo 與受控 GitLab HTTP 回應驗證。前端使用本機 Chrome 與 Playwright 的 API fixture。

| 驗收 | 操作與預期 | 結果 |
| --- | --- | --- |
| RR-01 | main 快轉後拒絕建立 pipeline，在保存拒絕碼後中斷 worker。重啟後應可沿原核准、SHA 與產物續作。 | PASS。重啟後回到 `retryable` 並釋放席位。兩筆並行續作只新增一次派送，同批封存一次，下一批完成。 |
| RR-02 | POST 已受理但回應中斷，重啟後先查無 pipeline，再暫停產物讀取。應持續核對原操作。 | PASS。先後保留席位與已查得的 pipeline，證據恢復後以同一操作封存，晚到拒絕寫入未改動結果。 |
| AC-09 | 應對 main 或列表漂移要求重驗，並恢復 main 已快轉的原發版工作。 | PASS。既有漂移與中斷復原測試通過，正式證據對應核准的候選與產物。 |
| 遷移與共用 guard | 以升級前已領取的資料套用 migration。核對一般組版與正式發版 claim、Runner 驗證，以及拒絕寫入的專案範圍。 | PASS。舊 claim 仍可讀，拒絕碼為空。只有相符專案的單一 claim 可保存原因，拒絕紀錄使該操作的 Runner 核對失效。 |
| 發版頁 | 觀察可續作、待核對與成功，核對原因、pipeline 連結與封存。 | PASS。Chrome 情境中續作沿用原核准，待核對時自動更新，重新開啟原工作可查到封存。 |

後端結果見本機 `/private/tmp/husky-fr1-evidence.JnLaF4/go-postgres.log`，端到端受控案例為 `TestPublishRecoversRejectedAndUnconfirmedDispatches`。前端建置及 Chrome 案例通過，本機瀏覽器紀錄在 `/private/tmp/husky-fr1-evidence.JnLaF4/playwright.log`。

已設定測試用 `HUSKY_TEST_DATABASE_URL` 時，可從專案根目錄重跑。

```sh
go test -race -count=1 ./internal/gitlab ./internal/release ./internal/orchestration ./internal/store
npm --prefix web run build
PLAYWRIGHT_CHROMIUM_CHANNEL=chrome npm --prefix web test -- tests/operations.spec.ts
```

## 最終整合實機

首輪整合提交 `d1e2e18` 在 GitLab 19.6.2 完成 UAT，但 RR-01 停在 `production_lookup_pending`。專案 3、schema `fr1_21e851f7637e` 的正式派送已有 claim，原因碼仍為空，目標席位保留。從 GitLab API 查得該操作有 0 筆 pipeline。

隔離專案重現 GitLab 19.6.2 對 workflow 拒絕回傳 HTTP 400，`message.base` 只有 `The pipeline did not run. Review the workflow:rules configuration for the pipeline.`。舊 adapter 將這個回應判為待核對。修正後，新舊兩個已確認的完整訊息都對應 `workflow_filtered`，並經由原 claim 的條件寫入持久化。

修正版以 qa 專案 10 和獨立測試 schema 直接驗證 GitLab adapter 與 PostgreSQL guard。第一筆 POST 的拒絕碼保存於原 claim，重建 adapter 後可讀回，重複啟動累計仍只有一筆 POST。以真實回應重播的 RR-01、RR-02 受控發版案例，以及錯誤 HTTP 狀態、混合訊息與 guard 寫入失敗案例也通過。單筆實機紀錄在本機 `/private/tmp/husky-fr1-rejection.XUEuWW/verified-live.log`。

整合提交 `ed44545` 的 RR-01、AC-09 實機通過。專案 12 的原操作保存 `workflow_filtered`，worker 重啟並收到兩次續作後只新增一個操作。Runner 7 的 pipeline 8 與 deployment 8 核對原 SHA 及產物，封存一次；下一批也成功發版。紀錄為 `husky-fr1-8216ff5e6cbb-r1so8rk3/evidence.jsonl`。從最終整合 checkout 使用已啟動並完成 `qa-config` 的預設 `qa`。腳本建立專用 GitLab 專案、Runner 與 PostgreSQL schema，並使用同一 API 別名的驗收鎖。測試結束回收本次 API、worker 與 Runner 容器。

```sh
python3 -B scripts/qa/fr1.py --revision HEAD
```

`evidence.jsonl` 記錄最終提交、拒絕碼、兩次 operation ID、Runner 證據、SHA、產物及封存結果。結尾 `scenario_passed` 表示實際拒絕、重啟、同批續作與下一批發版均完成。RR-02 的回應遺失與產物暫時讀不到由上方受控案例驗證。
