# CC10 實機驗收交接

實機入口已備妥，正式結果由 PM 以合入 CC07～CC09 及本交接的同一最終提交記錄。這次準備使用既有 `cc10-control`，其狀態檔記錄 GitLab project、pipeline、job 均為 ID 1 的成功 smoke。原本的 GitLab、PostgreSQL、假部署回環埠依序是 25491、25492、25493，以實例設定為準。

## PM 執行

在最終整合提交的 checkout 根目錄執行。需具本機 Docker socket 權限，使用 Docker Engine 28 以上、支援 `!reset` 的 Compose、Python 3.12 以上及支援 `req -addext` 的 OpenSSL。Docker 建置需已快取或可取得 Go 依賴及 Alpine `python3` 套件。請為這次驗收獨占 `cc10-control`，GitLab 會在套用 CI issuer 及回切時各重新啟動一次。

```sh
FINAL_SHA=$(git rev-parse HEAD)
python3 -B lab/lab.py --instance cc10-control qa-config
python3 -B scripts/qa/cc10.py --instance cc10-control --check
python3 -B scripts/qa/cc10.py --instance cc10-control --revision "$FINAL_SHA"
```

`qa-config` 沿用 lab 的短效佈建流程，設定同一 GitLab 實例的 webhook allowlist 與非管理員 PAT。`--check` 驗 Docker 網路、GitLab 憑證身分、PostgreSQL 與已保存的 Runner smoke 紀錄。正式入口從指定提交匯出 API、worker、Runner 設定與 CI 範本，建立新的私有 repo、鎖定的專案 Runner、專屬 PostgreSQL schema 及私有附件目錄。逾時可用 `--timeout 480` 增加。

正式入口為專用 GitLab 暫設 `ci_id_tokens_issuer_url`，經 `cc10-gitlab.test:8443` 提供 GitLab JWKS 與查證 job 的 API。Runner 採正式 CI 範本簽發的 ID token，由 `cc10-husky.test:8443` 上傳。入口憑證含兩個 DNS SAN，Go、Git 和 Runner 上傳腳本各自使用專用 CA，驗證保留完整。GitLab 原回環入口供佈建使用。驗收核對 GitLab 簽發的 CI token、HTTPS JWKS 與授權查證，GitLab 的通用 OIDC discovery 仍由原站點對外設定決定。 [GitLab CI ID token](https://docs.gitlab.com/ci/secrets/id_token_authentication/) · [GitLab Docker issuer 設定](https://docs.gitlab.com/ci/cloud_services/aws/#configure-a-non-public-gitlab-instance)

## 驗收範圍

| 項目 | 入口判定 |
| --- | --- |
| CC-AC07 | 經產品 API 儲存實體目標觸發時機、部署 job、產物路徑及成功分支。核對舊修訂的 409、run 的固定設定、GitLab pipeline 變數與候選成功 ref。 |
| CC-AC08 | 同一專用 Runner job 以 GitLab 簽發的 ID token 經 HTTPS 收件 201，再以原身分及識別重送得 200。核對清單唯一性、board／target／run／operation／pipeline／job／候選 SHA，下載內容逐位元組與同一 GitLab job 的檔案比對並重算 SHA-256。另驗匿名下載與不同目標篩選。 |
| CC-AC09 | 從實際 GitLab push、組版及 Runner 結果產生合併失敗、部署失敗及部署成功各一筆。每種事件只建立符合條件的投遞，停用端點不產生投遞。未指定核准接收端時，腳本在本次 schema 放入端點試件，worker 暫停外送，核對事件及 pending 才完成。 |
| CC-AC10 回切 | 用同版 API 停收、復收，確認 HTTPS 入口依序回 503 和 401（無效身分），原附件仍可下載。用同版 worker 重啟，核對 pending 事件／投遞 ID、嘗試數與原部署證據。結束還原專用 GitLab issuer。 |

甲、乙具名使用者、瀏覽器下載與 UI、驗收批次核准／正式發布／封存由下方同版回歸補齊。這個入口的部署服務是 lab 假部署，附件保存於私有檔案目錄，管理 API 使用 lab 臨時開發身分。企業 LDAP／AD、正式 Runner 網路、實際部署系統與正式儲存／出站環境各依平台條件補驗。CC08 大小超限、半途失敗、內容衝突、到期、跨 repo／跨工作區等案例由資料庫回歸與具名合驗留證。

## CC09 HTTPS 實際送達

完整出站合驗使用平台核准、公網 DNS 可達且具有受信任 HTTPS 憑證的隔離測試接收端。產品出站政策會拒絕私有位址。可將 [接收器](../../../lab/cc10/webhook-receiver.py) 放在該端點的 TLS 反向代理後方。用機密佈建管道在兩端放入相同的專用原始金鑰，lab 端檔名為 `~/.local/state/husky/t11/cc10-control/secrets/cc10-webhook-key`，權限 `0600`。接收器驗章、記錄事件及投遞 ID 和原始本文摘要，`retry` 首次回 503，後續回 204。其餘啟用的路徑回 204。

```sh
# 在核准的接收端主機執行，反向代理以 HTTPS 對外
python3 -B lab/cc10/webhook-receiver.py --key-file "$CC10_RECEIVER_KEY_FILE" --port 18090

# 在 cc10-control 宿主機執行，使用與上方相同的最終提交
python3 -B scripts/qa/cc10.py --instance cc10-control --revision "$FINAL_SHA" \
  --webhook-receiver "$CC10_RECEIVER_HTTPS_URL"
```

指定接收端時，使用產品 API 建立端點。腳本查詢同一投遞的嘗試紀錄，即使首次輪詢時重試已成功，也可核對首筆 503、次筆 2xx，以及其他端點各成功一次。暫停時比對 worker 停妥後的快照，復收後核對同一組 event／delivery ID。將專用接收器的 JSONL 匯出後，執行 `python3 -B scripts/qa/cc10_receipts.py evidence.jsonl receiver.jsonl`，核對雙端投遞 ID、回應順序及接收本文摘要。可直接選擇此模式執行一次，涵蓋前述實機情境。

## 同一提交的整合證據

```sh
CC10_STATE="$HOME/.local/state/husky/t11/cc10-control"
CC10_DB_PORT=$(jq -r '.ports.LAB_POSTGRES_PORT' "$CC10_STATE/settings.json")
HUSKY_TEST_DATABASE_URL="postgres://husky:$(cat "$CC10_STATE/secrets/postgres-password")@127.0.0.1:$CC10_DB_PORT/husky?sslmode=disable" \
  go test -count=1 -v ./...
npm --prefix web ci
npm --prefix web run build
npm --prefix web test
python3 -B scripts/qa/t11.py --instance cc10-control --revision "$FINAL_SHA" --with-ui
```

保留測試輸出並確認資料庫測試實際執行。具名登入使用同版 Husky HTTPS 部署和隔離 Keycloak，在準備兩位帳號及專用短效開發憑證試件後執行以下命令。桌機與窄螢幕操作、跨服務摘要、核准、發布及封存依 CC-AC01～10 保留瀏覽器與 API 證據。 [具名登入 lab](../../history/oidc-keycloak/README.md) · [T11 整合](T11.md) · [控制中心驗收條件](../../requirements/spec.md)

```sh
npm --prefix web run test:lab:login -- \
  --base-url "$HUSKY_BASE_URL" --issuer "$HUSKY_OIDC_ISSUER" \
  --edge-cert "$HUSKY_EDGE_CERT" --accounts-file "$HUSKY_ACCOUNTS_FILE" \
  --old-token-file "$CC10_PREVIOUS_DEV_TOKEN_FILE"
```

### CC10 具名登入

在同版工作樹根目錄執行隔離入口。需有本機 Docker Engine 28 以上的 Unix socket 與回環連線權限，並備妥 Go 1.25 以上、Git、Node.js 22.12 以上、npm、Python 3、支援 `req -addext` 的 OpenSSL 及 curl。Docker 需已有 `quay.io/keycloak/keycloak:26.0.8` 和 `postgres:16`，Go 建置需能取得 `go.mod` 的依賴。

```sh
TMPDIR=/private/tmp npm --userconfig=/dev/null --globalconfig=/private/tmp/husky-cc10-named-npm/global.npmrc \
  --cache /private/tmp/husky-cc10-named-npm --prefix web ci
TMPDIR=/private/tmp PLAYWRIGHT_BROWSERS_PATH=/private/tmp/husky-cc10-named-browsers \
  web/node_modules/.bin/playwright install chromium
bash lab/keycloak/verify-local.sh --cc10-named
```

已安裝 Chrome 時可省略 Playwright 瀏覽器安裝，改以 `PLAYWRIGHT_CHROMIUM_CHANNEL=chrome bash lab/keycloak/verify-local.sh --cc10-named` 執行。入口沿用 ID2 佈建，在每次執行的 `/private/tmp` 私有目錄生成兩位本機測試成員、TLS 憑證及當次機密。Docker 獨立網路、Keycloak、PostgreSQL 均屬當次驗收，所有宿主機入口使用各自動態配置的 IPv4 回環埠。 [具名登入 lab](../../history/oidc-keycloak/README.md)

入口建置並以 HTTPS 提供 `/husky/` 正式前端和 API，先確認當次測試 Token 在開發模式可用，再切換至 OIDC。`named-login.mjs` 走查 CC-AC01 的品牌登入及選單入口，以及 AUTH-01～05 的兩人登入、深連結、樣板版本操作者、CSRF、舊 Token 拒絕與登出撤銷。保留終端的版本、驗收批次及各步結果。程序結束會移除本次容器、網路和私有測試檔，返還回環埠。實機結果見本頁整合實測。

## 證據與復原

每次執行會印出證據目錄。保留 `evidence.jsonl`、建置紀錄與附件目錄，並記錄整合 SHA。`preflight_only` 為前置檢查通過，`scenario_passed` 為表列 API／Runner 情境通過，`webhook_delivered: true` 代表實際投遞及重試通過。停止程序後仍保留測試 project、schema 與 Runner 註冊資料以供追查。

腳本結束時停止本次容器與專案 Runner，再以原 Compose 設定重建同一 GitLab 服務。若硬中斷導致 issuer 回切未完成，PM 應先確認該次 CC10 程序已停止，再執行以下復原命令。保留 GitLab volumes 及原 smoke 證據。若本次專案 Runner 仍在執行，依證據中的 project ID 停止該 Runner。

```sh
python3 -B lab/lab.py --instance cc10-control up
python3 -B lab/lab.py --instance cc10-control status
python3 -B lab/lab.py --instance cc10-control qa-runner-down "$CC10_PROJECT_ID"
```

本次工作階段的 Docker socket 回傳 permission denied，`--check` 停在 Docker 查詢。實機 TLS／OIDC 收件、產品資料庫寫入、外送與回切仍由 PM 按上述命令在最終提交留證。

## 2026-12-03 整合實測

控制中心以 `7be7c09` 為原型與規格基準。PM 在 `79f746c` 執行隔離 PostgreSQL、GitLab／Runner 及正式發版走查。根路徑 Chrome 全套使用 `68773bd`，該版至 `79f746c` 的差異只有兩支實機走查腳本，兩版的正式 React、Go 與瀏覽器測試相同。

| 環境 | 命令與實際結果 |
| --- | --- |
| PostgreSQL 16 與 Go | 設定專用 `HUSKY_TEST_DATABASE_URL`，以專案工具鏈執行 `go test -p 1 -count=1 ./...`。16 個含測試的套件全數通過。 |
| 正式 React、Chrome、API 替身 | `npm run build` 後以 Vite preview 提供正式 bundle，執行完整 Playwright 共 70/70 通過。另建置 `/husky/`，登入、外殼與矩陣定向案例 21/21 通過。首次整合時舊試件仍走舊導覽，且把開發 StrictMode 已取消的請求列入完成數。正式首頁的首次聚合讀取為一次。 |
| 具名身分服務 | 以 `HUSKY_ID2_PORT=29563 bash lab/keycloak/verify-local.sh` 完成兩名測試使用者的授權碼交換、角色、精確回呼與登出、S256、未准入與停權拒絕。 |
| 真實 GitLab、Runner、API、worker | 以本頁 `cc10.py`、Python 3.13 於隔離 project 6 驗證目標設定修訂 409、CI ID token、附件首次收件與重送、同 job 的原始位元組下載。附件 ID 為 `38de89db-4106-4e73-b6f8-f03a9c02e2fa`，SHA-256 為 `6300baa478eda64d4c6b16ec3f088daeeeca44a418718c17691031544db7bb52`。實際部署失敗及組版衝突亦各建立符合條件的投遞。回切後核對附件、部署與待投遞 ID。 |
| 正式發布與封存 | 在同一專用 lab 執行 T11 的 `--with-ui` 情境。GitLab 專案 3、4、5 涵蓋跨 repo 摘要、SIT 衝突與工作區隔離。專案 3 以 UAT 的同一產物部署 PROD，pipeline 12、job 12、封存 ID `c77c0e48-8f32-4795-b454-fcf2cfa82f5d`。核對封存後刪除來源分支與固定 ref 異動仍能查回原快照。瀏覽器搭配真實 API 完成走查。 |

本機輸出為 `/private/tmp/husky-cc10-final-go.log`、`/private/tmp/husky-cc10-production-tests.log`、`/private/tmp/husky-cc10-subpath-tests.log`、`/private/tmp/husky-cc10-final-runner.log` 與 `/private/tmp/husky-cc10-release-live.log`。兩份實機日誌首行記錄各自的證據目錄。

CC09 的實機投遞驗到 outbox。外部接收端的簽章、503 後重試與最終送達，仍需依本頁提供可驗章的 HTTPS 接收端完成。企業 LDAP／AD 仍待企業環境實測。

具名瀏覽器端到端以正式前端、Husky HTTPS、PostgreSQL 與隔離 Keycloak 執行。使用 Chrome 執行 `bash lab/keycloak/verify-local.sh --cc10-named`，批次 `id5-qa-8c842fe9-4f40-4beb-add1-406caf872309` 通過 AUTH-01～05。兩位使用者從首頁及深連結登入，各自建立工作區、編輯樣板與核對版本操作者。另驗證 CSRF 拒絕、跨區錯配、過期版本與登出後舊 Cookie 失效。走查已改用標題的完整名稱核對長字串。執行紀錄位於 `/private/tmp/husky-cc10-named-live3.log`。

Herdr 執行者最後調整啟動順序，並增加切換前工作區清單應為空陣列的檢查。PM 以同一具名驗收命令重跑通過，批次 `id5-qa-c15085a4-7034-4f8e-969f-2ac801cec509`。紀錄位於 `/private/tmp/husky-cc10-named-final.log`。

### Webhook 投遞與收據整合

CC10-A（Herdr t1bj）完成接收端嘗試序號、驗章後的本文一致性與重送檢查。接收器從同一程序匯出整批 JSONL。CC10-B（Herdr t1bk）以持久化嘗試紀錄核對 503、最終送達與停收快照。兩項皆對應 CC-AC09、CC-AC10。PM 整合雙端收據比對，並修正正式 worker 在 HTTP transport 未傳入期限時，多個核准 DNS 位址未能分配連線時間的問題。

本波在專用 PostgreSQL 執行 `go test -p 1 -count=1 ./...`，16 個含測試的套件通過。本波 Python 定向測試 12 項通過。本機回環 HTTP 以簽章發送試件走過四個啟用路徑，核對實際 503、204 和接收器 JSONL。此紀錄屬本機整合，平台核准 HTTPS 接收端的實際送達仍待驗。

### 本機隔離 HTTPS 與資料庫重試

在 `dc735dc` 以專用 PostgreSQL schema、正式 worker 與本機 TLS 接收器完成批次 `115916121377`。測試專用連線指向回環位址，保留 TLS 主機名、信任鏈與 HMAC 核對。三種事件各送達一次，停用端點沒有建立投遞。重試端點首次回 503，等候資料庫排定的一分鐘退避後，由新 worker 接續同一事件及投遞並收到 204。雙端收據核對通過。平台對外 DNS、出站路由及正式接收端仍須依實際部署核對。
