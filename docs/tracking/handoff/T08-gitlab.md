# T08 GitLab HTTP adapter

`internal/gitlab.NewCI` 接受 `gitlab.Client` 與 `gitlab.DispatchGuard`。工作流先保存完整 `provider.DeploymentRequest`，再由 `ClaimDispatch` 依 repo 與操作 ID 核對請求並原子記錄送出權。`ClaimedRequest` 回傳已取得送出權的原請求。GitLab Pipeline API 的 POST 結果未明時，保留送出紀錄，後續以操作 ID 核對 GitLab。Runner 進入部署前的時效與授權檢查由 T08 工作流接入。

## GitLab 專案契約

- 使用 GitLab Pipeline API 針對候選分支啟動 pipeline。Husky 傳入 `HUSKY_OPERATION_ID`、`HUSKY_RUN_ID`、`HUSKY_CANDIDATE_SHA`、`HUSKY_ENVIRONMENT`，沿用核准產物時加傳 `HUSKY_ARTIFACT_ID`。應使用 `workflow.name: "husky:$HUSKY_OPERATION_ID"`；部署 job 由來源為 `api` 且有有效操作資訊的 pipeline 執行。Job 使用 `deploy` stage，並在部署前核對 SHA、目標、有效請求及既有產物。部署端依 repo 與操作 ID 保存結果，重送同一請求時沿用原紀錄。
- `HUSKY_ENVIRONMENT` 應與 GitLab `environment.name` 一致。Lab 使用 DEV、QAS、REG、PROD。流水號為 project scope 下的 pipeline ID、deployment ID 與部署 job ID。
- 部署 job 在 artifacts 保留 `husky-deployment.json`，欄位為 `operation_id`、`run_id`、`candidate_sha`、`environment`、`artifact_id`、`artifact_sha256`。`artifact_id` 為 `sha256:<64 個小寫十六進位字元>`，須等於 `sha256:` 加上 `artifact_sha256`。若已指定產物，證據須符合該識別碼。Adapter 從 GitLab deployment 綁定的 `deployable.id` 取證。GitLab 應透過設定的 GitLab 位址提供該 artifact 回應。

## 驗證

| 驗收 | 操作 | 預期與實際 |
| --- | --- | --- |
| AC-04、AC-06 | 模擬 POST 回應失敗後重送及重啟 adapter | 共用 dispatch guard 保留送出紀錄。兩次呼叫僅發出一次 POST，查無外部 pipeline 時回報待核對。 |
| AC-06、AC-07 | 模擬編譯失敗、部署失敗、pipeline 成功但缺部署證據、產物環境不符、及有效部署證據 | 分別得到 `ci_failed`、`deployment_failed`、`unknown`、`unknown`、`succeeded`，僅最後一案附證據。 |
| AC-06、AC-12 | 隔離 GitLab repo `root/husky-t11-smoke` 查回 REG pipeline `1`、deployment `1`；由 adapter 另啟動 DEV 操作 `t03-adapter-1795916332224430000` | 查回 REG 證據，DEV pipeline `2` 與 deployment `2` 均核對成功。重送 DEV 操作回傳 pipeline `2`。兩筆 SHA 為 `8afb5dfef2ef1d7f3b634f8c62d202486cea0215`，產物為 `sha256:7cb24c0d52e284c2191e42cdc692a0b1f5c36f593e4ab5251d83e9962948921b`。 |

實機使用 GitLab CE、Runner 與 lab 假部署服務。持久化 dispatch guard、Runner 即時授權、固定 ref 補寫與環境佇列的整合驗收由各工作流任務接續。
