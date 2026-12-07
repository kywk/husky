# 部署、備份、升級與回切

以 Docker Compose 在單一主機部署 PostgreSQL、API（含網頁）與 worker。下列指令都在 `deploy/` 執行。啟動變數的意義見[治理契約](../docs/api/governance.md#啟動設定)與[操作指南](../docs/guides/user-guide.md)。

| 檔案 | 內容 |
| --- | --- |
| `Dockerfile` | 非 root（UID 10001）單一映像，含 `git`、`husky-api`、`husky-worker`、`husky-session`、`husky-config`。 |
| `compose.yaml` | `postgres`、`api`、`worker`，資料在 `postgres` 與 `artifacts` 兩個 volume。 |
| `.env`（自 `.env.example`） | 映像版本、資料庫密碼、對外位址。 |
| `husky.env`（自 `husky.env.example`） | API 與 worker 的啟動設定與機密。 |
| `secrets/` | 掛載到容器 `/etc/husky/`（唯讀）：client secret、CA、Webhook 簽章金鑰。 |

`.env`、`husky.env`、`secrets/` 與 `backups/` 已排除版本控制，請限制主機上的讀取權限。

## 全新安裝

1. 取得映像。使用 CI 發布的版本，或在倉庫根目錄自行建置：`docker build -f deploy/Dockerfile -t husky:local .`。
2. 建立設定檔並改掉所有佔位值。

   ```sh
   cp .env.example .env
   cp husky.env.example husky.env
   mkdir -p secrets backups
   chmod 600 .env husky.env
   ```

3. 把 OIDC client secret 寫入 `secrets/oidc-client-secret`。容器以 UID 10001 讀取，在 Linux 主機執行 `sudo chown 10001 secrets/oidc-client-secret && sudo chmod 400 secrets/oidc-client-secret`。
4. 啟動並確認三個服務為 `healthy`。API 與 worker 啟動時自動套用 migration。

   ```sh
   docker compose up -d
   docker compose ps
   curl -fsS http://127.0.0.1:8080/healthz
   ```

5. 設定 TLS 反向代理，轉送到 `127.0.0.1:8080`。具名登入要求 `HUSKY_PUBLIC_BASE_URL` 為 HTTPS。

### 網路與路徑

- API 預設只開在主機的 `127.0.0.1:8080`。代理在另一台主機時以 `HUSKY_HTTP_BIND` 指定內網位址。
- 管理埠 `9090` 不對主機開放，指標收集器需加入同一個 Compose 網路。
- 使用 CI 產物上傳時，代理的請求大小上限要大於 `HUSKY_ARTIFACT_MAX_BYTES`。
- 部署於子路徑（例如 `/husky/`）須另建映像：`docker build -f deploy/Dockerfile --build-arg HUSKY_WEB_BASE=/husky/ -t husky:local .`，代理轉送時移除 `/husky` 前綴。

## 備份

資料庫與產物要在同一個停機時段備份，才能對得起來。

```sh
stamp=$(date +%Y%m%d-%H%M%S)
docker compose stop api worker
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
4. 以新版映像檢查白名單是否涵蓋資料庫中的引用。有缺漏時補齊 `husky.env` 再繼續。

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
| `HUSKY_OIDC_REQUIRED_ROLE` 或 `HUSKY_OIDC_ALLOW_ANY_USER=true` | 具名模式的 API 啟動失敗。 |

升級當下進行中的登入需重新開始。

## 回切

把 `.env` 的 `HUSKY_IMAGE` 改回前一版，執行 `docker compose up -d`。回切映像不會回復資料庫結構。

| 本次升級 | 做法 |
| --- | --- |
| 沒有新增 migration（步驟 2 的清單相同） | 只回切映像，資料與產物保留。 |
| 有新增 migration，發版說明標示舊版相容 | 只回切映像。 |
| 有新增 migration，未標示相容 | 還原升級前的備份，再啟動舊版。升級後寫入的資料會遺失。 |

舊版啟動時只補套自己缺少的 migration，不會偵測較新的結構，能啟動不代表相容。

## 排除問題

| 現象 | 檢查 |
| --- | --- |
| API 反覆重啟 | `docker compose logs api`，常見為佔位值未改、准入角色未設定、client secret 檔讀不到。 |
| 內部 GitLab 憑證不受信任 | 在 `husky.env` 設定 `SSL_CERT_FILE` 與 `GIT_SSL_CAINFO`。 |
| 停權使用者 | `docker compose exec api husky-session disable <user-uuid>` |
| 改了資料庫密碼後連不上 | `HUSKY_POSTGRES_PASSWORD` 只在首次初始化生效，需在資料庫內 `ALTER USER husky`。 |
