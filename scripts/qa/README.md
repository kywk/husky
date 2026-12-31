# T11 integration validation

English | [繁體中文](README.zh-TW.md)

Start GitLab, a runner and PostgreSQL as described in the [lab guide](../../lab/README.md). Then run `lab/lab.py smoke` and `lab/lab.py qa-config` so that `~/.local/state/husky/t11/qa/` contains `smoke.json` and `qa.json`. The scripts need Python 3.12 or later and a local Docker Engine 28 or later.

```sh
python3 -B scripts/qa/t11.py --check
python3 -B scripts/qa/t11.py --revision HEAD
```

`--check` verifies the identity of the lab PAT, the dedicated Docker network, the PostgreSQL connection and the smoke record of the project runner. By default the script validates HEAD of the current checkout. It resolves `--revision` to a fixed commit, then builds the API and worker and takes the runner CI template from that commit. Each asynchronous check waits up to 240 seconds. Change this with `--timeout`.

Every run creates three new private projects named `husky-qa/husky-t11-*`, a runner for each, and one `t11_*` PostgreSQL schema. The API uses its own loopback port, and GitLab and the runners reach it at `husky-api:8080` on the lab network. Processes read secrets through lab credential references, and credentials for the new projects stay inside the processes and their containers. At the end the script stops the API, worker, project runners and loopback network it started. The projects, schema and runner registrations remain for investigation.

## Scenarios and evidence

1. Create a workspace and board through the product API, and create cards through the push webhook of a dedicated GitLab project. Check redelivered events, default and custom branch rules, and that local has no builds or pipelines.
2. Move the main repo from local through DEV, SIT and UAT. Verify that DEV cards update, that an old revision conflicts, that a list left empty is rebuilt, and that ordering within a column and the inherited upstream SHA are right. Compare the candidate SHA, digest and fixed ref with the GitLab pipeline, deployment, runner job and artifact file.
3. Produce a DEV success and a SIT conflict in the other repos. Check the summary of the same ticket across the three repos, the links to build details, and the empty result in another workspace.
4. Approve the UAT candidate, fast-forward main with the same SHA and artifact, and let the runner deploy PROD. Delete the test’s ticket branches and rewrite the project’s fixed ref, then compare the archived snapshot with the ticket summary and with the archive stored in PostgreSQL.

Each run prints an evidence directory outside the working tree. `evidence.jsonl` records the fixed commit, identifiers, SHAs, artifacts and the result of each check. `scenario_passed` means that the product API scenarios above finished. The deployments are real GitLab runner jobs that call the lab’s fake deployment service. Restarts, failed deployments, unverified states, permission boundaries and release drift are covered by module tests or controlled scenarios on the same product version. For the full scope, see the [T11 handoff](../../docs/tracking/handoff/T11.md) (Traditional Chinese).

Add `--with-ui` for the final walkthrough. The script builds `web/` from the same commit, starts Vite and Playwright, and checks UAT, the summary across three services, the SIT conflict, the archive and workspace switching against the real API. Results and screenshots go to the same evidence directory. Set `PLAYWRIGHT_CHROMIUM_CHANNEL=chrome` to use the installed Chrome, or install Playwright’s Chromium first. For the Node version, see `web/package.json`.

## DL5 live validation of multiple release lines

Use Python 3.12 or later and a host account that can reach the lab’s Docker socket and GitLab at 127.0.0.1, and read and write the lab state directory. DL5 reuses the isolated GitLab and PostgreSQL. It has its own `husky-lines-qa` namespace, runner, `dl5_*` schema, `husky-lines-api:8080` webhook and runner validation route. `husky-lines-deploy:8090` stores the fake deployment receipts of the run.

Run `qa-lines-config` the first time. It needs Docker permission to run `gitlab-rails runner` in the isolated GitLab container, and it prepares a short-lived PAT, `qa-lines.json` and the webhook allowlist entry. If the DL5 settings exist and the PAT is still valid, start from `--check`, which verifies the Docker network, GitLab identity and PostgreSQL connection.

```sh
docker info --format '{{.ServerVersion}}'
python3 -B lab/lab.py --instance qa qa-lines-config
python3 -B scripts/qa/dl5.py --instance qa --check
```

After the release line settings, engine and QA are merged, set `FINAL_SHA` to the full 40-character integration commit in a checkout of that version, and run the live validation once on that SHA. The script builds the API and worker and takes the runner fixtures from that commit. Each asynchronous check waits up to 240 seconds. Change this with `--timeout`.

```sh
PLAYWRIGHT_CHROMIUM_CHANNEL=chrome python3 -B scripts/qa/dl5.py --instance qa --revision "$FINAL_SHA" --with-ui
```

| Check | Steps and expected result |
| --- | --- |
| DL-02, DL-03 | Create a production line and an internal test line, and bring a ticket into the shared local column through a real GitLab push webhook. Assign it to DEV on both lines at once. There is still one source card, with two assignments. |
| DL-04 | Both lines share `dl5/dev-shared`. Compare the creation time of each GitLab pipeline with the finish time of the job before it, and check which line the shared target’s current version belongs to. |
| DL-05 | Dispatch the same candidate to `dl5/uat-public` and `dl5/uat-internal`. The runner downloads the original job’s artifact and compares it byte by byte and by SHA-256. The internal deployment fails on purpose after the comparison. Retry only that one through the product API. The production UAT keeps its original deployment operation, and resending the fan-out reuses the existing run. |
| DL-09 custom success branch | After `dl5/uat-internal` fails the first time, GitLab returns 404 for `deploy/qa-canary`. After the retry succeeds, that branch points to the candidate SHA. |

The script prints the evidence directory. `evidence.jsonl` stores SHAs, targets, pipelines, runner jobs, operation IDs, artifact digests and results. `deployments/` stores the fake deployment receipts of successful operations. The full scenario creates five GitLab pipelines and ends with `scenario_passed`. Credentials come from the lab’s private files, the container environment or masked variables in the test projects.

The template scenario uses two dedicated GitLab projects and runners. Both repos apply the same Staging template, and the second overrides the environment and success branch. The script compares each repo’s GitLab deployment, candidate SHA and actual branch, then reads both repos’ settings again.

```sh
python3 -B scripts/qa/dl5.py --instance qa --revision "$FINAL_SHA" --template-pair
```

At the end the script removes its API, worker, fake deployment container, runner and loopback network. The GitLab projects, runner registrations and PostgreSQL schema remain for investigation. To stop a runner by hand, use the DL5 project ID in the evidence. To work with a separate instance, see the [lab guide](../../lab/README.md#separate-route-for-dl5).

```sh
python3 -B lab/lab.py --instance qa qa-lines-runner-down "$DL5_PROJECT_ID"
```

## CC10 live validation of the control center

Use the dedicated `cc10-control` lab from a checkout of the final integration commit. It reuses the T11 project runner, inbound GitLab route and DL5 build queries. See [CC10 commands, evidence and rollback](../../docs/tracking/handoff/CC10-live.md) (Traditional Chinese).

## Two-replica HA validation

Prepare isolated caches and a disposable PostgreSQL 17 under `~/workspace/tests/husky/<task>/`, and set `HUSKY_TEST_DATABASE_URL`. The script builds the API and `scripts/qa/hadb` from one commit, starts two separate API processes on a random `ha_*` schema, each with its own port and private directory, and then runs the `TestHA*` cases with two replicas in one process.

```sh
python3 -B scripts/qa/ha.py --evidence ~/workspace/tests/husky/HA01/evidence
python3 -B scripts/qa/ha.py --evidence ~/workspace/tests/husky/HA10/evidence --strict
```

`report.json` lists PASS, GAP, FAIL or NOT_RUN and the responsible batch for each case. `timeline.jsonl` records process starts and stops, and `go-test.jsonl` keeps the raw Go events. By default only FAIL makes the exit code non-zero. With `--strict`, GAP fails too. At the end the script stops its processes and deletes the schema. `--keep` keeps the schema for investigation. For the cases and gaps, see the [HA01 record](../../docs/tracking/devlog/HA01.md) (Traditional Chinese).
