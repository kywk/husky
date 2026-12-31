# T11 整合驗收

[English](README.md) | 繁體中文

依 [lab 維運手冊](../../lab/README.zh-TW.md) 啟動 GitLab、Runner 與 PostgreSQL。先執行 `lab/lab.py smoke` 和 `lab/lab.py qa-config`，讓 `~/.local/state/husky/t11/qa/` 有 `smoke.json` 與 `qa.json`。驗收腳本使用 Python 3.12 以上和本機 Docker Engine 28 以上。

```sh
python3 -B scripts/qa/t11.py --check
python3 -B scripts/qa/t11.py --revision HEAD
```

`--check` 核對 lab PAT 的身分、專屬 Docker 網路、PostgreSQL 連線及專案 Runner 的 smoke 紀錄。預設驗證目前 checkout 的 HEAD。腳本將 `--revision` 解析成固定 commit，再從該提交建置 API 與 worker、取用 Runner CI 樣板。每個非同步驗收點預設等待 240 秒，可用 `--timeout` 調整。

每次建立三個全新的 `husky-qa/husky-t11-*` 私有專案、各自的 Runner，以及一個 `t11_*` PostgreSQL schema。API 使用本次專用的回環埠，GitLab 與 Runner 經 lab 內網的 `husky-api:8080` 呼叫它。程序以 lab 憑證參照取得所需密值，新專案的憑證也只在程序及專用容器內使用。腳本結束時停止本次的 API、worker、專案 Runner 與回環網路。專案、schema 和 Runner 的註冊設定保留供追查。

## 情境與證據

1. 用產品 API 建立工作區與看板，透過專用 GitLab 專案的 push webhook 建卡。核對事件重送、預設與自訂分支規則，以及 local 沒有組版和 pipeline。
2. 主 repo 從 local 走 DEV、SIT、UAT。驗證 DEV 卡更新、舊修訂版衝突、移出後的空列表重建、同欄排序及上游 SHA 的繼承。以 GitLab pipeline、deployment、Runner job 和實際產物檔核對候選 SHA、digest 及固定 ref。
3. 其他 repo 各提供 DEV 成功與 SIT 衝突，核對同一工單在三個 repo 的摘要、組版明細連結及另一工作區的空結果。
4. 核准 UAT 候選，以同一 SHA 與產物快轉 main 並由 Runner 部署 PROD。刪除本次測試工單分支並改寫該專案的固定 ref 後，比對封存快照與工單摘要，也核對 PostgreSQL 保存的封存。

每次執行會印出工作樹外的證據目錄。`evidence.jsonl` 記錄固定 commit、識別碼、SHA、產物與各驗收點結果。`scenario_passed` 表示上述產品 API 情境完成。部署由真實 GitLab Runner 呼叫 lab 的假部署服務。重啟、部署失敗、狀態待核對、權限邊界與發版漂移採同一產品版本的模組測試或受控情境驗證。完整範圍見 [T11 交接](../../docs/tracking/handoff/T11.md)。

最終走查可加 `--with-ui`。腳本使用同一提交的 `web/` 建置，啟動 Vite 與 Playwright，再以真實 API 核對 UAT、三服務摘要、SIT 衝突、封存和工作區切換。走查結果與截圖存入同一證據目錄。沿用系統 Chrome 時設定 `PLAYWRIGHT_CHROMIUM_CHANNEL=chrome`，使用 Playwright Chromium 時先安裝對應的瀏覽器。Node 版本依 `web/package.json`。

## DL5 多部署線實機驗收

使用 Python 3.12 以上，以及能連到 lab Docker socket、127.0.0.1 GitLab 並讀寫 lab 狀態目錄的宿主機帳號。DL5 沿用隔離的 GitLab 與 PostgreSQL，使用獨立的 `husky-lines-qa` namespace、Runner、`dl5_*` schema、`husky-lines-api:8080` webhook 與 Runner 核對路由。`husky-lines-deploy:8090` 保存這次的假部署收據。

首次佈建執行 `qa-lines-config`。此命令需要能對隔離 GitLab 容器執行 `gitlab-rails runner` 的 Docker 權限，會準備專用的短效 PAT、`qa-lines.json` 及 webhook allowlist 項目。已有 DL5 設定且 PAT 仍有效時，從 `--check` 開始。前置檢查會核對 Docker 網路、GitLab 身分與 PostgreSQL 連線。

```sh
docker info --format '{{.ServerVersion}}'
python3 -B lab/lab.py --instance qa qa-lines-config
python3 -B scripts/qa/dl5.py --instance qa --check
```

合併部署線設定、執行引擎與 QA 後，從該版 checkout 將 `FINAL_SHA` 設為完整 40 碼整合提交，在該 SHA 執行一次實機驗收。腳本從該提交建置 API、worker 並取用 Runner fixtures。非同步驗收點預設等候 240 秒，可用 `--timeout` 調整。

```sh
PLAYWRIGHT_CHROMIUM_CHANNEL=chrome python3 -B scripts/qa/dl5.py --instance qa --revision "$FINAL_SHA" --with-ui
```

| 驗收 | 操作與預期結果 |
| --- | --- |
| DL-02、DL-03 | 建立正式與內測線，由真實 GitLab push webhook 將工單送入共用 local。一次指派到兩條線的 DEV，保留同一來源卡及兩筆指派。 |
| DL-04 | 兩條線共用 `dl5/dev-shared`。比對 GitLab 的 pipeline 建立時間與前一個 job 完成時間，並核對共享目標的現行版本所屬線別。 |
| DL-05 | 把相同候選派送至 `dl5/uat-public` 與 `dl5/uat-internal`。Runner 下載原始 job 的產物，逐位元組及 SHA-256 核對，內測刻意在核對後失敗。透過產品 API 單獨重試內測，正式 UAT 保持原部署操作，且重送 fanout 沿用既有 run。 |
| DL-09 自訂成功分支 | `dl5/uat-internal` 首次失敗後，GitLab 查詢 `deploy/qa-canary` 回傳 404。重試成功後，該分支指向候選 SHA。 |

腳本會列出證據目錄，`evidence.jsonl` 保存 SHA、目標、pipeline、Runner job、操作 ID、產物摘要與驗收結果。`deployments/` 保存成功操作的假部署收據。完整情境會產生五筆 GitLab pipeline，結尾為 `scenario_passed`。憑證由 lab 的私有檔案、容器環境或測試專案的遮罩變數提供。

雙 repo 樣板情境使用兩個專用 GitLab 專案與 Runner。兩個 repo 套用同一份 Staging 樣板，第二個 repo 覆寫環境與成功分支。腳本比對各自的 GitLab deployment、候選 SHA 與實際分支，並再次讀取兩個 repo 的設定。

```sh
python3 -B scripts/qa/dl5.py --instance qa --revision "$FINAL_SHA" --template-pair
```

結束時回收本次 API、worker、假部署容器、Runner 與回環網路。專用 GitLab project、Runner 註冊資料及 PostgreSQL schema 保留供追查。如需手動停止該次 Runner，使用證據中的 DL5 專案 ID。獨立實例的操作見 [lab 維運手冊](../../lab/README.zh-TW.md#dl5-獨立驗收路由)。

```sh
python3 -B lab/lab.py --instance qa qa-lines-runner-down "$DL5_PROJECT_ID"
```

## CC10 控制中心實機驗收

從最終整合提交的 checkout 使用 `cc10-control` 專用 lab。驗收入口沿用 T11 專案 Runner、GitLab 入站和 DL5 的部署線組版查詢。 [CC10 命令、證據及回切](../../docs/tracking/handoff/CC10-live.md)

## HA 雙副本驗收

在 `~/workspace/tests/husky/<任務>/` 準備隔離快取與拋棄式 PostgreSQL 17，注入 `HUSKY_TEST_DATABASE_URL`。腳本建置同一提交的 API 與 `scripts/qa/hadb`，以隨機 `ha_*` schema 啟動兩組獨立 API 程序（各自的埠與私有目錄），再跑 `TestHA*` 同程序雙副本案例。

```sh
python3 -B scripts/qa/ha.py --evidence ~/workspace/tests/husky/HA01/evidence
python3 -B scripts/qa/ha.py --evidence ~/workspace/tests/husky/HA10/evidence --strict
```

`report.json` 逐案列 PASS、GAP、FAIL 或 NOT_RUN 及負責批次，`timeline.jsonl` 記錄程序啟停，`go-test.jsonl` 保存 Go 原始事件。預設模式只有 FAIL 會使退出碼非 0；`--strict` 連 GAP 也失敗。結束時停止本次程序並刪除 schema，`--keep` 保留 schema 供追查。案例與缺口對照見 [HA01 紀錄](../../docs/tracking/devlog/HA01.md)。
