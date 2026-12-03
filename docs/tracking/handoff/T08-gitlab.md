# T08 GitLab HTTP adapter

`internal/gitlab.NewCI` 接受 `gitlab.Client` 與 `gitlab.DispatchGuard`。工作流先保存完整 `provider.DeploymentRequest`，再由 `ClaimDispatch` 依 repo 與操作 ID 核對請求並原子記錄送出權。`ClaimedRequest` 回傳已取得送出權的原請求。GitLab Pipeline API 的 POST 結果未明時，保留送出紀錄，後續以操作 ID 核對 GitLab。Runner 進入部署前的時效與授權檢查由 T08 工作流接入。

## GitLab 專案契約

- 使用 GitLab Pipeline API 針對候選分支啟動 pipeline。Husky 傳入 `HUSKY_OPERATION_ID`、`HUSKY_RUN_ID`、`HUSKY_CANDIDATE_SHA`、`HUSKY_ENVIRONMENT`，沿用核准產物時加傳 `HUSKY_ARTIFACT_ID`。應使用 `workflow.name: "husky:$HUSKY_OPERATION_ID"`；部署 job 由來源為 `api` 且有有效操作資訊的 pipeline 執行。Job 使用 `deploy` stage，並在部署前核對 SHA、目標、有效請求及既有產物。部署端依 repo 與操作 ID 保存結果，重送同一請求時沿用原紀錄。
- `HUSKY_ENVIRONMENT` 應與 GitLab `environment.name` 一致。Lab 使用 DEV、QAS、REG、PROD。流水號為 project scope 下的 pipeline ID、deployment ID 與部署 job ID。
- 部署 job 在 artifacts 保留 `husky-deployment.json`，欄位為 `operation_id`、`run_id`、`candidate_sha`、`environment`、`artifact_id`、`artifact_sha256`。`artifact_id` 為 `sha256:<64 個小寫十六進位字元>`，須等於 `sha256:` 加上 `artifact_sha256`。若已指定產物，證據須符合該識別碼。Adapter 從 GitLab deployment 綁定的 `deployable.id` 取證。GitLab 應透過設定的 GitLab 位址提供該 artifact 回應。
- GitLab 可能為從未開始的部署 job 保留 `skipped` deployment。Pipeline 已終止、部署 job 確實被跳過，且包含重試紀錄的所有部署 job 均未開始時，Husky 判為 `ci_failed`。環境巡檢略過同樣確認未開始的紀錄，並核對前一筆部署。開始時間缺漏、曾有部署 job 開始或查詢失敗時仍保留待核對。

## 驗證

| 驗收 | 操作 | 預期與實際 |
| --- | --- | --- |
| AC-04、AC-06 | 模擬 POST 回應失敗後重送及重啟 adapter | 共用 dispatch guard 保留送出紀錄。兩次呼叫僅發出一次 POST，查無外部 pipeline 時回報待核對。 |
| AC-06、AC-07 | 模擬編譯失敗、部署失敗、pipeline 成功但缺部署證據、產物環境不符、及有效部署證據 | 分別得到 `ci_failed`、`deployment_failed`、`unknown`、`unknown`、`succeeded`，僅最後一案附證據。 |
| AC-06、AC-07 | 以 GitLab API 替身重現 Invites pipeline #60327，涵蓋較早的部署、重試 job 已開始與開始時間缺漏。 | 建置失敗且部署從未開始時回報 `ci_failed`。環境巡檢可跨頁查回較早的成功部署，證據不足時維持待核對。隔離 PostgreSQL 16 的 Go 全套測試通過。 |
| AC-06、AC-07 | 2026-12-02 在 lab-masa 更新 Husky 至 `20261202T075610Z-6657836-skipped-c8bfd103`，等待先前的 worker 租約到期。 | 16:07:07 舊 #60327 判為 `ci_failed` 並結案。Husky 自動組入 `e5e1ba3`，派送 DEV [pipeline #60335](https://10.127.42.141:8888/dtc_ad/masa-invires-service/-/pipelines/60335)。驗收確認至新 pipeline 派送。 |
| AC-06、AC-12 | 隔離 GitLab repo `root/husky-t11-smoke` 查回 REG pipeline `1`、deployment `1`；由 adapter 另啟動 DEV 操作 `t03-adapter-1795916332224430000` | 查回 REG 證據，DEV pipeline `2` 與 deployment `2` 均核對成功。重送 DEV 操作回傳 pipeline `2`。兩筆 SHA 為 `8afb5dfef2ef1d7f3b634f8c62d202486cea0215`，產物為 `sha256:7cb24c0d52e284c2191e42cdc692a0b1f5c36f593e4ab5251d83e9962948921b`。 |

實機使用 GitLab CE、Runner 與 lab 假部署服務。持久化 dispatch guard、Runner 即時授權、固定 ref 補寫與環境佇列的整合驗收由各工作流任務接續。
