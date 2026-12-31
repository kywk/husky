# Husky 開發與驗證

[English](../en/guides/development.md) | 繁體中文

## 本機開發

後端需要 Go 1.27 以上、Git 與 PostgreSQL。前端使用 Node.js 22.22 以上（CI 使用 26 LTS）及 npm。若使用專案附的隔離 GitLab 與 Runner，先照 [驗收環境手冊](../../lab/README.zh-TW.md) 啟動服務。Husky API 與 worker 使用同一份資料庫。單機模式下兩者啟動時各自套用 migration。啟用[高可用](../architecture/service-ha.md)時只指定一個副本設為 `HUSKY_HA_MIGRATION_OWNER=true`。

1. 在開發用終端設定 `HUSKY_AUTH_MODE=development`、`HUSKY_DATABASE_URL`、`HUSKY_DEV_ADMIN_ENABLED=true` 與 `HUSKY_DEV_ADMIN_TOKEN`。管理員 token 使用自行產生的隨機值。將各看板指定的 GitLab API／Git 寫入憑證、webhook 驗證值設為環境變數，建立看板時填入對應的 `env:NAME`。另在 API 與 worker 設定白名單，未設定時一律拒絕：`HUSKY_ALLOWED_SECRET_REFS` 列出可引用的變數名稱，`HUSKY_GITLAB_ALLOWED_HOSTS` 列出可連線的 GitLab `host[:port]`，兩者皆以逗號分隔。例如 `HUSKY_ALLOWED_SECRET_REFS=PAYMENTS_GITLAB_TOKEN,PAYMENTS_GITLAB_HOOK_SECRET` 與 `HUSKY_GITLAB_ALLOWED_HOSTS=gitlab.example`。升級既有安裝前，先以相同設定執行 `go run ./cmd/husky-config check`。
2. 使用相同設定，分別執行 `go run ./cmd/api` 與 `go run ./cmd/worker`。API 預設監聽 `127.0.0.1:8080`，可由 `GET /healthz` 確認資料庫連線。
3. 在 `web/` 執行 `npm ci`，再執行 `HUSKY_API_PROXY_TARGET=http://127.0.0.1:8080 npm run dev`。開啟終端顯示的本機網址，以開發管理員 token 登入。
4. 建立工作區，從「GitLab 設定」設定專案範圍並選取專案接入。要從畫面儲存 Access Token，先在 API 與 worker 設定同一個持久的 `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`（使用 `openssl rand -base64 32` 產生）。依[操作指南](user-guide.md#管理員接入-gitlab)設定 webhook。
5. 每個 repo 的 Runner 驗證 token 以 `HUSKY_RUNNER_TOKEN_REFS` 對應。此變數為 JSON 物件，例如 `{"平台實例UUID/123":"env:PAYMENT_RUNNER_TOKEN"}`。將對應值注入 API，並於該 repo 的 CI 以 `HUSKY_RUNNER_TOKEN` 提供相同值。更新啟動環境後重新啟動 API。

## CI 檢查

內部 GitLab（`.gitlab-ci.yml`，主要）與 GitHub Actions（`.github/workflows/ci.yml`，開源使用範例）呼叫同一組腳本，也可在本機執行：

| 腳本 | 內容 | 需要 |
| --- | --- | --- |
| `scripts/ci/go.sh` | gofmt、vet、全部 Go 測試 | `HUSKY_TEST_DATABASE_URL` 指向拋棄式 PostgreSQL。未設定，或測試非預期略過時失敗。 |
| `scripts/ci/web.sh` | 文件連結、Vitest 單元測試、型別檢查與建置 | Node.js 22.22 以上（CI 使用 26 LTS） |
| `scripts/ci/e2e.sh` | Playwright 瀏覽器測試 | 在 web/ 執行 `npm ci` 與 `npx playwright install chromium --only-shell` |

在 `web/` 可分別執行 `npm run test:unit`（只探索 `unit/*.test.ts`）與 `npm test`（Playwright）。macOS 使用系統 Chrome 時曾在三個 worker 跑完後卡住。遇到相同情況，取消設定 `PLAYWRIGHT_CHROMIUM_CHANNEL` 並用配套 Chromium 重跑，確認命令正常退出。詳見 [RF02 診斷](../tracking/devlog/RF02.md)。

檢查全部通過後，`scripts/ci/image.sh` 依 `deploy/Dockerfile` 建置映像並推送：GitLab 在預設分支與 tag 執行，GitHub 在 `main` 與 `v*` tag 執行。標籤為完整 commit SHA，tag 觸發時另加 tag 名稱。registry 位址與憑證以 CI 變數覆寫。

API 回應欄位由各套件的 `contract_samples_test.go` 產生樣本到 `web/tests/contracts/`，`web.sh` 的型別檢查比對前端型別。變更回應欄位後 Go 測試會失敗，依訊息更新樣本並修正型別：

```bash
HUSKY_UPDATE_CONTRACTS=1 go test ./internal/... -run APIContract
cd web && npm run typecheck
```

### 語言包與後端代碼

介面文字在 `web/locales/<語言>/`，官網文字在 `site/locales/`，中文為基準。新增語言時複製 `en` 資料夾、翻譯內容，再登記到同層的 `manifest.json`。

`npm run check:locales` 核對各語言的檔案、鍵、參數與複數形式，並確認每個後端代碼都有英文譯文。`npm run build` 會先執行它。官網文字由 `npm run check:site-locales` 檢查，`web.sh` 會執行。

後端送往介面的固定句集中在 [internal/message/catalog.go](../../internal/message/catalog.go)，代碼與中文一起定義。測試會擋下寫在別處的中文句。新增或修改句子後：

1. 執行 `HUSKY_UPDATE_CONTRACTS=1 go test ./internal/message`，更新 `web/tests/contracts/server-codes.json`。
2. 在 `web/locales/en/server.json` 補上同名譯文，參數名稱須相同。
3. 流程只用代碼判斷，不比對中文。已使用的代碼不改名。

### 文件語言

所有 `README.md` 使用英文，旁邊放 `README.zh-TW.md`。其他重要文件的英文版放在 `docs/en/` 對應路徑，同一次修改一起更新。`node scripts/ci/docs.mjs` 檢查連結、標題與語言版本是否成對，`web.sh` 會執行。

`scripts/ci/go.sh` 依序執行各套件，因為 PostgreSQL 整合測試共用同一個資料庫，平行執行時資料庫層級的操作會互相干擾。要在本機分批平行執行，為每一批準備獨立的資料庫，並核對各批合計涵蓋全部測試。

GitLab adapter 的回應契約 fixtures 在 `internal/gitlab/testdata/contract/`。

需要外部 GitLab lab 或手動量測的測試可略過，名單在 `scripts/ci/skipgate`。內部映像與套件代理以 CI/CD 變數覆寫，變數名稱見 `.gitlab-ci.yml`。

## GitHub Pages 展示

在隔離副本根目錄執行 `npm --prefix web ci` 及 `./scripts/ci/pages.sh _site/husky`。這會重建指定目錄。以 `python3 -m http.server 18764 --bind 127.0.0.1 --directory _site` 提供靜態檔案，另開終端，備妥 Playwright Chromium 後執行下列回歸。

```sh
node web/qa/site-tabs.mjs http://127.0.0.1:18764/husky/
cd web
HUSKY_DEMO_URL=http://127.0.0.1:18764/husky/demo/ npm test -- tests/product-rail.spec.ts tests/pages-demo.spec.ts
```

正式 `npm run build` 只需 web 目錄，使用 BrowserRouter 與正式傳輸層。Pages 使用獨立的 `vite.demo.config.ts`、`tsconfig.demo.json` 與 HashRouter，建置時以記憶體資料替換網路傳輸，載入 [CC01 合成樣本](../api/control-center-cc01.json)。只部署靜態官網和 Demo 建置結果。瀏覽器測試檢查角色、重整、兩態側欄、雙語分頁、互動與請求範圍。
