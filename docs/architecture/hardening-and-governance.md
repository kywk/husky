# 上線強化與發版治理架構

本文定義 HD 期的系統機制。行為與驗收見[產品規格](../requirements/spec.md#上線強化與發版治理規格)，端點、欄位與設定值見[治理契約](../api/governance.md)，分批與相依見[實作計畫](../tracking/implementation-plan.md#上線強化與發版治理實作計畫)。

## 1. 信任邊界

操作者可以填寫 GitLab 網址與憑證參照。可讀取哪些伺服器機密、可連到哪些主機，改由維運端決定。

```mermaid
flowchart LR
    Op["維運端：啟動設定"] -->|可引用的參照名稱、可連線的主機| Guard["出站防護（internal/secrets）"]
    User["登入成員"] -->|網址與參照名稱| API
    API -->|寫入時檢查| Guard
    Worker -->|使用時再檢查| Guard
    Guard -->|通過才解析機密並連線| GitLab
```

| 規則 | 說明 |
| --- | --- |
| 寫入與使用都檢查 | 寫入時拒絕新設定；使用時擋下升級前已存在、未列入白名單的資料列。 |
| 預設拒絕 | 白名單未設定時，`env:` 參照與 GitLab 連線一律拒絕。以檢查指令列出升級需要填入的值。 |
| 保留名稱 | Husky 自身的資料庫、加密金鑰、管理 token 與 Runner token 對照永遠不可引用，列入白名單也拒絕。 |
| 單一入口 | API、worker、Git executor 與專案目錄共用同一個解析與主機檢查函式。 |

## 2. 登入與瀏覽器防護

- 登入嘗試改存於加密並驗章的短效 cookie（state、nonce、PKCE verifier、返回路徑、到期時間），伺服器不再保存待完成清單。金鑰由 OIDC client secret 衍生。授權碼的單次使用由身分提供者保證，回呼後立即清除 cookie。
- OIDC 模式須指定准入角色，或明確宣告開放所有通過驗證的帳號。
- 安全標頭由 API 共用 middleware 設定，涵蓋 API 回應與內建靜態網頁。
- 過期與已撤銷超過保留期的工作階段由 worker 分批刪除。署名資料在 `users`，不受影響。

## 3. 交付與可觀測性

```mermaid
flowchart LR
    Src["原始碼"] --> GL["內部 GitLab CI（主要）"]
    Src --> GH["GitHub Actions（開源使用範例）"]
    GL --> Script["scripts/ci/*.sh（兩邊共用）"]
    GH --> Script
    Script --> Test["Go + PostgreSQL、前端型別與建置、Playwright"]
    Test --> Image["單一映像檔：api、worker、husky-session、husky-config"]
    Image --> Compose["deploy/compose.yaml：postgres、api、worker"]
```

- 檢查步驟寫在 `scripts/ci/`，兩份 CI 定義只負責準備環境與呼叫腳本。內部主機名稱、registry 位址與憑證一律來自 CI 變數，倉庫內只放佔位值。
- API 與 worker 各自提供獨立的管理埠（`/metrics`、`/healthz`）。worker 健康狀態依各背景迴圈最近一次完成時間判定。
- 是否在 API 行程內執行 worker 由 `HUSKY_EMBEDDED_WORKER` 決定，與靜態網頁目錄脫鉤。

## 4. Git 物件快取

保留「每次操作使用獨立暫存 repo」的隔離方式，只改變物件來源。

```mermaid
flowchart LR
    Remote["GitLab repo"] -->|增量 fetch，持 repo 檔案鎖| Mirror["每個 repo 一份 bare 快取"]
    Mirror -->|objects/info/alternates| Work["單次操作的暫存 repo"]
    Work -->|只傳缺少的物件並推送| Remote
```

- 快取以平台實例與專案 ID 命名，不含路徑名稱，改名不受影響。
- 憑證只透過行程環境傳入，不寫入快取的設定檔。
- 快取關閉自動 GC。每個 repo 有兩把檔案鎖：使用鎖（操作中共享，整理與刪除時獨占）與 fetch 鎖（同一時間只有一個增量 fetch）。
- worker 啟動時及之後每 24 小時整理閒置的快取。整理中的 repo 不讓操作等待，該次改用不借用快取的暫存 repo。
- 使用快取的操作失敗時，以不借用快取的暫存 repo 重做一次；重做成功即判定快取有問題並刪除，下次操作重建。推送結果不明時不重做。
- 快取內有、但遠端任何分支都不包含的 commit，一律改向遠端取得，結果與未啟用快取相同。
- 未設定 `HUSKY_GIT_CACHE_DIR` 時維持現行行為，作為回切手段。
- 合併、ref 更新與 SHA 判定規則不變。

## 5. 發版治理

### 5.1 單一檢查點

建立發版工作的交易（持看板列鎖）依序檢查。任一項不通過即回 409 與原因碼，不建立工作。

```mermaid
flowchart TD
    A["POST publish"] --> B{"看板有進行中的發版或退版？"}
    B -->|有| X1["release_publishing / rollback_in_progress"]
    B -->|無| C{"在凍結期內？"}
    C -->|是，且非 hotfix 覆寫| X2["release_frozen"]
    C --> D{"有退版保留？"}
    D -->|有，未確認| X3["rollback_acknowledgement_required"]
    D --> E{"核准晚於退版保留？"}
    E -->|否| X4["approval_predates_rollback"]
    E --> F{"需要第二人？核准者與發版者不同？"}
    F -->|相同| X5["second_approver_required"]
    F --> G["既有候選、設定與證據檢查"]
    G --> H["寫入發版工作與稽核事件（同一交易）"]
```

- 生效的政策、凍結覆寫理由與退版確認隨候選快照固定，封存後可查。
- 續作既有工作不受凍結期限制，讓已快轉 main 的批次能收尾；雙人規則在續作時仍檢查。
- `HUSKY_REQUIRE_SECOND_APPROVER=true` 讓全部看板強制雙人規則，看板開關無法關閉。具名成員皆可改看板設定，要求不可自行解除時使用此部署層開關。

### 5.2 稽核事件

`governance_events` 只新增、不更新。與業務異動寫在同一交易。涵蓋核准、發版要求與續作、放棄正式部署、退版、政策與凍結期異動、批次優先權、GitLab 連線設定。內容不含 token、密鑰或參照解析後的值。

## 6. 放棄正式部署

每個看板同時只能有一個未結案的發版工作。main 已快轉而正式部署持續失敗時，需要一條結案路徑，讓 hotfix 或退版得以進行。

| 項目 | 規則 |
| --- | --- |
| 可放棄的狀態 | `main_applied` 且等待人工續作（沒有進行中的派送，目標席位已釋放）。 |
| 結果 | 工作進入 `abandoned`。不建立封存，release 列表與卡片保留。 |
| 後續 | main 已含該批內容。列表需重新組版、部署 UAT 並核准，才能再次發版。 |
| 限制 | 部署結果未知時不可放棄，須先核對（沿用 RR-02）。 |

`abandoned` 需同步更新 phase 的資料庫限制、單一未結案索引，以及所有以 phase 判斷「發版中」的查詢。

## 7. 退版

只重新部署先前已成功上線的產物，不改 main。

```mermaid
stateDiagram-v2
    [*] --> queued: 選定封存版本並填寫原因
    queued --> preparing: 建立 preview/production/rollback-id
    preparing --> deploying: 取得正式目標席位並派送
    deploying --> succeeded: 環境、SHA、產物核對相符
    deploying --> failed: CI 失敗或部署失敗
    deploying --> deploying: 結果未知，持續核對
    failed --> preparing: 人工重試（新的 operation ID）
    succeeded --> [*]
```

### 7.1 與現有部署紀錄的接點

| 接點 | 作法 |
| --- | --- |
| 派送 | 以 `publication=true` 寫入 `orchestration_dispatches`，`run_id` 指向封存版本的 run，明確指定正式目標。沿用派送認領、Runner 驗證與目標席位。 |
| 嘗試紀錄 | 每次嘗試（含 pending、未知、失敗）寫入 `orchestration_deployments`。總覽的失敗紀錄不依賴發版工作的 JSON。 |
| 現行版本 | 成功證據的部署時間較新，現有讀模型即把舊版本列為正式環境現行版本，工單內容隨之回到該版本。 |
| 通知 | 沿用 `deploy_succeeded`、`deploy_failed`，payload 增加 `intent: "rollback"`。 |
| 固定分支 | 舊 SHA 仍在 main 歷史中。完成後清除暫存 ref。 |

### 7.2 可選版本與限制

- 同一看板、同一正式目標、有成功正式部署證據、且與現行版本不同的封存。沒有正式部署目標的看板不提供退版。
- 產物須仍存在於產物庫；pipeline 使用**該舊 commit 內的 CI 設定**。兩者在 [HD00](../tracking/handoff/HD00.md) 先行確認。
- Husky 不處理服務自身的資料庫遷移。確認畫面要求操作者勾選已評估資料相容性。
- 退版不受凍結期與雙人規則限制，以免延誤復原；改以必填原因、稽核事件與通知追溯。

### 7.3 退版保留

退版成功，或部署失敗而環境可能已變動時，看板進入「正式環境落後 main」保留狀態。CI 在派送前就失敗則不建立保留。

- 保留期間發版需附上保留 ID 與處理說明（本批如何修正問題）。
- 保留前的核准失效，須重新核准。
- 後續一次正式部署成功後解除。
- 操作者也可在 GitLab revert main；main 變動會走既有的重新組版流程。

## 8. Hotfix 插隊

Release 批次可標為 hotfix。只影響排隊順序，組版、UAT、核准、發版規則與一般批次相同。

- 同一實體目標的佇列排序改為 `eligible, priority, ready_at, first_changed_at`，傳統與配置部署線的認領查詢使用相同順序。
- 不中斷已派送中的部署。
- UAT 切到 hotfix 候選後，SIT、DEV 依既有繼承規則重建；原批次的 UAT 紀錄保留。hotfix 發版推進 main 後，其他批次依既有規則重新驗收。
- 凍結期內只有 hotfix 批次可覆寫，需填理由並強制雙人。

## 9. 效能

| 項目 | 作法 | 判定 |
| --- | --- | --- |
| 發版併發 | 多個 release worker 迴圈共用現有 `SKIP LOCKED` 認領；單步逾時與租約可設定，租約長於逾時。 | 一個看板的長步驟不延後其他看板。 |
| 傳輸 | JSON 與靜態資源壓縮；雜湊檔名資源長快取，`index.html` 不快取。看板讀取支援 ETag。 | 內容未變時回 304。ETag 只省傳輸，不降資料庫負載。 |
| 總覽查詢 | 先以固定資料量量測，超標才增加投影表。 | 見 HD-AC12。 |
| 即時推送 | 本期不做。量測後若輪詢仍是瓶頸再評估 SSE。 | — |

## 10. 協作補強

- **相依服務提示**：release 頁列出本批主單在其他可見服務的最高已確認環境。只提示，不阻擋。
- **聊天通知**：外送端點增加 `format`（`husky`、`slack`、`teams`）。聊天平台的網址本身即機密，改以檔案參照讀取，API 不回傳網址。出站主機白名單、重試與投遞紀錄沿用。
- **契約一致性**：Go 測試輸出各回應的樣本 JSON，前端型別檢查以 `satisfies` 驗證。不引入程式碼產生器。
