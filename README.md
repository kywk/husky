# Husky

Husky 是自架 GitLab 的微服務部署控制台。每個 workspace 可管理多個服務，每個服務透過一張看板安排工單分支。測試人員可以查到 REG 現行候選、實際部署的 SHA，以及擋住下一次部署的卡片。

| 使用情境 | 文件 |
| --- | --- |
| 接入 repo、移卡、測試與發版 | [操作指南](docs/guides/user-guide.md) |
| 查閱環境繼承、UAT 與封存規則 | [產品規格與驗收條件](docs/requirements/spec.md) |
| 了解 API、worker、GitLab 與 PostgreSQL 的關係 | [架構圖](docs/architecture/overview.md)、[實作計畫](docs/tracking/implementation-plan.md) |
| 串接前後端 | [API 契約與 JSON 範例](docs/api/README.md) |
| 參與開發 | [專案協作規範](AGENTS.md)、[分工計畫](docs/tracking/tasks.md) |
