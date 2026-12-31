# T11 本機驗收環境

[English](README.md) | 繁體中文

GitLab CE、專案 Runner、PostgreSQL 16 與假部署服務用於 Husky 整合驗收。GitLab 自帶的資料庫保存 GitLab 資料，另有一個 PostgreSQL 容器供 Husky 使用。

企業 LDAP 具名登入見[部署設定](../docs/guides/user-guide.md#部署企業-ldap-具名登入)與[隔離驗收](../docs/guides/user-guide.md#lab-具名登入驗收)。

## 啟動與維運

在 macOS 或 Linux 使用本機 Docker Engine 28 以上、支援 `!reset` 的 Docker Compose 與 Python 3。腳本使用 Python 標準函式庫，優先使用本機映像，只下載缺少的映像。本次沿用 `gitlab/gitlab-ce:latest`（19.6.1）和 `postgres:16`，搭配 `gitlab/gitlab-runner:alpine-v19.6.1`。首次啟動最多等候 GitLab 15 分鐘。 [Docker Engine 28](https://docs.docker.com/engine/release-notes/28/) · [Compose merge](https://docs.docker.com/reference/compose-file/merge/)

```sh
python3 lab/lab.py up
python3 lab/lab.py smoke
python3 lab/lab.py status
```

`up` 啟動容器並準備 `husky` 資料庫。`smoke` 佈建私有專案 `root/husky-t11-smoke` 與專案 Runner，以 API 觸發一筆 UAT pipeline。Runner 僅加入隔離網路，掛載專屬設定 volume，容器為 `Privileged=false`，工作以 `gitlab-runner` 帳號執行。Shell executor 用於本機信任的測試專案。

| 服務 | 宿主機入口 | 專屬網路入口 |
| --- | --- | --- |
| GitLab | `http://127.0.0.1:19881` | `http://gitlab` |
| PostgreSQL | `127.0.0.1:19882` | `postgres:5432` |
| 假部署 | `http://127.0.0.1:19883` | `http://fake-deploy:8090` |

預設實例為 `husky-t11-qa`。執行中的 Compose 設定、掛載來源、操作紀錄及憑證都在 `~/.local/state/husky/t11/qa/`。GitLab、Runner 及 PostgreSQL 的資料庫與設定則保存在專屬 Docker volumes。合入 `main` 後，可從任一含 `lab/` 的 checkout 執行相同指令維運。`logs` 顯示近期紀錄。停止前先停止另外接入的 Husky API 與 QA 專案 Runner，再執行 `down`。`down` 移除本實例的容器與網路並保留資料。

| 路徑（相對實例目錄） | 用途 |
| --- | --- |
| `settings.json` | 記錄 Docker socket、映像與宿主機連接埠 |
| `smoke.json` | 最近一次 smoke 的非機密證據 |
| `qa.json` | QA 佈建清單與憑證路徑 |
| `qa-check.json` | 本機交接的 QA 網路與 schema 驗證證據 |
| `secrets/gitlab-root-password` | 專屬 GitLab 網頁管理員 `root` 的密碼 |
| `secrets/gitlab-provider-token` | smoke 專案專用 API／Git token，有效期七天 |
| `secrets/gitlab-qa-token` | QA 佈建身分的 API token，有效期七天 |
| `secrets/postgres-password` | `husky` 資料庫的 `husky` 帳號密碼 |
| `secrets/fake-deploy-token` | 假部署服務的 bearer token |
| `deployments/` | 每個操作 ID 的假部署證據 |

憑證由腳本產生，檔案權限為 `0600` 並保存在實例目錄。應用程式在執行時讀取需要的憑證檔。`husky` 是專用資料庫的擁有者，可替各 QA 案例建立 schema。使用宿主機 `psql` 時可如下連線。

```sh
LAB_DIR="$HOME/.local/state/husky/t11/qa"
PGPASSWORD="$(cat "$LAB_DIR/secrets/postgres-password")" \
  psql -h 127.0.0.1 -p 19882 -U husky -d husky
```

如需另一個實例，在初次 `up` 指定名稱和可用的連接埠。之後帶相同的 `--instance` 操作。也可在初次啟動以 `LAB_GITLAB_IMAGE` 和 `LAB_RUNNER_IMAGE` 指定一組相容的版本。

```sh
LAB_GITLAB_PORT=19981 LAB_POSTGRES_PORT=19982 LAB_FAKE_PORT=19983 \
  python3 lab/lab.py --instance second up
```

## 建立 QA 專案

```sh
python3 lab/lab.py qa-config
```

`qa-config` 產生或沿用 `husky-qa` 的短效 PAT，將 `qa.json` 的路徑輸出至 stdout。清單的 `provision_token_file` 指向該 PAT。`gitlab_url` 給宿主機程序使用，`gitlab_internal_url` 給容器使用。`postgres` 內含連線欄位和 `password_file`，`network` 是可接入的專屬 Docker 網路。

1. 以 PAT 呼叫 `POST /api/v4/projects`，為每個 QA repo 建立獨立私有專案。使用預設個人命名空間 `husky-qa`，設定 `visibility=private`、`shared_runners_enabled=false`、`initialize_with_readme=true`、`default_branch=main`。 [GitLab Projects API](https://docs.gitlab.com/api/projects/)
2. 對每個 repo 呼叫 `POST /api/v4/projects/<project_id>/access_tokens`，使用 Maintainer (`40`) 與 `api`、`write_repository` scopes，指定到期日。把回傳的 token 寫入各自權限為 `0600` 的檔案，透過產品憑證解析器設定各 repo 的 `credentialRef`。QA 清單可記參照名稱和檔案位置。啟動 Husky 時，將這些參照名稱與 webhook 參照列入 `HUSKY_ALLOWED_SECRET_REFS`，並將 `gitlab_internal_url`（或宿主機程序使用的 `gitlab_url`）的 `host[:port]` 列入 `HUSKY_GITLAB_ALLOWED_HOSTS`。 [GitLab Project Access Tokens API](https://docs.gitlab.com/api/project_access_tokens/)
3. 執行 `python3 lab/lab.py qa-runner <project_id>`。這會啟動單獨的 Runner 容器與設定 volume，Runner 鎖定該專案。輸出的 JSON 含 `project_id`、`runner_id` 和標籤 `husky-t11`。`qa-runner-down <project_id>` 停止該容器並保留註冊設定。
4. 依 `qa.json` 的 `ci_files` 將下表檔案放入各 QA repo。在隔離專案設定所列的 masked CI variables，並讓 QA 預覽分支可以讀取。

| Lab 來源 | QA repo 路徑 |
| --- | --- |
| `lab/qa.gitlab-ci.yml` | `.gitlab-ci.yml` |
| `lab/smoke.gitlab-ci.yml` | `ci/husky-fake-deploy.yml` |
| `lab/validate-deployment.sh` | `ci/husky-validate-deployment.sh` |

| CI variable | 值的來源 |
| --- | --- |
| `HUSKY_LAB_DEPLOY_TOKEN` | `qa.json` 的 `fake_deploy_token_file` |
| `HUSKY_RUNNER_TOKEN` | 此次 QA 使用的臨時 token，須與 Husky API 的 Runner 驗證設定一致 |

## 接入 Husky API

將 QA 專用的 Husky API 容器接到 `qa.json` 的 `network`，用 `husky-api` 作為別名，並在容器內監聽 `0.0.0.0:8080`。以下的 Compose 片段可加到 QA 應用程式的設定中。宿主機使用原本的回環入口，內網測試程式可從同網容器呼叫 Husky API。

```yaml
services:
  husky-api:
    networks:
      t11:
        aliases: [husky-api]

networks:
  t11:
    external: true
    name: husky-t11-qa_lab
```

- **GitLab webhook** 使用 `http://husky-api:8080/api/v1/hooks/gitlab/<connection>`，以本次 QA 產生的 secret 驗證 `X-Gitlab-Token`。佈建時會在 GitLab 的本機 webhook 目的地 allowlist 加入 `husky-api:8080`。 [GitLab outbound request filtering](https://docs.gitlab.com/security/webhooks/)
- **Runner 核對** 由 QA job 先 `POST /api/v1/internal/deployments/{operationId}/validate` 到 `http://husky-api:8080`。傳送 bearer token 及 `projectId`、`runId`、`candidateRef`、`candidateSha`、`environment`、`artifactId`，收到 `204` 才執行假部署。
- **Husky 容器** 以 `http://gitlab` 呼叫 GitLab，並用 `postgres:5432` 連線。如果 GitLab 回傳的 clone URL 使用宿主機位址，可在 QA 容器配置 `url.http://gitlab/.insteadOf`，將 `http://127.0.0.1:19881/` 改寫為內網位址。

## Pipeline 與證據

`deploy_fake` 的 pipeline 觸發來源限 API、trigger 及 Web。觸發時傳入 `HUSKY_OPERATION_ID`、`HUSKY_RUN_ID`、`HUSKY_CANDIDATE_SHA`、`HUSKY_ENVIRONMENT`，可另帶 `HUSKY_ARTIFACT_ID`。退版另帶 `HUSKY_DEPLOY_INTENT=rollback`，此時必須有 `HUSKY_ARTIFACT_ID`，job 只部署該既有產物。環境名稱使用適合 GitLab 的 ASCII 字元，可包含英數字、空格、`_`、`-`、`.`、`/`、`$`、`{`、`}`，例如 `UAT` 或 `dl5/uat-internal`。候選 SHA 須與 pipeline 實際 checkout 一致。UAT 與正式發版可對同一 SHA 使用同一個 `sha256:<digest>` 產物 ID。 [GitLab CI/CD YAML](https://docs.gitlab.com/ci/yaml/#environmentname)

用 `name=husky:<operation_id>&source=api` 查 pipeline，再核對 variables。從 GitLab deployment 的 `deployable.id` 下載對應 job 的 `husky-deployment.json` 與 `artifact.txt`。JSON 欄位為 `operation_id`、`run_id`、`candidate_sha`、`environment`、`artifact_id`、`artifact_sha256`。Artifact 保留 14 天。假部署服務以操作 ID 持久化證據，重送相同證據回 `200`，若同一 ID 的證據有差異則回 `409`。

本次實機驗證結果記錄於實例目錄。

| 驗證 | 操作與實際結果 | 證據 |
| --- | --- | --- |
| 專屬容器與 Runner | 檢查 Docker 網路、回環埠、掛載路徑與權限。`deploy_fake` 以非 root 帳號完成 job。 | `smoke.json` |
| GitLab 部署與產物 | 以 workflow name 查回 UAT pipeline，下載同一 job 的部署證據和產物並核對摘要。同證據重送回 `200`，差異回 `409`。 | `smoke.json` |
| Husky 資料庫 | 宿主機的 PostgreSQL 埠回應協定探測。以 `husky` 帳號完成資料讀寫及獨立 schema 建立，驗證交易已回滾。 | `smoke.json`、`qa-check.json` |
| QA 佈建與內網傳輸 | 非管理員 PAT 建立私有 QA 專案，專案 Runner 上線，CI lint 通過。GitLab 實際 push webhook 送到內網假 API 得到 `201`，QA guard 核對假 API 得到 `204`。 | `qa-check.json` |

T11 產品層驗收仍依 AC-01 至 AC-12 執行。 [產品規格](../docs/requirements/spec.md)

## DL5 獨立驗收路由

`qa-lines-config` 在指定實例加入 `husky-lines-api:8080` 到 GitLab webhook allowlist，並在同一實例目錄產生 `qa-lines.json`。DL5 使用 `husky-lines-qa/husky-dl5-*` 私有專案，透過 `qa-lines-runner` 建立標籤為 `husky-lines` 的專案專用 Runner。驗收腳本會啟動這次的 `husky-lines-api` 與 `husky-lines-deploy`，並將 fake-deploy 收據寫入這次的證據目錄。 [DL5 操作與驗收](../scripts/qa/README.zh-TW.md#dl5-多部署線實機驗收)

若要把 GitLab 也分開，且宿主機有足夠資源，可建立 `lines` 實例並用另一組回環埠。後續 `--check`、`--revision` 和 Runner 操作都使用 `--instance lines`。

```sh
LAB_GITLAB_PORT=19981 LAB_POSTGRES_PORT=19982 LAB_FAKE_PORT=19983 \
  python3 -B lab/lab.py --instance lines up
python3 -B lab/lab.py --instance lines qa-lines-config
python3 -B scripts/qa/dl5.py --instance lines --check
```
