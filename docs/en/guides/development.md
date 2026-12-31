# Develop and test Husky

English | [繁體中文](../../guides/development.md)

## Run it locally

The backend needs Go 1.27 or later, Git and PostgreSQL. The frontend needs Node.js 22.22 or later (CI uses 26 LTS) and npm. To use the isolated GitLab and runner that come with the project, start them first with the [lab guide](../../../lab/README.md). The Husky API and worker share one database. On a single host, each applies migrations when it starts. With [high availability](../../architecture/service-ha.md) (Traditional Chinese), set `HUSKY_HA_MIGRATION_OWNER=true` on exactly one replica.

1. In your development terminal, set `HUSKY_AUTH_MODE=development`, `HUSKY_DATABASE_URL`, `HUSKY_DEV_ADMIN_ENABLED=true` and `HUSKY_DEV_ADMIN_TOKEN`. Generate a random value for the admin token. Put each board’s GitLab API and Git write credentials and webhook secrets in environment variables, and enter the matching `env:NAME` when you create the board. The API and worker also need allowlists, and refuse everything without them. `HUSKY_ALLOWED_SECRET_REFS` lists the variable names that can be referenced, and `HUSKY_GITLAB_ALLOWED_HOSTS` lists the GitLab `host[:port]` values that can be reached, both separated by commas. For example, `HUSKY_ALLOWED_SECRET_REFS=PAYMENTS_GITLAB_TOKEN,PAYMENTS_GITLAB_HOOK_SECRET` and `HUSKY_GITLAB_ALLOWED_HOSTS=gitlab.example`. Before you upgrade an existing installation, run `go run ./cmd/husky-config check` with the same settings.
2. With the same settings, run `go run ./cmd/api` and `go run ./cmd/worker`. The API listens on `127.0.0.1:8080` by default. `GET /healthz` confirms the database connection.
3. In `web/`, run `npm ci`, then `HUSKY_API_PROXY_TARGET=http://127.0.0.1:8080 npm run dev`. Open the address shown in the terminal and sign in with the development admin token.
4. Create a workspace, set the project scope in “GitLab settings” and choose a project to connect. To save an access token from the interface, first set the same persistent `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY` (from `openssl rand -base64 32`) on the API and worker. Set up the webhook as described in the [user guide](user-guide.md#connect-gitlab-administrators).
5. `HUSKY_RUNNER_TOKEN_REFS` maps each repo to its runner token. It is a JSON object such as `{"PLATFORM_INSTANCE_UUID/123":"env:PAYMENT_RUNNER_TOKEN"}`. Give the value to the API, and give the repo’s CI the same value as `HUSKY_RUNNER_TOKEN`. Restart the API after you change its environment.

## CI checks

The internal GitLab (`.gitlab-ci.yml`, the main one) and GitHub Actions (`.github/workflows/ci.yml`, an example for open source use) call the same scripts. You can run them locally too:

| Script | Contents | Needs |
| --- | --- | --- |
| `scripts/ci/go.sh` | gofmt, vet and all Go tests | `HUSKY_TEST_DATABASE_URL` pointing to a disposable PostgreSQL. Fails if it is missing or if tests are skipped unexpectedly. |
| `scripts/ci/web.sh` | Documentation links, Vitest unit tests, type check and build | Node.js 22.22 or later (CI uses 26 LTS) |
| `scripts/ci/e2e.sh` | Playwright browser tests | `npm ci` and `npx playwright install chromium --only-shell` in `web/` |

In `web/` you can run `npm run test:unit` (which only finds `unit/*.test.ts`) and `npm test` (Playwright) separately. On macOS with the installed Chrome, a run once hung after its three workers had finished. If this happens, unset `PLAYWRIGHT_CHROMIUM_CHANNEL`, rerun with the bundled Chromium and confirm that the command exits. See the [RF02 diagnosis](../../tracking/devlog/RF02.md) (Traditional Chinese).

After all checks pass, `scripts/ci/image.sh` builds the images from `deploy/Dockerfile` and pushes them. GitLab does this on the default branch and tags, and GitHub on `main` and `v*` tags. The image tag is the full commit SHA, plus the tag name when a tag triggered the run. CI variables override the registry address and credentials.

Each package’s `contract_samples_test.go` generates samples of the API response fields in `web/tests/contracts/`, and the type check in `web.sh` compares them with the frontend types. After you change a response field, the Go test fails. Update the samples as it says and fix the types:

```bash
HUSKY_UPDATE_CONTRACTS=1 go test ./internal/... -run APIContract
cd web && npm run typecheck
```

### Language packs and server codes

Interface text is in `web/locales/<language>/`, and website text is in `site/locales/`. Chinese is the source. To add a language, copy the `en` folder, translate it and register it in the `manifest.json` next to it.

`npm run check:locales` compares the files, keys, parameters and plural forms of every language, and confirms that every server code has an English translation. `npm run build` runs it first. `npm run check:site-locales` checks the website text and runs in `web.sh`.

Fixed sentences that the backend sends to the interface are defined in [internal/message/catalog.go](../../../internal/message/catalog.go), each with its code and Chinese text. A test rejects Chinese sentences written anywhere else. After you add or change a sentence:

1. Run `HUSKY_UPDATE_CONTRACTS=1 go test ./internal/message` to update `web/tests/contracts/server-codes.json`.
2. Add a translation with the same name and parameter names to `web/locales/en/server.json`.
3. Decide flows by code only, never by comparing Chinese text. Don’t rename a code that is in use.

### Documentation languages

Every `README.md` is in English with a `README.zh-TW.md` beside it. English versions of other key documents are in `docs/en/` at the matching path. Update both in the same change. `node scripts/ci/docs.mjs` checks links, headings and language pairs, and runs in `web.sh`.

`scripts/ci/go.sh` runs the packages in sequence, because the PostgreSQL integration tests share one database and database-level operations would interfere with each other. To run batches in parallel on your machine, give each batch its own database and confirm that together they cover all tests.

The response contract fixtures of the GitLab adapter are in `internal/gitlab/testdata/contract/`.

Tests that need an external GitLab lab or a manual measurement may be skipped. They are listed in `scripts/ci/skipgate`. CI/CD variables override internal image and package proxies. Their names are in `.gitlab-ci.yml`.

## GitHub Pages demo

In the root of an isolated copy, run `npm --prefix web ci` and `./scripts/ci/pages.sh _site/husky`, which rebuilds the given directory. Serve the files with `python3 -m http.server 18764 --bind 127.0.0.1 --directory _site`. In another terminal, with Playwright’s Chromium installed, run the regression tests:

```sh
node web/qa/site-tabs.mjs http://127.0.0.1:18764/husky/
cd web
HUSKY_DEMO_URL=http://127.0.0.1:18764/husky/demo/ npm test -- tests/product-rail.spec.ts tests/pages-demo.spec.ts
```

The regular `npm run build` needs only the web directory and uses BrowserRouter and the real transport layer. Pages has its own `vite.demo.config.ts`, `tsconfig.demo.json` and HashRouter. Its build replaces the network layer with in-memory data and loads the [CC01 synthetic sample](../../api/control-center-cc01.json). Only the static website and the demo build are published. The browser tests check roles, reloads, both sidebar states, the bilingual tabs, interactions and the scope of requests.
