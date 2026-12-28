# Husky 協作規則

使用繁體中文與台灣用語，沿用[產品用語](PRODUCT.md)。本機專用腳本、設定與部署資訊只放在 `local/`，不得提交。

1. 依[分工表](docs/tracking/tasks.md)確認相依與狀態，從 [SPEC.md](SPEC.md) 找出受影響的驗收條件。修改位置見[修改入口](.agent-rules/project-structure.md)。
2. 改介面前先讀 [DESIGN.md](DESIGN.md) 的版本聯動、可存取名稱與產品特例。流程變動同步更新[操作指南](docs/guides/user-guide.md)。
3. 改服務邊界先查[架構](docs/architecture/overview.md)，串接或更換 provider 時驗證[契約](docs/api/README.md)。API 回應欄位變更須[更新契約樣本](docs/guides/development.md#ci-檢查)。
4. Migration 只能新增檔案並往前套用，已提交的檔案不改。說明舊版程式能否與新結構並存。
5. 依[開發指南](docs/guides/development.md)與[驗收原則](.agent-rules/verification.md)回歸。交接列出任務編號、狀態、證據與未驗項目。
