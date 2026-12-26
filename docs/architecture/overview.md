# Husky 架構

每個 repo 對應一個看板。PostgreSQL 保存看板意圖、組版快照及部署紀錄；確認環境版本時，以指定 pipeline 的部署結果與產物識別碼為依據。行為見[產品規格](../requirements/spec.md)，介面見 [API 契約](../api/README.md)。

- 核心流程見[部署線](deployment-lines.md)、[發版治理](hardening-and-governance.md)與[工單及登入](ticket-ux-ldap.md)。
- 選配功能見[外掛執行](plugin-pipelines.md)與[高可用及故障復原](service-ha.md)。
- 修改模組前參考[模組責任](refactoring.md)、[技術堆疊](../../.agent-rules/tech-stack.md)與[目錄結構](../../.agent-rules/project-structure.md)。

## 元件與資料流

```mermaid
flowchart LR
    UI["React 看板與工單摘要"] --> API["Go API"]
    UI -->|"帳密登入 (HTTPS)"| API
    API -->|"LDAPS / StartTLS 查詢與 Bind"| LDAP["企業 LDAP / AD"]
    LAB["自架 GitLab"] -->|Webhook| API
    API --> Policy["身分與授權"]
    API -->|交易寫入看板與待辦| DB[("PostgreSQL")]
    DB -->|工作與快照| Worker["Go worker"]
    Worker -->|步驟與部署證據| DB
    Worker --> Git["隔離 Git checkout"]
    Git -->|預覽與固定分支| LAB
    Worker --> Adapter["GitLab adapter"]
    Adapter -->|分支巡檢與 pipeline 核對| LAB
    LAB --> Runner["GitLab Runner"]
    Runner --> Env["DEV / SIT / UAT"]
```

API 負責 workspace 與 repo 的查詢範圍，worker 依已保存的工作執行。Git 平台與 CI 的外部操作集中於整合邊界，日後可替換 adapter；具名登入以 issuer 與 subject 綁定 Husky 使用者，由 Go API 管理可撤銷的瀏覽器工作階段。現行授權政策讓每位獲准成員管理全部 workspace 與 repo，使用者操作保留個人署名。授權介面可替換為限制型政策。[工作階段契約](../api/session.md)

## 控制中心改版的對接邊界（規劃）

| 流程 | 沿用的責任 | 本波擴充 |
| --- | --- | --- |
| 首頁與主單矩陣 | React 路由與查詢快取承載導覽；API 依 workspace 限定 board、target 與部署證據。 | 提供工作區範圍的彙整讀取。以主單號串聯不同 repo 的卡片；由可證實的版本內容計算總數、預覽與進度。 |
| 看板與發版 | 看板命令、部署線指派、worker 組版、Runner 核對、核准及封存沿用現有流程。 | 新外殼依原型呈現部署階段與實體目標。所有異動走既有命令及修訂檢查，UI 分別更新規劃位置與執行結果。 |
| 工單協作 | Husky session 提供留言者身分，run 保存組版衝突。 | 留言歸屬服務卡片，GitLab adapter 依 repo 與目標分支取得 MR。單一來源故障時其他區塊仍可用。 |
| CI 產物 | Runner 與指定 repo、run、候選及環境的核對提供歸屬依據。 | 增加檔案收件、索引與經授權的下載。歷史部署即使只有產物識別碼也能讀取。 |
| 環境通知 | worker 確認組版或部署結果；既有 GitLab 入站 webhook 繼續處理 Git 事件。 | 環境可設定多個外送端點。記錄確定事件後獨立投遞，各端點分別重試與追蹤，避免通知失敗重跑部署。 |

對接狀態、欄位與相容條件見[控制中心對接](../api/control-center.md)，執行順序與驗證證據見[實作計畫](../tracking/implementation-plan.md)。

## 從異動到部署結果

```mermaid
sequenceDiagram
    participant A as 看板 API
    participant D as PostgreSQL
    participant W as Worker
    participant G as Git 與 GitLab CI
    A->>D: 同一交易儲存異動與待辦
    W->>D: 到期且上游就緒時領取並固定快照
    W->>G: 從 main SHA 建預覽分支，依序合併
    alt 發生衝突
        W->>D: 保存成功步驟、阻塞步驟及未處理卡片
    else 合併完成
        W->>D: 核對修訂版並取得環境部署席位
        W->>G: 以有效候選 SHA 與操作 ID 執行 CI/CD
        W->>G: 核對部署結果、產物及環境
        alt 成功
            W->>D: 記錄此次成功部署
            W->>G: 更新 husky 固定分支
            W->>D: 同步後喚醒下游
        else 失敗或結果未明
            W->>D: 登錄失敗或待核對，保留最近成功紀錄
        end
    end
```

同列表預設在最後異動後 10 秒釋出工作，從第一筆起最多收集 60 秒。不同 release 各自排隊使用同一個 UAT。外部結果未明時持續核對既有工作，尚待同步的固定分支可獨立補寫。

## 候選版本的繼承關係

```mermaid
flowchart TD
    Base["本次快照的 main SHA"] --> Rel["依序合入選定 release 的卡片"]
    Rel -->|成功部署| R["UAT 已確認候選 SHA"]
    Base --> Q["先合上游，再合 sit 卡片"]
    R --> Q
    Q -->|成功部署| QS["SIT 已確認候選 SHA"]
    Base --> V["先合上游，再合 dev 卡片"]
    QS --> V
    V -->|成功部署| DS["DEV 已確認候選 SHA"]
    R -->|記錄候選與產物| Approval["UAT 確認"]
    Approval -->|main 基底與列表內容核對通過| Main["main 快轉至已驗證候選"]
    Main -->|要求的正式步驟完成| Archive["封存快照"]
```

UAT 顯示最後成功部署的 release 與確切候選。部署中另列進行中的版本，環境狀態不明時暫停繼承。首次啟用且已確認上游從未部署時可單用 main 組版。local 保存卡片與分支資訊，移入有部署目標的列表時才進入組版流程。

## 部署線與實體環境

```mermaid
flowchart LR
    Card["來源卡 · repo 與分支"] --> P["正式線指派"]
    Card --> I["內測線指派"]
    P --> PS["正式線階段與卡片順序"]
    I --> IS["內測線階段與卡片順序"]
    PS --> PR["組版快照"]
    IS --> IR["組版快照"]
    PR --> U["共用 UAT 佇列與現行版本"]
    IR --> U
    PR --> A["獨立部署槽 A"]
    PR --> B["獨立部署槽 B"]
    U --> Proof["部署結果 · 候選 SHA 與產物"]
    A --> Proof
    B --> Proof
    Proof --> Summary["Workspace 工單摘要"]
```

兩條線可以選擇同一個實體 UAT，部署成果由該目標的佇列依序確認。兩個獨立的部署槽則可同時保留不同版本。由已確認候選晉級至多個目標時，各次部署都要能核對原來的 SHA 與產物。配置範例見[部署線架構](deployment-lines.md)。

## 發版復原與查詢責任

GitLab adapter 判讀平台是否受理請求，部署 guard 保存派送事實，正式發版 worker 依持久化結果決定等待、續作或封存。查詢端由已授權的看板範圍產生工單摘要與封存讀模型。瀏覽器依路由訂閱需要的資料。[狀態轉移與查詢設計](recovery-and-reads.md)

## 工單增強、介面精進與企業 LDAP

TW 期的企業 LDAP 雙階段驗證流程、工作區主單中繼資料、孤兒卡封存、單號回溯重算與未知退版放棄狀態機詳見[工單增強與企業 LDAP 架構](ticket-ux-ldap.md)。
