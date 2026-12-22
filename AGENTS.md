# Husky 專案規範

本地實驗環境的測試與部署腳本、設定及相關資訊一律放在 `local/` 資料夾內，不得提交至 Git。

使用繁體中文與台灣用語。一張主工單是一個業務專案。跨服務工單沿用相同主單號，工作區界定團隊的資料範圍。撰寫需求、規格與交接時沿用 [PRODUCT.md](PRODUCT.md) 的用語。

開工時從[分工任務](docs/tracking/tasks.md)選取相依已解除的項目，依[實作計畫](docs/tracking/implementation-plan.md)確認責任邊界，再按任務載入文件。

| 任務 | 讀取依據 |
| --- | --- |
| 判定產品行為與驗收條件 | [產品規格](docs/requirements/spec.md) |
| 實作頁面、拖卡、導覽或設定表單 | [設計規範](DESIGN.md)與[可操作原型](lab/ui-options/index.html)。正式介接落在 `web/`，以 API 回應取代示範資料。 |
| 接現有 API 或新增控制中心能力 | [既有 API](docs/api/README.md)、[控制中心對接](docs/api/control-center.md)。先辨識資料來源、資源範圍及現有寫入流程。 |
| 變更模組邊界、平台或部署證據 | [架構圖](docs/architecture/overview.md)、[技術堆疊](.agent-rules/tech-stack.md)、[目錄結構](.agent-rules/project-structure.md) |
| 驗收及交接 | [驗收原則](.agent-rules/verification.md)、[追蹤規則](.agent-rules/tracking.md)。正式使用者流程變更時同步更新[操作指南](docs/guides/user-guide.md)。 |
