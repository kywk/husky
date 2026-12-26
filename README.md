# Husky

Husky 是自架 GitLab 的微服務部署控制台。每個 workspace 可管理多個服務，每個服務透過一張看板安排工單分支。測試人員可以查到 UAT 現行候選、實際部署的 SHA，以及擋住下一次部署的卡片。

| 使用情境 | 文件 |
| --- | --- |
| 服務高可用與單機執行後續流程（已整合，預設關閉，實機待驗收） | [整合交接](docs/tracking/handoff/HA-integration.md)、[規格](docs/requirements/service-ha.md)、[流程圖](docs/architecture/service-ha.md)、[分工](docs/tracking/tasks.md#ha-分工) |
| 工作區 CI/CD 外掛（已整合，預設關閉，PL16／19 待實機驗收） | [產品規格](docs/requirements/plugin-pipelines.md)、[架構流程圖](docs/architecture/plugin-pipelines.md)、[API 與 YAML](docs/api/plugin-pipelines.md)、[整合交接](docs/tracking/handoff/PL-integration.md) |
| 評估控制中心新版設計、開始對接 | [互動原型](lab/ui-options/index.html)、[設計規範](DESIGN.md)、[功能對接](docs/api/control-center.md)、[分工任務](docs/tracking/tasks.md) |
| 接入 repo、移卡、測試與發版 | [操作指南](docs/guides/user-guide.md) |
| 查閱環境繼承、UAT 與封存規則 | [產品規格與驗收條件](docs/requirements/spec.md) |
| 了解 API、worker、GitLab 與 PostgreSQL 的關係 | [架構圖](docs/architecture/overview.md)、[實作計畫](docs/tracking/implementation-plan.md) |
| 設定多部署線、共用環境與 A/B 部署槽 | [部署線架構](docs/architecture/deployment-lines.md) |
| 統一 workspace 樣板或覆寫單一 repo 的環境與成功分支 | [樣板與覆寫規則](docs/api/deployment-templates.md) |
| 串接前後端 | [API 契約與 JSON 範例](docs/api/README.md) |
| 上線前強化、退版與發版治理 | [架構](docs/architecture/hardening-and-governance.md)、[契約](docs/api/governance.md)、[分工](docs/tracking/tasks.md#上線強化與發版治理分工) |
| 以 Docker Compose 安裝、備份、升級與回切 | [部署手冊](deploy/README.md) |
| 參與開發 | [專案協作規範](AGENTS.md)、[分工計畫](docs/tracking/tasks.md) |

## 具名登入

企業部署使用 `HUSKY_AUTH_MODE=ldap`，由 Go API 直接驗證 LDAP／AD 帳密。開發管理員 Token 僅供 `development` 使用。參閱[登入與登出](docs/guides/user-guide.md#具名登入)、[設定與准入](docs/api/session.md)、[驗收步驟](docs/guides/user-guide.md#lab-具名登入驗收)。

## 本機開發

後端需要 Go 1.25 以上、Git 與 PostgreSQL。前端使用 Node.js 22.12 以上及 npm。若使用專案附的隔離 GitLab 與 Runner，先照 [驗收環境手冊](lab/README.md) 啟動服務。Husky API 與 worker 使用同一份資料庫，各自啟動時會套用 migration。

1. 在開發用終端設定 `HUSKY_AUTH_MODE=development`、`HUSKY_DATABASE_URL`、`HUSKY_DEV_ADMIN_ENABLED=true` 與 `HUSKY_DEV_ADMIN_TOKEN`。管理員 token 使用自行產生的隨機值。將各看板指定的 GitLab API／Git 寫入憑證、webhook 驗證值設為環境變數，建立看板時填入對應的 `env:NAME`。另在 API 與 worker 設定白名單，未設定時一律拒絕：`HUSKY_ALLOWED_SECRET_REFS` 列出可引用的變數名稱，`HUSKY_GITLAB_ALLOWED_HOSTS` 列出可連線的 GitLab `host[:port]`，兩者皆以逗號分隔。例如 `HUSKY_ALLOWED_SECRET_REFS=PAYMENTS_GITLAB_TOKEN,PAYMENTS_GITLAB_HOOK_SECRET` 與 `HUSKY_GITLAB_ALLOWED_HOSTS=gitlab.example`。升級既有安裝前，先以相同設定執行 `go run ./cmd/husky-config check`。
2. 使用相同設定，分別執行 `go run ./cmd/api` 與 `go run ./cmd/worker`。API 預設監聽 `127.0.0.1:8080`，可由 `GET /healthz` 確認資料庫連線。
3. 在 `web/` 執行 `npm ci`，再執行 `HUSKY_API_PROXY_TARGET=http://127.0.0.1:8080 npm run dev`。開啟終端顯示的本機網址，以開發管理員 token 登入。
4. 建立工作區，從「GitLab 設定」設定專案範圍並選取專案接入。要從畫面儲存 Access Token，先在 API 與 worker 設定同一個持久的 `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`（使用 `openssl rand -base64 32` 產生）。依[操作指南](docs/guides/user-guide.md#管理員接入-gitlab)設定 webhook。
5. 每個 repo 的 Runner 驗證 token 以 `HUSKY_RUNNER_TOKEN_REFS` 對應。此變數為 JSON 物件，例如 `{"平台實例UUID/123":"env:PAYMENT_RUNNER_TOKEN"}`。將對應值注入 API，並於該 repo 的 CI 以 `HUSKY_RUNNER_TOKEN` 提供相同值。更新啟動環境後重新啟動 API。

## CI 檢查

內部 GitLab（`.gitlab-ci.yml`，主要）與 GitHub Actions（`.github/workflows/ci.yml`，開源使用範例）呼叫同一組腳本，也可在本機執行：

| 腳本 | 內容 | 需要 |
| --- | --- | --- |
| `scripts/ci/go.sh` | gofmt、vet、全部 Go 測試 | `HUSKY_TEST_DATABASE_URL` 指向拋棄式 PostgreSQL。未設定，或測試非預期略過時失敗。 |
| `scripts/ci/web.sh` | Vitest 單元測試、型別檢查與建置 | Node.js 22.12 以上 |
| `scripts/ci/e2e.sh` | Playwright 瀏覽器測試 | 在 web/ 執行 `npm ci` 與 `npx playwright install chromium --only-shell` |

在 `web/` 可分別執行 `npm run test:unit`（只探索 `unit/*.test.ts`）與 `npm test`（Playwright）。macOS 使用系統 Chrome 時曾在三個 worker 跑完後卡住。遇到相同情況，取消設定 `PLAYWRIGHT_CHROMIUM_CHANNEL` 並用配套 Chromium 重跑，確認命令正常退出。詳見 [RF02 診斷](docs/tracking/devlog/RF02.md)。

檢查全部通過後，`scripts/ci/image.sh` 依 `deploy/Dockerfile` 建置映像並推送：GitLab 在預設分支與 tag 執行，GitHub 在 `main` 與 `v*` tag 執行。標籤為完整 commit SHA，tag 觸發時另加 tag 名稱。registry 位址與憑證以 CI 變數覆寫。

API 回應欄位由各套件的 `contract_samples_test.go` 產生樣本到 `web/tests/contracts/`，`web.sh` 的型別檢查比對前端型別。變更回應欄位後 Go 測試會失敗，依訊息更新樣本並修正型別：

```bash
HUSKY_UPDATE_CONTRACTS=1 go test ./internal/... -run APIContract
cd web && npm run typecheck
```

GitLab adapter 的回應契約 fixtures 在 `internal/gitlab/testdata/contract/`。

需要外部 GitLab lab 或手動量測的測試可略過，名單在 `scripts/ci/skipgate`。內部映像與套件代理以 CI/CD 變數覆寫，變數名稱見 `.gitlab-ci.yml`。
