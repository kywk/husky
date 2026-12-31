# RF｜模組責任與驗證流程

[架構總覽](overview.md) · [驗收規格](../requirements/refactoring.md) · [分批計畫](../tracking/implementation-plan.md#rf-實作計畫)

## 執行邊界

保留現有程序與資料來源。下圖只列本期會碰到的路徑。API 與一般 worker 由 `internal/application` 分別註冊路由和工作，外掛 worker 與 Runner 有各自入口。

```mermaid
flowchart LR
    UI["React 看板"] -->|HTTP| API["cmd/api"]
    API -->|登入| LDAP["server · LDAP"]
    API -->|工作區、看板與外掛| DB[("PostgreSQL")]
    W["cmd/worker"] <-->|組版、派送紀錄| DB
    W -->|部署| GL["GitLab"]
    P["cmd/plugin-worker"] <-->|事件與租約| DB
    P -->|讀取指定版本| GL
    R["cmd/plugin-runner"] <-->|領取與回報| P
    R -->|隔離步驟| D["Docker"]
```

原部署與核准不等待外掛結果。沿用 [PL 契約](../api/plugin-pipelines.md)與[既有 API](../api/README.zh-TW.md)。本期無新增服務、端點、資料表或 migration。

## 切割設計

以現有入口鎖定特徵。先抽出不需網路與資料庫的判斷，僅在既有外部介接處使用替身。下表為預計切割順序，保留原呼叫端。

| 項目與入口 | 可抽出的計算或階段 | 留在原入口的責任 |
| --- | --- | --- |
| R1 [schema](../../internal/plugins/schema.go) | YAML 解碼、欄位與上限、輸入輸出、參數、命令及完成條件 | 按原順序填預設值並回傳既有錯誤。多個 map 欄位同時錯誤時，測試不假設遍歷順序。 |
| R2 [NewLDAPClient](../../internal/server/ldap_config.go) | URL 與埠正規化、DN 和篩選器檢查、TLS 設定 | 先套預設值，再依原順序驗證與讀檔。維持用戶端建構及錯誤語意。 |
| R3 [BoardWorkspace](../../web/src/BoardPage.tsx) | 原位判斷、插入位置、移卡請求，接著分離拖曳及寫入 hooks | 頁面持有工作區與看板選擇。LOCAL 同時核對看板及部署線修訂。保留 query key、取消與焦點恢復。 |
| R4 [scope.compile](../../internal/plugins/flows.go) | 來源、步驟、有效值與連接埠繫結 | scope 保留交易與時間點查詢。沿用 seen，整組完成才將 next 併入 before，維持原物件的寫入時機。 |
| R5 [api.route](../../internal/plugins/http.go) | 輸入解碼、重送查詢、狀態選擇、錯誤映射 | 同一交易、鎖順序與授權。保留映像上傳分支、請求摘要、回應與稽核。 |
| R6 [Docker.execute](../../internal/pluginrunner/docker.go) | 輸入準備、命令呼叫、結束狀態解析 | 同一處管理取消、移除、留額釋放與目錄清理。移除未確認時保留資源並回報 unknown。 |
| R7 [SaveWorkspaceGitLab](../../internal/store/workspace_gitlab.go) | 站台與群組正規化、憑證輸入判斷 | 保留工作區鎖、讀取現值、修訂檢查、保留舊憑證條件與原子寫入。替身無法證明交易回滾。 |

## R5 寫入時序

以下從完成輸入解碼後開始，示範帶鍵 POST。寫入鎖先於授權，重送仍須通過當下授權。查詢鍵包括工作區、操作者、HTTP 方法與轉義後路徑、冪等鍵。摘要比對沿用原序列化方式。

```mermaid
sequenceDiagram
    participant C as 呼叫端
    participant H as api.route
    participant T as PostgreSQL 交易
    C->>H: POST 與冪等鍵
    H->>T: 開始交易、鎖工作區、授權
    alt 拒絕
        H->>T: 回滾
        H-->>C: 既有拒絕回應
    else 准入
        H->>T: 查詢鍵與摘要
        alt 同鍵同內容
            T-->>H: 原狀態與回應
            H->>T: 結束交易，不再執行動作
        else 同鍵異內容
            H->>T: 回滾並回傳衝突
        else 首次請求
            H->>T: 業務寫入、重送紀錄、稽核
            H->>T: 成功提交，失敗回滾
        end
        H-->>C: 依交易結果回應
    end
```

## 每一小步的驗證流程

```mermaid
flowchart TD
    A["固定來源、測資與預期行為"] --> B{"基線通過？"}
    B -->|否| C["記錄失敗並隔離原因"]
    C --> A
    B -->|是| D["補特徵測試，確認可偵測差異"]
    D --> E["一次抽取一段，保留原入口"]
    E --> F{"測試、格式與差異比對通過？"}
    F -->|否| G["撤回本步，保留測試"]
    G --> D
    F -->|是| H["獨立提交，更新分工與證據"]
```

比較時固定時鐘與合成 ID。JSON 比對欄位存在性、型別、陣列順序、零值及 null。對動態值驗證格式及跨請求關聯。外部行為以呼叫紀錄、資料庫前後狀態及真實環境驗收互相核對。
