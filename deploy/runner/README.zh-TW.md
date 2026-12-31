# 外掛 Runner 主機部署

[English](README.md) | 繁體中文

Runner 負責在專用 Linux Docker 主機上執行工作區外掛的步驟容器。它透過雙向 TLS 向外掛 worker 認領工作。服務端的設定與開關見[部署手冊](../README.zh-TW.md#選配的工作區後續流程)，以下指令都在這台主機的 `deploy/runner/` 執行。

| 檔案 | 內容 |
| --- | --- |
| `../Dockerfile` 的 `runner` 目標 | 映像內含 `husky-plugin-runner` 與 Docker CLI，以 root 執行。 |
| `compose.yaml` | 單一 `runner` 服務，掛載 Docker socket、工作目錄與憑證。 |
| `.env`（自 `.env.example`） | 映像版本、worker 位址、池 ID、容量、工作目錄、Registry 白名單。 |
| `certs/` | 唯讀掛載到容器內的 `/etc/husky-runner/`，包含 `client.pem`、`client-key.pem` 與 `worker-ca.pem`。 |

`.env` 與 `certs/` 已排除在版本控制之外。

## 主機條件

- Linux 主機搭配 Docker Engine 25 以上的本機 daemon。步驟容器使用 `bind-recursive=disabled`，不支援遠端 `DOCKER_HOST`，也不支援 rootless daemon。
- 這台主機只跑 Runner。掛載 Docker socket 等同取得主機 root 權限，因此不可與 Husky 服務、GitLab Runner 或其他工作負載共用主機。
- daemon 必須能套用 CPU、記憶體與 pids 限制（cgroup v2）。daemon 對資源限制發出警告時，Runner 會判定隔離不可用，讓該步驟失敗。
- 主機根目錄的掛載傳遞須為 shared，systemd 主機預設如此。可用 `findmnt -o TARGET,PROPAGATION /` 確認輸出為 `shared`。
- Runner 需能連到外掛 worker 的機器入口及 `HUSKY_RUNNER_REGISTRIES` 列出的 Registry。步驟容器本身不連網。
- 主機時間須與服務端同步，因為租約以平台時間判定是否到期。

### 為什麼容器需要這些權限

Runner 執行每個步驟時，會在工作目錄內掛一個大小受限的 tmpfs 作為輸出區，再請主機 daemon 建立步驟容器並綁定這個路徑。容器化部署因此有以下要求，缺一項 Runner 就會判定隔離不可用：

| 設定 | 原因 |
| --- | --- |
| `/var/run/docker.sock` | 由主機 daemon 建立及移除步驟容器。 |
| 工作目錄以相同路徑、`rshared` 掛入 | daemon 以主機路徑解析綁定來源，Runner 掛的 tmpfs 必須傳遞到主機才看得到。 |
| `SYS_ADMIN`、`apparmor:unconfined` | 用來執行 `mount`／`umount` tmpfs。Docker 預設的 AppArmor 設定檔禁止 mount。 |
| `DAC_OVERRIDE`、`FOWNER`、`CHOWN` | 讀取及清除步驟以 UID 65534 寫出的輸出檔。 |

不要改用 `privileged`。compose 已移除其餘 capability 並設定 `no-new-privileges`。

## 安裝

1. 在平台的服務端產生 Runner 用戶端憑證，簽發 CA 必須與外掛 worker 的 `runner-ca.pem` 相同。接著計算指紋：

   ```sh
   openssl x509 -in client.pem -outform der | sha256sum | awk '{print "sha256:" $1}'
   ```

   把指紋與池 ID 加進服務端的 `HUSKY_PLUGINS_RUNNERS`，再到平台總覽登記指紋、平台（`linux/amd64` 或 `linux/arm64`，須與主機架構相同）、容量及池，最後在工作區映像檔頁綁定同一個池。

2. 建立工作目錄並放入憑證。工作目錄不可是符號連結，路徑也不可含空白或逗號。

   ```sh
   sudo install -d -o root -g root -m 0700 /srv/husky-runner/work
   cp .env.example .env
   mkdir -p certs
   cp /path/to/client.pem /path/to/client-key.pem certs/
   cp /path/to/worker-ca.pem certs/      # 簽發外掛 worker 伺服器憑證的 CA
   chmod 600 .env certs/client-key.pem
   ```

3. 編輯 `.env`：
   - `HUSKY_RUNNER_IMAGE` 固定到與服務相同的版本。
   - `HUSKY_RUNNER_WORKER` 填 worker 的 HTTPS origin。主機名稱須符合 worker 伺服器憑證。
   - `HUSKY_RUNNER_POOL` 與 `HUSKY_RUNNER_CAPACITY` 須與平台登記相符。
   - `HUSKY_RUNNER_REGISTRIES` 須與服務端的 `HUSKY_PLUGINS_REGISTRIES` 一致。

4. 啟動並確認 Runner 開始認領：

   ```sh
   docker compose up -d
   docker compose ps
   docker compose logs runner
   ```

   沒有錯誤訊息即表示正常輪詢。若要在服務端確認，可查看外掛 worker 的結構化紀錄。每次認領都會留下一筆 `plugin machine call action=claim`，帶有 `runner=` 指紋前綴，無工作時 `status=204`。

### 自行建置映像

在倉庫根目錄執行下列指令。Runner 映像的平台要與主機相同，跨架構建置時加上 `--platform linux/amd64`。

```sh
docker build -f deploy/Dockerfile --target runner -t husky-runner:local .
```

CI 會同時發布 `$HUSKY_IMAGE/runner:<標籤>`，標籤與服務映像相同。

### 不使用容器

若要直接在主機上執行 Runner，可從映像取出執行檔，再以 root 身分交給 systemd 等程序管理器執行。主機需安裝 Docker CLI，參數與 `compose.yaml` 的 `command` 相同。

```sh
id=$(docker create husky-runner:local) && docker cp "$id:/usr/local/bin/husky-plugin-runner" . && docker rm "$id"
```

## 更新與停止

SIGTERM 會中斷進行中的步驟，因此更新或停機前要先排空：

1. 在平台總覽將節點設為排空，或以平台 API 排空。
2. 等 `GET /api/v1/platform/plugins/queue` 的 `active` 中已不含這個節點的工作。
3. 修改 `.env` 的 `HUSKY_RUNNER_IMAGE`，執行 `docker compose pull && docker compose up -d`。
4. 取消節點的排空狀態。

回切時把 `HUSKY_RUNNER_IMAGE` 改回前一版，再重做上面的步驟。

## 重啟回收與排除問題

每個工作目錄只允許一個 Runner 程序（以檔案鎖保證），不可以 `--scale` 或讓兩個服務共用同一目錄。

Runner 啟動時會先回收上次留下的步驟。它依 `.runner-owner` 標記找出 `husky-` 開頭的子目錄，核對容器標籤 `husky.pluginrunner=true` 及輸出掛載，確認後移除容器、卸載 tmpfs，再刪除該目錄。只要有一項核對失敗，Runner 就會拒絕啟動，並由 compose 持續重試。此時請保留現場，比對 `docker ps -a --filter label=husky.pluginrunner=true` 與 `findmnt -R "$HUSKY_RUNNER_DIR"` 後再人工處理。

| 現象 | 檢查 |
| --- | --- |
| `invalid private base directory` | 工作目錄不存在、不是目錄或權限不是 0700，或 `.env` 與主機的路徑不同。 |
| `unsupported runner path` | 路徑含空白、逗號或反斜線，或是符號連結解析後的路徑不合規。 |
| 啟動後立即退出、`resource temporarily unavailable` | 另一個 Runner 已持有同一工作目錄的鎖。 |
| 步驟失敗，原因為 `isolation_unavailable` | 缺少 `SYS_ADMIN` 或 AppArmor 限制、工作目錄沒有以 `rshared` 掛載、daemon 版本太舊，或 daemon 對資源限制發出警告。 |
| worker 紀錄 `tls: bad certificate` | `worker-ca.pem` 不是簽發 worker 憑證的 CA、worker 主機名稱不符憑證，或 Runner 憑證不是由 `runner-ca.pem` 簽發。 |
| worker 紀錄 `action=claim status=409` | 指紋未列入 `HUSKY_PLUGINS_RUNNERS`，或 API 與外掛 worker 的設定不一致。 |
| 一直是 `status=204`，但工作在排隊 | 以 `GET /api/v1/platform/plugins/queue` 查 `reason`：`no_runner_binding` 表示池未綁定工作區映像，`no_compatible_node` 表示平台、池或容量登記與 Runner 不符，`nodes_draining` 表示節點仍在排空。 |
