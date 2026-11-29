# v1 分波整合紀錄

基準文件提交為 `4eeb178`，整合分支為 `feature/husky-v1`。各實作在獨立工作樹開發。允許下游先做無相依部分，接上上游契約並通過該波驗證後才合併。

| 波次 | 工作範圍 | 整合檢查 |
| --- | --- | --- |
| 1 | T01 契約；T11 的實驗環境可獨立準備 | 契約套件與範例資料可供其他工作樹使用 |
| 2 | T02 資料與授權、T05／T09 前端、T07 Git 組版 | Go 入口可建置，前端可建置，組版器使用契約指定的 SHA |
| 3 | T03 事件、T04 看板、T06 排程 | 從 push 到卡片、移卡到持久化工作可串起 |
| 4 | T08 CI/CD、T10 UAT／發版 | 同一候選可部署、核准、正式發版、查封存 |
| 5 | T11 整合驗收與操作說明 | 對照 AC-01 至 AC-12，以實際執行結果記錄證據 |

## 執行證據

- Herdr 父終端 `t121`，工作者使用 `gpt-6.2-sol`、reasoning effort `max`。
- 開發測試以本機隔離的 GitLab、Runner 與 PostgreSQL 為目標。業務測試專案與容器均限 Husky 使用。
- Wave 1 契約 `5698da3` 已於 `0821846` 整合。五份 JSON 範例已由 T01 核對；整合後確認 Go 套件可列舉且差異格式通過檢查。
- 隔離環境：GitLab CE 19.6.1、GitLab Runner 19.6.1、PostgreSQL 16；GitLab 回環入口為 19881。Runner #1 已完成 [實驗環境 pipeline #1](http://127.0.0.1:19881/root/husky-t11-smoke/-/pipelines/1)，job #1 對應 commit `8afb5dfef2ef1d7f3b634f8c62d202486cea0215`，測試部署目標回傳的產物與 CI 證據一致。此步驗證實驗環境，產品端到端結果另記。
- T02 `b64ad53` 與 T07 `1c227fc` 已合入。T02 在 PostgreSQL 16 驗證資料持久化、workspace 隔離與服務啟停，T07 以 Git repo 驗證依序合併、衝突與 ref 更新。整合後 API、worker 與 Git resolver 編譯通過。本機的 GOROOT 指向舊 Go；本次採 Homebrew Go 並取消該環境覆寫。
- Wave 2、3：React 建置通過。T03 webhook／巡檢與 T04 看板交易已合入，T06 的排程、快照及環境讀取介面可編譯。前端用 T04 的最終回應呈現工單阻塞步驟與衝突檔案。
- Wave 4：T08 以操作 ID 核對部署，T10 綁定核准產物與 main 快轉。API 與 worker 的正式進入點組裝於 `6a187e7`，整個 Go 專案編譯通過。
- Wave 5：以 `6a187e7` 在本機 PostgreSQL 16 執行 `go test -race -count=1 ./...` 通過。實機驗收使用 GitLab 專案 7、8、9 與各自的 Runner，驗證環境繼承、QAS 衝突、跨服務摘要、發版、封存與 Chromium 畫面。[REG pipeline #8](http://127.0.0.1:19881/husky-qa/husky-t11-39cb9561ecc2-release/-/pipelines/8) 與 [PROD 測試 pipeline #11](http://127.0.0.1:19881/husky-qa/husky-t11-39cb9561ecc2-release/-/pipelines/11) 的產物 digest 相同。逐項結果見 [T11 驗收紀錄](../handoff/T11.md)。
- 第一次驗收遇到 Docker 自動移除容器的時序問題。修正 QA 啟動腳本後，使用同一產品版本完成實機驗收。GitLab、Runner、PostgreSQL 都是本機實例；DEV、QAS、REG、PROD 的部署目標是隔離測試服務。
