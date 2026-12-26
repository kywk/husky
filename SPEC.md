# Husky 重製與驗收入口

以[產品規格](docs/requirements/spec.md)的端到端情境與各節驗收條件判定行為，以 [DESIGN.md](DESIGN.md) 判定畫面與互動。實作順序可依下表重建。保留既有 URL、資料識別與錯誤語意，歷史交接與原型僅作參考。

| 階段 | 重建結果 | 可比對的依據 |
| --- | --- | --- |
| 身分與工作區 | 登入後回原頁，切區重查權限，清除前一區的資料 | [工作階段](docs/api/session.md)、[工單與 LDAP](docs/api/ticket-ux-ldap.md) |
| 服務與規劃 | 接入 repo，分支產生來源卡，多線指派與批次可獨立排序 | [部署線](docs/api/deployment-lines.md)、[系統邊界](docs/architecture/overview.md) |
| 組版與發版 | 以固定快照執行，核對候選與產物，經核准發版，結果未知時先核對 | [部署執行](docs/api/deployment-line-runtime.md)、[發版](docs/api/releases.md)、[治理](docs/architecture/hardening-and-governance.md) |
| 讀取與追溯 | 從兩張矩陣追到同一張卡、版本與封存，驗證換版、切區與分頁 | [對接契約](docs/api/control-center.md)、[多工作區測資與預期結果](docs/api/control-center-cc01.json) |

先驗證預設單機流程。啟用[外掛](docs/requirements/plugin-pipelines.md)或[高可用](docs/requirements/service-ha.md)時，另跑各專題驗收。依[驗收原則](.agent-rules/verification.md)區分瀏覽器模擬、資料庫整合和實機證據。
