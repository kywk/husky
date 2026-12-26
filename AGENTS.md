# Husky 協作規則

使用繁體中文與台灣用語，沿用[產品用語](PRODUCT.md)。本機專用腳本、設定與部署資訊只放在 `local/`，不得提交。

1. 依[分工表](docs/tracking/tasks.md)確認相依與狀態，按[實作計畫](docs/tracking/implementation-plan.md)界定範圍。從 [SPEC.md](SPEC.md) 找出受影響的驗收條件。
2. 改介面前先讀 [DESIGN.md](DESIGN.md) 的版本聯動與產品特例。在 `web/` 串正式 API，流程變動同步更新[操作指南](docs/guides/user-guide.md)。改服務邊界先查[架構](docs/architecture/overview.md)，串接或更換 provider 時驗證[契約](docs/api/README.md)。
3. 依[開發指南](docs/guides/development.md)與[驗收原則](.agent-rules/verification.md)回歸，介面另跑設計驗證取樣。交接列出任務編號、狀態、證據與未驗項目。
