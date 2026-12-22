# HA｜服務切換與單台 Runner 執行流程

[產品規格](../requirements/service-ha.md) · [協定與故障處理](../api/service-ha.md) · [決策](../adr/0002-service-ha.md) · [分批計畫](../tracking/implementation-plan.md#ha-實作計畫)

## 責任邊界

下圖為目標拓撲。A、B 各代表可獨立停止的服務副本。共用依賴由 Infrastructure 提供。現有單機 Compose 的具名 volume 無法證明跨主機共享。

```mermaid
flowchart TB
  GL[GitLab] -->|Webhook| HTTP[服務入口]
  UI[瀏覽器] --> HTTP
  subgraph services[Husky 服務]
    API[API A / B]
    W[一般 Worker A / B]
    P[外掛 Worker A / B]
  end
  HTTP --> API
  API <--> DB[(共用 PostgreSQL)]
  W <--> DB
  W -->|同步| GL
  P -->|唯讀核對| GL
  P <--> DB
  API <--> FS[(共享一般產物目錄)]
  W <--> FS
  R1[Runner 1] -->|主動請領與回報| MTLS[mTLS 機器入口]
  R2[Runner 2] --> MTLS
  MTLS --> P
  R1 --> D1[主機 1 Docker 與私有暫存]
  R2 --> D2[主機 2 Docker 與私有暫存]
  P -->|核准的外送代理| OUT[外部接收端]
```

一般 Worker 同步既有資料。外掛 Worker 獨立觀察可信證據，服務切換無須轉交記憶體狀態。Runner 沿用單一邏輯網址，由支援端到端 mTLS 的入口導向任一健康副本。各副本使用相同信任清單與政策，服務端自行驗證機器憑證。Runner 不連資料庫。

## 正常路徑與切換

```mermaid
sequenceDiagram
  participant G as GitLab
  participant A as API A
  participant D as PostgreSQL
  participant W as 一般 Worker
  participant P as 外掛 Worker A
  participant R as Runner 1
  participant Q as 外掛 Worker B
  participant B as API B
  G->>A: 有效 Webhook
  A->>D: 提交去重收件
  D-->>A: 已持久化
  A-->>G: 204
  W->>D: 消費收件與同步
  P->>G: 補查來源及完成證據
  P->>D: 核對歸屬並原子建立事件與計畫
  R->>P: claim
  P->>D: 鎖定工作並增加代次
  P-->>R: 整份計畫與租約
  R->>P: started
  P->>D: 提交 running
  P-->>R: 確認開始
  R->>R: 同機執行第一組
  Note over P,R: A 離線，保留原租約安全期限
  R->>Q: 同一身分與代次 heartbeat
  Q->>D: 驗證並續租
  Q-->>R: 新期限
  R->>R: 同機執行下一組
  R->>Q: complete
  Q->>D: 提交結果及輸出
  B->>D: 依看板權限查詢 runId
  D-->>B: 結果與可用操作
```

收件和唯讀觀察可以先後顛倒。收件成功只代表入口已處理，外掛仍需等到來源可唯一核對。網路切換期間不啟動新步驟或外送，續租成功後才繼續。詳見[驗收矩陣](../requirements/service-ha.md#testing-decisions)。

## 失聯與人工處置

```mermaid
stateDiagram-v2
  [*] --> queued
  queued --> preparing: 取得新代次
  preparing --> queued: 前兩次到期
  preparing --> failed: 第三次到期或確定失敗
  queued --> canceled: 取消
  preparing --> canceled: 取消
  preparing --> running: 提交開始
  running --> running: 有效續租
  running --> succeeded: 完成
  running --> failed: 確定失敗
  running --> timed_out: 確定逾時
  running --> unknown: 租約到期或取消
  unknown --> succeeded: 人工確認附證據
  unknown --> canceled: 具名放棄
```

圖只呈現單次執行的主要路徑。開始已提交但確認遺失也走 running 規則。合格的 failed 或 timed_out 由人員建立新執行，原紀錄不倒退。斷線前可能已有外部動作，核對收據後才能處置。
