# GitLab 契約 fixtures

[English](README.md) | 繁體中文

依 GitLab REST API v4 與 Webhook 文件的回應形狀手寫，**未經實機錄製**。內容皆為虛構值，主機固定使用 `gitlab.example`。

取得可用的 GitLab 實例後，以錄製結果逐檔替換；提交前移除主機名稱、使用者資料與權杖。保留欄位名稱與巢狀結構，識別值改回 `contract_test.go` 使用的值。

`deployment_evidence.json` 是 CI 工作輸出的 `husky-deployment.json`，格式由 Husky 定義。
