# Husky 架構

每個 repo 對應一個看板。PostgreSQL 保存看板意圖、組版快照及部署紀錄；確認環境版本時，以指定 pipeline 的部署結果與產物識別碼為依據。行為與介面分別定義於 [產品規格](../requirements/spec.md) 與 [實作計畫](../tracking/implementation-plan.md)。

## 元件與資料流

```mermaid
flowchart LR
    UI["React 看板與工單摘要"] --> API["Go API"]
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
    Runner --> Env["DEV / QAS / REG"]
```

API 負責 workspace 與 repo 的查詢範圍，worker 依已保存的工作執行。Git 平台與 CI 的外部操作集中於整合邊界，日後可替換 adapter；一般成員的 repo 可見性由身分與授權介面判定。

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

同列表預設在最後異動後 10 秒釋出工作，從第一筆起最多收集 60 秒。不同 release 各自排隊使用同一個 REG。外部結果未明時持續核對既有工作，尚待同步的固定分支可獨立補寫。

## 候選版本的繼承關係

```mermaid
flowchart TD
    Base["本次快照的 main SHA"] --> Rel["依序合入選定 release 的卡片"]
    Rel -->|成功部署| R["REG 已確認候選 SHA"]
    Base --> Q["先合上游，再合 qas 卡片"]
    R --> Q
    Q -->|成功部署| QS["QAS 已確認候選 SHA"]
    Base --> V["先合上游，再合 dev 卡片"]
    QS --> V
    V -->|成功部署| DS["DEV 已確認候選 SHA"]
    R -->|記錄候選與產物| Approval["UAT 確認"]
    Approval -->|main 基底與列表內容核對通過| Main["main 快轉至已驗證候選"]
    Main -->|要求的正式步驟完成| Archive["封存快照"]
```

REG 顯示最後成功部署的 release 與確切候選。部署中另列進行中的版本，環境狀態不明時暫停繼承。首次啟用且已確認上游從未部署時可單用 main 組版。local 保存卡片與分支資訊，移入有部署目標的列表時才進入組版流程。
