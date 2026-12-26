# Husky 專案規範

使用繁體中文與台灣用語，沿用[產品用語](PRODUCT.md)。本機專用的實驗腳本、設定與部署資訊只放在 `local/`，不得提交。

- 領取工作時，從[分工表](docs/tracking/tasks.md)選相依已解除的項目，按[實作計畫](docs/tracking/implementation-plan.md)確認範圍。
- 產品行為與驗收以[規格](docs/requirements/spec.md)為準。介面依[設計規範](DESIGN.md)實作於 `web/`，使用正式 API。修改 UI 前先讀 DESIGN.md 的版本聯動與產品特例，依「設計驗證取樣」執行回歸。
- 串接看[API 契約](docs/api/README.md)，變更模組或部署流程看[架構](docs/architecture/overview.md)。
- 依[驗收原則](.agent-rules/verification.md)交接。使用者流程改動時同步更新[操作指南](docs/guides/user-guide.md)。
