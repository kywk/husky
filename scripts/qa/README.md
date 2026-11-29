# T11 整合驗收

由 t124 的 [lab](../../lab/README.md) 啟動 GitLab、Runner 與 PostgreSQL。先執行 `lab/lab.py smoke` 和 `lab/lab.py qa-config`，讓 `~/.local/state/husky/t11/qa/` 有 `smoke.json` 與 `qa.json`。驗收腳本使用 Python 3.12 以上和本機 Docker Engine 28 以上。

```sh
python3 -B scripts/qa/t11.py --check
python3 -B scripts/qa/t11.py --revision feature/husky-v1
```

`--check` 核對 lab PAT 的身分、專屬 Docker 網路、PostgreSQL 連線及 t124 的 Runner smoke 紀錄。完整情境在 feature 合入後執行。腳本將 `--revision` 解析成固定 commit，再從該提交建置 API 與 worker、取用 Runner CI 樣板。每個非同步驗收點預設等待 240 秒，可用 `--timeout` 調整。

每次建立三個全新的 `husky-qa/husky-t11-*` 私有專案、各自的 Runner，以及一個 `t11_*` PostgreSQL schema。API 使用本次專用的回環埠，GitLab 與 Runner 經 lab 內網的 `husky-api:8080` 呼叫它。程序以 lab 憑證參照取得所需密值，新專案的憑證也只在程序及專用容器內使用。腳本結束時停止本次的 API、worker、專案 Runner 與回環網路。專案、schema 和 Runner 的註冊設定保留供追查。

## 情境與證據

1. 用產品 API 建立工作區與看板，透過專用 GitLab 專案的 push webhook 建卡。核對事件重送、預設與自訂分支規則，以及 local 沒有組版和 pipeline。
2. 主 repo 從 local 走 DEV、QAS、REG。驗證 DEV 卡更新、舊修訂版衝突、移出後的空列表重建、同欄排序及上游 SHA 的繼承。以 GitLab pipeline、deployment、Runner job 和實際產物檔核對候選 SHA、digest 及固定 ref。
3. 其他 repo 各提供 DEV 成功與 QAS 衝突，核對同一工單在三個 repo 的摘要、組版明細連結及另一工作區的空結果。
4. 核准 REG 候選，以同一 SHA 與產物快轉 main 並由 Runner 部署 PROD。刪除本次測試工單分支並改寫該專案的固定 ref 後，比對封存快照與工單摘要，也核對 PostgreSQL 保存的封存。

每次執行會印出工作樹外的證據目錄。`evidence.jsonl` 記錄固定 commit、識別碼、SHA、產物與各驗收點結果。`scenario_passed` 表示上述產品 API 情境完成。部署由真實 GitLab Runner 呼叫 lab 的假部署服務。重啟、部署失敗、狀態待核對、權限邊界與發版漂移採同一產品版本的模組測試或受控情境驗證。完整範圍見 [T11 交接](../../docs/tracking/handoff/T11.md)。

最終走查可加 `--with-ui`。腳本使用同一提交的 `web/` 建置，啟動 Vite 與 Playwright，再以真實 API 核對 REG、三服務摘要、QAS 衝突、封存和工作區切換。走查結果與截圖存入同一證據目錄。沿用系統 Chrome 時設定 `PLAYWRIGHT_CHROMIUM_CHANNEL=chrome`，使用 Playwright Chromium 時先安裝對應的瀏覽器。Node 版本依 `web/package.json`。
