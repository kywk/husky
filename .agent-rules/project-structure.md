# 目錄結構

[專案主規範](../AGENTS.md)

產品程式與文件配置如下。

```text
./
├── .agent-rules/
│   ├── project-structure.md  # 目錄結構
│   ├── tech-stack.md  # 技術堆疊
│   ├── tracking.md  # 任務與交接
│   └── verification.md  # 驗收原則
├── cmd/                # API、worker 與維運指令進入點
├── internal/           # 領域契約、資料層、GitLab、排程與正式發版
├── deploy/             # 映像、Compose、環境範本與部署手冊
├── web/                # React 看板與瀏覽器測試
├── lab/                # 本機 GitLab、專案 Runner 與 PostgreSQL
│   └── ui-options/      # 控制中心可操作設計稿，以示範資料運作
├── scripts/ci/         # GitLab CI 與 GitHub Actions 共用的檢查與映像腳本
├── scripts/qa/         # 固定 commit 的整合驗收與畫面走查
├── docs/
│   ├── adr/           # 架構決策紀錄
│   ├── api/           # REST 與 JSON 範例
│   ├── architecture/  # 系統邊界與流程圖
│   ├── guides/  # 操作與異常處理指南
│   ├── history/       # 已結案的歷史文件
│   ├── requirements/  # 需求與驗收條件
│   └── tracking/  # 計畫、工作與交接
│       ├── devlog/  # 開發與驗證紀錄
│       └── handoff/  # 交接與接續事項
└── AGENTS.md  # Husky 專案協作入口
```
