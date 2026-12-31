# Husky 協作規則

使用繁體中文與台灣用語，沿用[產品用語](PRODUCT.md)。本機專用腳本、設定與部署資訊只放在 `local/`，不得提交。

> **共用設計以 [DogStack](https://github.com/kywk/DogStack) 為準。** 任何介面、版型或樣式工作開始前，必須先讀 DogStack 的 [DESIGN.md](https://github.com/kywk/DogStack/blob/main/DESIGN.md)（本機位於 `~/workspace/DogStack`）。嚴格共用層與本檔衝突時，以 DogStack 為準。本專案的 `web/src/dogstack.css` 由 DogStack 同步，禁止直接修改；共用元件的異動先改 DogStack，再同步回來。主色由本專案的 `--color-brand-*` 覆寫。

1. 依[分工表](docs/tracking/tasks.md)確認相依與狀態，從 [SPEC.md](SPEC.md) 找出受影響的驗收條件。修改位置見[修改入口](.agent-rules/project-structure.md)。
2. 改介面前先讀 DogStack 的 DESIGN.md，再讀本專案 [DESIGN.md](DESIGN.md) 的版本聯動、可存取名稱與產品特例。流程變動同步更新[操作指南](docs/guides/user-guide.md)。
3. 改服務邊界先查[架構](docs/architecture/overview.md)，串接或更換 provider 時驗證[契約](docs/api/README.zh-TW.md)。API 回應欄位變更須[更新契約樣本](docs/guides/development.md#ci-檢查)。
4. Migration 只能新增檔案並往前套用，已提交的檔案不改。說明舊版程式能否與新結構並存。
5. 語言包、後端代碼與文件語言依 DogStack 的 [ARCHITECTURE.md](https://github.com/kywk/DogStack/blob/main/ARCHITECTURE.md)。介面文字只放語言包，後端送往介面的固定句須附代碼，做法見[開發指南](docs/guides/development.md#語言包與後端代碼)。
6. `README.md` 用英文，旁邊附 `README.zh-TW.md`。重要文件的英文版放 `docs/en/`，中英同一次更新，清單見[文件索引](docs/README.zh-TW.md)。登入頁插畫與 README 的 HERO 使用同一張圖，登入頁左側固定淺底。
7. 依[開發指南](docs/guides/development.md)與[驗收原則](.agent-rules/verification.md)回歸。交接列出任務編號、狀態、證據與未驗項目。
