![哈士奇與工單看板，下方是建置、測試與部署步驟](docs/assets/brand/hero.png)

# Husky

[English](README.md) | 繁體中文

Husky 是自架 GitLab 的微服務部署與發版控制台。它顯示各環境實際包含哪些工單，並把 UAT 驗收過的版本送上正式環境。

[試用線上展示](https://kywk.github.io/husky/demo/)，使用合成資料，不需要帳號。

## 為什麼需要 Husky

一張工單橫跨多個 repo 時，很難只靠分支與 pipeline 看出 DEV、SIT、UAT 現在跑的是什麼，也難以確認正式環境拿到的就是驗收過的版本。

Husky 適合每張工單各開一條分支、共用測試環境，且各服務獨立發版的團隊。

## 如何解決

```mermaid
flowchart LR
  A[推送工單分支] --> B[在服務看板安排]
  B --> C[依卡片順序組版]
  C --> D[GitLab CI 部署]
  D --> E[Husky 核對證據]
  E --> F[在 UAT 核准]
  F --> G[發版並封存]
```

- **用卡片安排。** 拖動卡片表示希望部署的內容，部署經核對後，環境版本才會改變。
- **提早發現衝突。** Husky 在獨立分支依序合併工單，遇到第一個衝突就停下，不會部署。
- **一次看完所有服務。** 同一頁顯示一張工單在各服務的位置。
- **發布驗收過的版本。** 正式環境使用核准的 commit 與產物，並提供雙人核准、發版凍結期與退版。

服務的建置與部署仍由 GitLab CI 執行。Husky 決定要組哪些內容、觸發流程並核對結果。

## 快速開始

在自己的電腦執行展示版，需要 Git 與 Node.js 22.22 以上：

```bash
git clone https://github.com/kywk/husky.git
cd husky/web
npm ci
npm run dev:demo
```

開啟終端機顯示的網址並選「開發」，環境部署總覽會列出範例服務與各環境的工單。展示版不會執行部署，重新整理頁面會還原變更。

要搭配自己的 GitLab 使用，需準備 Docker Compose、PostgreSQL 與企業 LDAP 或 AD，請依[部署手冊](deploy/README.zh-TW.md)安裝。

## 文件

- [操作指南](docs/guides/user-guide.md)：接入 GitLab、移卡、發版與疑難排解
- [部署手冊](deploy/README.zh-TW.md)：安裝、設定、備份與升級
- [系統架構](docs/architecture/overview.md)與 [API](docs/api/README.zh-TW.md)
- [開發指南](docs/guides/development.md)：從原始碼執行與測試
- [全部文件](docs/README.zh-TW.md)

## 專案狀態

Husky 仍在起步階段，介面與資料模型可能變動。部分實機驗收尚未完成，正式使用前請先查看[部署放行條件](docs/tracking/deploy-readiness.md)。工作區外掛與高可用為選配，預設關閉。

## 參與

問題與建議請提到 [GitHub Issues](https://github.com/kywk/husky/issues)。修改程式前請先讀[開發指南](docs/guides/development.md)與[協作規則](AGENTS.md)。

## 授權

[Apache License 2.0](LICENSE)，另見 [NOTICE](NOTICE)。
