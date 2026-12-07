# HD 整合交接

狀態：HD01～HD19 已併入 `develop`，本機整合驗證通過。已部署至 lab-masa（見下表）；Runner 派送、組版與發版流程尚未實機驗收。

## 整合驗證結果

| 項目 | 結果 |
| --- | --- |
| `scripts/ci/go.sh`（PostgreSQL 17） | gofmt、vet 通過；測試通過 425、略過 5（皆為預期） |
| `go test -race`（release、orchestration、gitexec、metrics、webhooks、server） | 通過 |
| `scripts/ci/web.sh` | 型別檢查與建置通過 |
| Playwright（系統 Chrome） | 根路徑 87 項通過；支援子路徑的 7 個 spec 共 34 項通過 |
| 資料庫升級 | `develop` 起始版本建立的空資料庫由新版套用 0027～0033，啟動正常 |
| `deploy/compose.yaml` | 最終映像啟動，postgres、api、worker 皆 healthy，首頁 200 |

## lab-masa 部署（2026-12-08）

| 項目 | 結果 |
| --- | --- |
| 版本 | `c425a47`，單一 `husky-api` 容器內嵌 worker |
| 資料庫 | 保留資料原地升級 0026 → 0033，工作區與看板筆數不變 |
| 健康狀態 | 容器 healthy、10 個背景迴圈正常、無 GitLab 或迴圈錯誤 |
| GitLab | 切換後巡檢成功，專案清單可讀取 |
| 瀏覽器 | 具名登入與主要頁面唯讀走查，無 CSP 或腳本錯誤；登出未驗 |
| 部署調整 | 啟用 Git 物件快取（尚無組版，目錄仍空）；反向代理移除 Husky 的 HSTS 標頭，避免影響同主機名的其他服務；退版維持關閉 |

## 升級前必做（不相容變更）

1. 設定 `HUSKY_GITLAB_ALLOWED_HOSTS` 與 `HUSKY_ALLOWED_SECRET_REFS`，未設定時一律拒絕。以 `husky-config check` 核對現有資料（[HD01](HD01.md)）。
2. OIDC 模式設定 `HUSKY_OIDC_REQUIRED_ROLE`，或明確設 `HUSKY_OIDC_ALLOW_ANY_USER=true`，否則啟動失敗（[HD02](HD02.md)）。
3. 明確設定 `HUSKY_EMBEDDED_WORKER`（[HD06](HD06.md)）。
4. `HUSKY_ROLLBACK_ENABLED` 維持 `false`，直到 [HD00](HD00.md) 平台條件確認完畢。

HD01 部署前不推送到公開倉庫。

## 未驗

- 真實 GitLab、Runner：退版派送舊 commit、Hotfix 接續、發版併發與超過 45 秒的 Git 步驟、Git 快取在大型 repo 的耗時。
- 真實 Keycloak 雙帳號走查、HTTPS 反向代理、`scripts/qa` 實機腳本。
- CI 平台（內部 GitLab、GitHub Actions）實跑與映像推送。
- Slack／Teams 實際收訊。
- 帶有實際資料的資料庫升級、實際規模與併發下的效能。
- GitLab 契約 fixtures 為手寫，未經實機錄製。

## 待產品確認

| 事項 | 目前作法 |
| --- | --- |
| 結果未知的退版沒有人工放棄路徑 | 持續核對並擋住發版（與 RR-02 一致） |
| 退版保留的單位 | 看板＋正式目標 |
| 正式版本無法確認時可否退版 | 可選最後成功的版本 |
| 聊天網址參照目錄為全部署共用 | 知道名稱的看板管理員可發到該頻道，讀不到網址 |
| `gitlab.*` 稽核事件的可見範圍 | 只回給看板管理者 |

各任務的細節取捨見同目錄 `HDxx.md`。
