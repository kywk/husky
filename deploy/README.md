# 部署、備份、升級與回切

以 Docker Compose 在單一主機部署 PostgreSQL、API（含網頁）與 worker，選配外掛 worker；外掛 Runner 部署在另一台專用主機，見 [Runner 主機部署](runner/README.md)。下列指令都在 `deploy/` 執行。啟動變數的意義見[治理契約](../docs/api/governance.md#啟動設定)與[操作指南](../docs/guides/user-guide.md)。

| 檔案 | 內容 |
| --- | --- |
| `Dockerfile` | 預設目標為服務映像：非 root（UID 10001），含 `git`、`husky-api`、`husky-worker`、`husky-plugin-worker`、`husky-session`、`husky-config`。`--target runner` 產生外掛 Runner 映像。 |
| `compose.yaml` | `postgres`、`api`、`worker`；`--profile plugins` 另啟 `plugin-worker`。資料在 `postgres` 與 `artifacts` 兩個 volume。 |
| `runner/` | 外掛 Runner 主機的 Compose、環境範本與手冊。 |
| `.env`（自 `.env.example`） | 映像版本、資料庫密碼、對外位址。 |
| `husky.env`（自 `husky.env.example`） | API 與 worker 的啟動設定與機密。 |
| `secrets/` | 掛載到容器 `/etc/husky/`（唯讀）：LDAP Bind 密碼、CA、Webhook 簽章金鑰、外掛機器入口憑證（`secrets/plugins/`）。 |

`.env`、`husky.env`、`secrets/` 與 `backups/` 已排除版本控制，請限制主機上的讀取權限。

## 單機手動發布入口

在本目錄使用 Python 3.9 以上及支援 `config --format json`、`up --wait --wait-timeout` 的 Docker Compose。適用預設專案 `husky`、三服務、LDAP 與可拉取的版本化映像。先確認 Docker context、專案名稱、既有 volume 和目標主機，禁止與其他同名實例混用。自建本機映像、外掛、HA、其他專案名稱或覆寫檔請走下方各自流程。

1. 全新安裝先做下節步驟 1～3。使用範本欄位，兩份環境檔設 0600，資料庫密碼至少 16 個英數字元，建議用 `openssl rand -hex 32`。既有資料庫不可只改環境檔。映像優先固定 digest，移除範例位址與佔位值。具名 Bind 的密碼檔直接放入 `secrets/`。勿將機密放進命令列。
2. 執行 `python3 release.py check`（省略參數相同）。僅在記憶體解析 Compose，檢查檔案權限、服務組合、版本格式、LDAP 基本條件及白名單參照是否有值。忽略呼叫端的 `HUSKY_*`、`COMPOSE_*`，只用指定的 Compose 檔及兩份環境檔，請避免引用外部變數。預檢不拉映像、不連資料庫或 LDAP，也無法證明憑證、UID 權限或備份有效。
3. 升級先完成[升級](#升級)步驟 1～4，隔離流量、排空工作，依[備份](#備份)停寫並備份，略過重新啟動。確認可還原後才繼續。操作期間保持設定不變。
4. 人工執行 `python3 release.py apply` 取代手動啟動。再次預檢後拉取 API 與 worker、啟動整組服務，等待健康最多 180 秒，再從容器內探測兩個角色的 `/readyz`。啟動會自動套用 migration，worker 可立即派送。失敗回傳非零，可能已有部分更新，不自動回切。
5. 以 `python3 release.py health` 重查設定與就緒狀態。另執行 `docker compose ps`、`docker compose exec -T api husky-config check`，從代理入口測試登入、拒絕未授權帳號及下載既有產物，再恢復流量。診斷時在受控終端查看 `docker compose logs --tail 60 api worker`，勿分享原始紀錄或完整 Compose 設定。

若更新失敗，維持入口隔離並停止派送，核對實際 migration 與在途 pipeline。依[回切](#回切)判斷相容性。相容時切回原映像及相容設定，重跑 `apply` 與步驟 5。不相容時保留現場，先在隔離環境用舊版與同批資料庫、產物和金鑰演練[還原](#還原)，確認可接受的資料損失及外部狀態後再切換。禁止用 `down -v` 回切。

本機 CI 在倉庫根目錄執行 `python3 -B scripts/ci/test_release.py -v`。使用合成設定與真正的 Compose 解析器，攔截拉取、啟動和容器內命令。GitLab 的 `deploy-check` 只跑此測試。

## 全新安裝

1. 取得映像。使用 CI 發布的版本，或在倉庫根目錄自行建置：`docker build -f deploy/Dockerfile -t husky:local .`。
2. 建立設定檔並改掉所有佔位值。

   ```sh
   cp .env.example .env
   cp husky.env.example husky.env
   mkdir -p secrets backups
   chmod 600 .env husky.env
   ```

3. 依下方「企業 LDAP／AD」設定目錄連線、群組與服務帳號，確認 UID 10001 可讀取密碼檔。
4. 啟動並確認三個服務為 `healthy`。API 與 worker 啟動時自動套用 migration。

   ```sh
   docker compose up -d
   docker compose ps
   docker compose exec api husky-config check
   curl -fsS http://127.0.0.1:8080/healthz
   ```

5. 設定 TLS 反向代理，轉送到 `127.0.0.1:8080`。[LDAP 具名登入](../docs/guides/user-guide.md#部署企業-ldap-具名登入)要求 `HUSKY_PUBLIC_BASE_URL` 為 HTTPS。

### 企業 LDAP／AD

在 `husky.env` 設定以下項目，完整欄位見[企業 LDAP 環境變數](../docs/api/session.md#企業-ldap-環境變數)。

- 設定 `HUSKY_AUTH_MODE=ldap`，將 `HUSKY_PUBLIC_BASE_URL` 設為瀏覽器實際使用的 HTTPS 網址，含部署子路徑。
- `HUSKY_LDAP_URL` 使用 `ldaps://directory.example:636`，或使用 `ldap://directory.example:389` 並設定 `HUSKY_LDAP_STARTTLS=true`。主機名稱須符合憑證。企業 CA 的 PEM 檔放在 `secrets/ldap-ca.pem`，設定 `HUSKY_LDAP_CA_FILE=/etc/husky/ldap-ca.pem`。
- 以 `HUSKY_LDAP_BASE_DN` 限定使用者搜尋範圍。OpenLDAP 預設以 uid 查詢並使用 entryUUID。AD 可設 `HUSKY_LDAP_USER_FILTER='(&(objectClass=user)(!(objectClass=computer))(sAMAccountName=%s))'` 與 `HUSKY_LDAP_USER_ID_ATTR=objectGUID`。
- 設定 `HUSKY_LDAP_REQUIRED_GROUP_DN` 限制登入群組。沒有 memberOf 時，依範例一併設定 `HUSKY_LDAP_GROUP_BASE_DN` 和 `HUSKY_LDAP_GROUP_FILTER`。只有明確允許所有驗證成功的帳號登入時，才移除群組限制並設 `HUSKY_LDAP_ALLOW_ANY_USER=true`。
- 以 `HUSKY_LDAP_BIND_DN` 指定僅能查詢必要使用者、屬性與群組的服務帳號。將非空白密碼存入 `secrets/ldap-bind-password`，設定 `HUSKY_LDAP_BIND_PASSWORD_FILE=/etc/husky/ldap-bind-password`。若目錄允許匿名查詢，可同時移除兩項。

Linux 主機建議執行下列指令。檢查工具只接受權限為 0400 或 0600 的一般密碼檔，父目錄也須允許 UID 10001 通行。

```sh
sudo chown 10001 secrets/ldap-bind-password
sudo chmod 400 secrets/ldap-bind-password
```

`husky-config check` 先檢查 LDAP 設定、TLS 握手與已設定的服務帳號 Bind，再核對資料庫白名單。它不會輸出密碼。上線前另以允許與拒絕的帳號驗證實際搜尋、驗密與群組判斷。

### 本機 OpenLDAP 檢查

在獨立的測試用 `deploy/` 目錄完成安裝步驟 1、2，僅使用測試設定。範本以[OpenLDAP 測試映像](https://github.com/osixia/docker-openldap/blob/v1.5.0/README.md)的管理帳號驗證 Bind，未建立使用者與群組。目錄只在 Compose 內網提供服務。下例需要 Linux、OpenSSL 1.1.1 以上與 Docker Compose。

```sh
(
  set -e
  umask 077
  mkdir -p backups/ldap-lab/certs
  openssl rand -hex 24 > secrets/lab-password
  openssl rand -hex 24 > backups/ldap-lab/config-password
  openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj /CN=openldap \
    -addext subjectAltName=DNS:openldap \
    -keyout backups/ldap-lab/certs/ldap.key -out backups/ldap-lab/certs/ldap.crt
  cp backups/ldap-lab/certs/ldap.crt backups/ldap-lab/certs/ca.crt
  cp backups/ldap-lab/certs/ca.crt secrets/lab-ca.pem
  sudo chown 10001 secrets/lab-password secrets/lab-ca.pem
  sudo chmod 400 secrets/lab-password secrets/lab-ca.pem
)
lab_compose() { docker compose -p husky-ldap -f compose.yaml -f compose.ldap.example.yaml "$@"; }
lab_compose up -d --wait openldap api  # API 啟動時套用資料庫 migration
# 等待目錄初始化完成後執行，預期顯示「LDAP 檢查通過」與白名單結果。
lab_compose exec api husky-config check
# 僅在要清除本次測試資料時執行。
# lab_compose down -v
```

### 網路與路徑

- API 預設只開在主機的 `127.0.0.1:8080`。代理在另一台主機時以 `HUSKY_HTTP_BIND` 指定內網位址。
- 管理埠 `9090` 不對主機開放，指標收集器需加入同一個 Compose 網路。
- 使用 CI 產物上傳時，代理的請求大小上限要大於 `HUSKY_ARTIFACT_MAX_BYTES`。
- 部署於子路徑（例如 `/husky/`）須另建映像：`docker build -f deploy/Dockerfile --build-arg HUSKY_WEB_BASE=/husky/ -t husky:local .`，代理轉送時移除 `/husky` 前綴。

## 備份

資料庫與產物要在同一個停機時段備份，才能對得起來。

```sh
stamp=$(date +%Y%m%d-%H%M%S)
docker compose stop api worker  # 啟用外掛時一併停止 plugin-worker
docker compose exec -T postgres pg_dump -U husky -d husky -Fc > "backups/husky-$stamp.dump"
docker compose run --rm --no-deps -T api tar -C /var/lib/husky/artifacts -czf - . > "backups/artifacts-$stamp.tgz"
docker compose start api worker
```

另外保存 `.env`、`husky.env` 與 `secrets/`。遺失 `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY` 時，資料庫內儲存的 GitLab Token 無法解密，需逐一重填。此金鑰與資料庫備份分開保管。

### 還原

還原會覆蓋現有資料。

```sh
docker compose stop api worker
docker compose exec -T postgres dropdb -U husky --force husky
docker compose exec -T postgres createdb -U husky husky
docker compose exec -T postgres pg_restore -U husky -d husky --exit-on-error < backups/husky-時間.dump
docker compose run --rm --no-deps -T api sh -c 'find /var/lib/husky/artifacts -mindepth 1 -delete && tar -C /var/lib/husky/artifacts -xzf -' < backups/artifacts-時間.tgz
docker compose up -d
```

備份之後發生的部署、核准與發版不在還原的資料裡，但 GitLab 上的 pipeline 與 main 已經變動。若備份後有部署活動，啟動 worker 前先停用自動部署的來源並與 GitLab 核對，避免依舊狀態重複派送。

## 升級

**migration 只能往前套用，沒有降版腳本。** 升級前一定要備份。

1. 讀該版本的發版說明，補上新的必填變數。
2. 記下目前的 `HUSKY_IMAGE` 與已套用的 migration：

   ```sh
   docker compose exec -T postgres psql -U husky -d husky -Atc 'SELECT name FROM schema_migrations ORDER BY name'
   ```

3. 把 `.env` 的 `HUSKY_IMAGE` 改為新版本，執行 `docker compose pull api worker`（本機建置的映像略過）。
4. 以新版映像檢查 LDAP 連線與服務帳號 Bind，並確認白名單是否涵蓋資料庫中的引用。有缺漏時補齊 `husky.env` 再繼續。

   ```sh
   docker compose run --rm api husky-config check
   ```

5. 停止舊版、依[備份](#備份)步驟備份（略過最後的 `start`），再啟動新版：

   ```sh
   docker compose up -d
   docker compose ps
   ```

### 自早期版本升級的必填設定

| 設定 | 未設定時 |
| --- | --- |
| `HUSKY_GITLAB_ALLOWED_HOSTS` | 拒絕所有 GitLab 連線，同步、組版與部署停止。 |
| `HUSKY_ALLOWED_SECRET_REFS` | 拒絕所有 `env:` 憑證與 webhook 參照。 |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` 或 `HUSKY_LDAP_ALLOW_ANY_USER=true` | 具名模式的 API 啟動失敗。 |

升級當下進行中的登入需重新開始。

## 回切

把 `.env` 的 `HUSKY_IMAGE` 改回前一版，執行 `docker compose up -d`。回切映像不會回復資料庫結構。

| 本次升級 | 做法 |
| --- | --- |
| 沒有新增 migration（步驟 2 的清單相同） | 只回切映像，資料與產物保留。 |
| 有新增 migration，發版說明標示舊版相容 | 只回切映像。 |
| 有新增 migration，未標示相容 | 還原升級前的備份，再啟動舊版。升級後寫入的資料會遺失。 |

舊版啟動時只補套自己缺少的 migration，不會偵測較新的結構，能啟動不代表相容。

`0047_control_center_history` 與舊版相容，可只回切映像。它新增欄位、表與觸發器，並在同一交易收合既有的成功部署。套用期間部署紀錄暫停寫入，本機 20,000 筆約需 1 秒，實際時間依資料量與硬體而定。

`0048_message_codes` 與舊版相容，可只回切映像。它新增可為空的欄位、函式，並在既有 view 尾端加欄，不改寫資料。舊版只更新中文欄位時，與句子不符的代碼會自動失效，介面改顯示原句。

## 部署改善待辦與放行條件

2026-12-26 審查建議先在隔離環境驗收，P0 全數通過後再正式放行。沿用[分工表](../docs/tracking/tasks.md)與[產品規格](../docs/requirements/spec.md)追蹤，將下列結果記在同一候選版本的驗收紀錄。

**實測界線**：單機入口離線測試 8 項通過，使用合成設定與實際 Compose 解析器，攔截映像拉取、啟動及容器內命令。僅另核對 GitLab CI 設定可解析且含 `deploy-check`。未跑遠端 CI、Go／PostgreSQL、前端與瀏覽器全套測試，也未建置映像、啟動服務、登入、投遞、還原、切版或注入故障。HD-AC06～09 仍待實機驗收，[CC10 既有紀錄](../docs/tracking/handoff/CC10-live.md)僅供比對。

### P0 正式放行前

| 風險 | 驗收條件 |
| --- | --- |
| 同名 repo 的部署證據可能混用，派送中斷後可能重複部署 | 依[整合驗收](../scripts/qa/README.md)重跑 CC-AC01～10。兩工作區使用同名 repo，從分支衝突、UAT 到正式核准，逐筆核對跨服務主單的 SHA、pipeline、產物摘要與現行版。中斷並重啟 worker、重送回報，結果未知時不得再次派送。 |
| [全域管理權限](../docs/architecture/overview.md)可能超出組織授權 | 確認授權範圍。若需分區，先由後端限制跨區存取。以 LDAP 允許、拒絕及撤權帳號測試直接網址、API 與產物下載，確認越權要求均遭拒。需職責分離時，驗證自批失敗且第二人核准才可派送。 |
| Compose 預設資料庫連線未加密，應用與初始化共用帳號 | 限制連線來源並驗證非授權來源無法連入，記錄傳輸保護與遷移、執行角色分離的評估結果，驗證執行帳號僅具必要權限。 |
| 單向 migration 可能使舊映像無法使用，直接還原會覆寫資料 | 依 HD-AC07 演練全新安裝、升級、相容映像[回切](#回切)。不相容時停派、保留現場，以同批備份隔離[還原](#還原)，核對 schema、筆數、產物摘要、金鑰解密及外部派送紀錄。實測資料損失與復原時間須符合事先約定的上限。 |
| 整合測試略過或失敗仍可能發布映像 | 依 HD-AC06 在隔離的 GitLab 與 GitHub CI 核對共用腳本，確認目標 Runner 可取得 Python 且具備 Compose 外掛。確認 PostgreSQL 測試確實執行，刻意使一項失敗並驗證映像發布受阻。成功時核對受保護分支、標籤與映像摘要。 |

### P1 啟用相關功能前

- **監控與 worker 模式（HD-AC08、09）**：單次健康取樣可能漏掉積壓。代理依 `/readyz` 導流，停 worker、斷開資料庫、模擬 GitLab 錯誤與工作堆積，確認故障副本停止接流、告警觸發且復原後解除。核對心跳、最舊到期工作年齡、各階段發版數、投遞積壓與磁碟用量。內嵌及獨立模式均須完成部署，舊設定升級後行為不變且有淘汰警告。
- **外送與業務退版**：避免端點故障拖累其他投遞或誤部署舊版。用核准的 HTTPS 接收端核對簽章、送達、503 重試次數與部分失敗隔離。各服務 CI 分別驗證舊產物重部署，結果未知時先核對再決定是否重試。業務退版與 Husky 映像回切分開驗收。
- **HA 與外掛**：多副本可能重複領取工作或讀不到產物。驗收前維持選配關閉。依[雙副本驗收](../scripts/qa/README.md#ha-雙副本驗收)確認共享產物、單一遷移負責者與逐台撤離。依 [Runner 手冊](runner/README.md)及[外掛交接](../docs/tracking/handoff/PL-integration.md)驗證主機隔離、雙向 TLS、延遲收據與重啟後去重。

### P2 每版維運追蹤

為避免沿用過期的復原假設，每版附相容矩陣、備份還原演練日期、實測復原時間、告警負責人與驗收紀錄。比對兩套 CI 的部署檢查，記錄是否將 `deploy-check` 納入 GitHub 範例及理由。

## 排除問題

| 現象 | 檢查 |
| --- | --- |
| API 反覆重啟 | `docker compose logs api`，常見為佔位值未改、准入群組未設定、LDAP Bind 密碼檔讀不到。 |
| 內部 GitLab 憑證不受信任 | 在 `husky.env` 設定 `SSL_CERT_FILE` 與 `GIT_SSL_CAINFO`。 |
| 停權使用者 | `docker compose exec api husky-session disable <user-uuid>` |
| 改了資料庫密碼後連不上 | `HUSKY_POSTGRES_PASSWORD` 只在首次初始化生效，需在資料庫內 `ALTER USER husky`。 |

## 選配的工作區後續流程

所有外掛開關預設關閉。先備份 PostgreSQL，在隔離環境啟動新版 API 套用增量遷移。原有 worker 不需要 Docker 權限。部署映像另含 `husky-plugin-worker`，須獨立啟動，使用同一 `HUSKY_DATABASE_URL`。禁止將 Docker socket 掛到 API、worker 或外掛容器。

下列變數都加上 `HUSKY_PLUGINS_` 前綴。布林值只認 `true`。API 與專用 worker 的共同設定需一致，變更後重啟對應程序。

| 設定 | 用途 |
| --- | --- |
| CATALOG、DESIGN | 開放目錄與編輯。PLATFORM_SUBJECTS 列出平台管理員的身分 ID，以逗號分隔。先用工作區 grants 指派人員 |
| POOLS、RUNNERS | 池 ID 清單，以及以 Runner 用戶端憑證 DER 的 `sha256:` 小寫十六進位指紋為鍵、池 ID 為值的 JSON 物件。API 與 worker 均需要 |
| ADDR、CERT、KEY、CA | 專用 worker 的監聽位址、伺服器憑證、私鑰、用戶端 CA。限機器網段，使用雙向 TLS 1.3 |
| REGISTRIES、SCRATCH | 允許的 Registry 主機清單、worker 私有絕對暫存路徑。另以唯讀方式提供原 `HUSKY_ARTIFACT_DIRECTORY`、GitLab 連線與讀取權限 |
| MANUAL | 開放合成試跑、手動派送和重試。先核對隔離與租約 |
| OBSERVE、SINCE、AUTOMATIC | 觀察需明確 RFC3339 起點。先只開觀察，檢查 plugin_events。每分鐘掃描最近十分鐘，啟動及每小時全面補查，仍套用起點。影子事件不補派 |
| OUTBOUND、DESTINATIONS、OUTBOUND_REFS、OUTBOUND_IPS | 外送另開。逗號分隔完整 HTTPS URL、`env:NAME`、核准公開 IPv4。NAME 同時列入 `HUSKY_ALLOWED_SECRET_REFS`，實值只供專用 worker 使用。驗收前保持關閉 |
| QUOTA_BYTES、HOUSEKEEPING | 平台儲存上限，未設定且區內為 0 代表未設限。先人工預覽，再開每日清理。每 15 分鐘檢查各區當地時間，02:00 起每區每日最多成功一次 |

### 啟動外掛 worker

`compose.yaml` 的 `plugin-worker` 屬於 `plugins` profile，與 API 共用 `husky.env`。機器入口位址、憑證路徑與暫存目錄已在 compose 內設定，一般產物以唯讀掛載。

1. 準備機器入口憑證，放在 `secrets/plugins/`。檔案須讓 UID 10001 可讀，例如 `sudo chown 10001 secrets/plugins/*.pem && sudo chmod 400 secrets/plugins/server-key.pem`。

   | 檔案 | 內容 |
   | --- | --- |
   | `server.pem`、`server-key.pem` | 外掛 worker 的伺服器憑證與私鑰，主機名稱須符合 Runner 設定的 `HUSKY_RUNNER_WORKER`。 |
   | `runner-ca.pem` | 簽發 Runner 用戶端憑證的 CA。 |

2. 在 `husky.env` 設定上表的外掛變數，至少包含 `CATALOG`、`POOLS`、`RUNNERS`、`REGISTRIES`。範本見 `husky.env.example` 末段。
3. Runner 在其他主機時，`.env` 的 `HUSKY_PLUGINS_BIND` 要設為機器網段的介面位址，並以防火牆限制只允許 Runner 連線。機器入口是 TLS 直通，不可經過會終止 TLS 或重送 POST 的代理。
4. 啟動並確認狀態。`/readyz` 會檢查資料庫與機器入口憑證，健康檢查即以它為準。

   ```sh
   docker compose --profile plugins up -d
   docker compose ps plugin-worker
   ```

之後的 `pull`、`up`、`stop`、`start` 都要加上 `--profile plugins`，或在 `.env` 設定 `COMPOSE_PROFILES=plugins`，否則外掛 worker 不會隨其他服務升級或啟停。備份時連同 `secrets/plugins/` 一併保存。`plugin-scratch` volume 只存放暫存資料，不需要備份。

### 外掛 Runner

Runner 部署在獨立的 Linux Docker 主機。映像為 `$HUSKY_IMAGE/runner`，或以 `--target runner` 自行建置。主機條件、權限原因、安裝、排空更新與孤兒回收見 [Runner 主機部署](runner/README.md)。

每個工作目錄只允許一個程序，重啟時檢查所有權標記、容器標籤和輸出掛載再回收。核對失敗請保留現場。緊急停派先關 OUTBOUND、AUTOMATIC、MANUAL，再排空節點。保留 CATALOG 可調閱歷史。已領取工作需監看至結束或待核對，外部接收紀錄未確認前不可補送。完整限制見[整合交接](../docs/tracking/handoff/PL-integration.md)。

## 選配的服務高可用（HA）

`HUSKY_HA_ENABLED` 預設關閉，單機 Compose 行為不變。多副本由 Infrastructure 提供負載平衡、共用 PostgreSQL、共享 POSIX 一般產物目錄、時間同步與 mTLS 入口；本 Compose 的具名 volume 不能證明跨主機共享。完整規格見 [HA 規格](../docs/requirements/service-ha.md)、[契約](../docs/api/service-ha.md)。

| 設定 | 適用 | 用途 |
| --- | --- | --- |
| `HUSKY_HA_ENABLED=true` | 全部角色 | 開啟 HA。API 拒絕 `HUSKY_EMBEDDED_WORKER=true`，背景工作改由獨立 worker |
| `HUSKY_HA_MIGRATION_OWNER=true` | 恰一個副本 | 只有它套 migration，其他副本在 schema 補齊前 `/readyz` 回 `schema_pending` |
| `HUSKY_REPLICA_ID` | 全部角色 | 副本名稱（英數、`_.-`，最多 64），出現在 `/readyz`、結構化紀錄與產物 probe |
| `HUSKY_HA_DRAIN_DELAY` | 全部角色 | SIGTERM 後保持存活但不就緒的時間，預設 5s，需大於負載平衡健康檢查間隔 |
| `HUSKY_ARTIFACT_ROOT_ID` | API、worker | 共享產物根目錄 `.husky-artifact-root` 的內容。HA 必填；不符或缺少即拒絕啟動，執行中失效則停止寫入、清理與下載 |
| `HUSKY_TRUSTED_PROXIES` | API | 可提供 `X-Forwarded-For` 的代理 CIDR。未列入時只用 TCP 來源 |
| `HUSKY_METRICS_ADDR` | worker、外掛 worker | 管理埠提供 `/healthz`、`/readyz`、`/metrics` |

負載平衡以 `/readyz` 判斷能否接單，以 `/healthz` 判斷程序是否存活。`/readyz` 503 的 `code` 為 `draining`、`database_unavailable`、`schema_pending`、`artifact_root_unavailable`、`artifact_root_divergent` 或 `machine_tls_unavailable`。機器入口須端到端 mTLS 直通（TCP），不可使用會自動重送 POST 的代理。

### 上線

1. 備份並在隔離環境驗證還原，記錄版本、待辦與在途工作。在共享目錄建立 `.husky-artifact-root`（權限 0600、目錄 0700），內容與各副本的 `HUSKY_ARTIFACT_ROOT_ID` 相同，再把既有產物逐檔比對摘要後搬入。
2. HA 關閉下升級所有服務與 Runner，套用 0044～0046（只新增表）與 0047（見[回切](#回切)）。排空在途外掛工作：先關 `HUSKY_PLUGINS_AUTOMATIC`、`MANUAL`，以平台 API 排空節點，等 `GET /api/v1/platform/plugins/queue` 的 `active` 歸零。
3. 所有副本設定一致後，一台設 `HUSKY_HA_MIGRATION_OWNER=true`，全部設 `HUSKY_HA_ENABLED=true`，逐台重啟，確認 `/readyz` 200 後才開放入口與領取。
4. 逐台撤離驗證：送 SIGTERM，確認該台轉為 503 後負載平衡停止導入，其他副本處理新 Webhook、查詢與 Runner 續租。

### 回退

先隔離新流量並停派新外掛工作，讓已領取的 Runner 完成續租與回報；未能排空的工作依到期規則轉為待核對，不重新派送 unknown。保留新資料、收據、共享目錄與新增 schema，縮回單副本並關閉 HA，重驗查詢與去重後恢復。舊版可讀新增的表；若舊版無法讀取新資料，維持新版單副本修復，不以舊快照覆寫。

### 維運查詢

平台管理員以 `GET /api/v1/platform/plugins/queue` 查排隊原因與待核對數。`items[].reason` 依序為 `dispatch_paused`、`no_runner_binding`、`no_compatible_node`、`nodes_draining`、`nodes_offline`、`workspace_concurrency_full`、`retry_backoff`、`nodes_busy`、`waiting_for_claim`；`summary` 含 `queued`、`oldestQueuedAt`、`active`、`unknown`、`pendingReceipts`、`offlineNodes`、`drainingNodes`。機器通道每次呼叫寫一筆 `plugin machine call` 結構化紀錄，以 `replica`、`runId`、`generation`、`runner`（指紋前綴）、`status` 串接，不含內容或憑證。驗收入口見 [scripts/qa/README.md](../scripts/qa/README.md#ha-雙副本驗收)。
