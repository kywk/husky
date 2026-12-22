# 服務與外掛 Runner 映像、部署文件

2026-12-23，Claude Code，分支 `deploy/runner-image`。

## 交付

- `deploy/Dockerfile`：拆成 `runner` 與 `service` 兩個目標，`service` 仍為預設。`runner` 目標以 alpine 為基底，內含 `husky-plugin-runner` 與 Docker CLI，以 root 執行。服務映像新增 `/var/lib/husky/plugin-scratch`（0700，UID 10001）。
- `deploy/compose.yaml`：新增 `plugins` profile 的 `plugin-worker`，提供 mTLS 機器入口 8443，以 `/readyz` 做健康檢查。一般產物唯讀掛載，另設 `plugin-scratch` volume。
- `deploy/runner/`：Runner 主機的 Compose、`.env` 範本與手冊。Compose 掛載 Docker socket，工作目錄以相同路徑及 `rshared` 掛入，權限只給 `SYS_ADMIN`、`DAC_OVERRIDE`、`FOWNER`、`CHOWN` 加上 `apparmor:unconfined`，不使用 privileged。
- `scripts/ci/image.sh`：同時建置並推送 `$HUSKY_IMAGE` 與 `$HUSKY_IMAGE/runner`，兩者共用標籤。
- 文件與範本：`deploy/README.md`、`husky.env.example`、`.env.example`。

## 驗證

環境為 macOS arm64、Docker Desktop 29.8.2（linux/arm64）、Compose 5.5.0。資料與憑證放在 `~/workspace/tests/husky/runner-image/`，資料庫以 bind mount 掛到 `svc/docker/postgres`。

| 項目 | 結果 |
| --- | --- |
| 建置 `--target runner` 與預設目標 | PASS。服務映像含五個執行檔、UID 10001、git 2.49.1。 |
| `scripts/ci/image.sh`（不推送） | PASS。兩個映像都建置完成，發布前檢查也通過。 |
| tmpfs 傳遞：Runner 容器掛 tmpfs，主機 daemon 建立的同層容器綁定同一路徑 | PASS。同層容器看到 `size=1024k` 的 tmpfs，能以 UID 65534 寫入，Runner 也能讀取並卸載。 |
| 孤兒回收：預置標記、tmpfs 與帶標籤的容器後啟動 Runner | PASS。容器、掛載與目錄都已清除，沒有標記的目錄保留不動。 |
| `docker compose --profile plugins up --wait postgres plugin-worker` | PASS，兩個服務皆為 healthy。 |
| 容器化 Runner 以 mTLS 連上 `plugin-worker` 認領 | PASS。worker 紀錄出現 `action=claim runner=sha256:e05149248e2c status=204`。 |

## 未驗

- 容器化 Runner 實際執行步驟，包括映像載入、資源限制、取消、逾時及輸出回收。這需要已登記的節點、池綁定與工作區映像，應在 Linux 實機的 PL／HA 驗收（`ha.py --strict`）中補跑。
- 在 amd64 Linux 實機（Docker Engine 25 以上、cgroup v2、AppArmor 啟用）上驗證本文件列出的權限組合。Docker Desktop 的 VM 不能代表 AppArmor 與 cgroup 的行為。
- 實際推送到 GitLab Registry 及 GHCR 的 `/runner` 子路徑。
