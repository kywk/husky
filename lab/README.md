# T11 local validation lab

English | [繁體中文](README.zh-TW.md)

GitLab CE, project runners, PostgreSQL 16 and a fake deployment service for Husky integration validation. GitLab keeps its data in its own bundled database, and a separate PostgreSQL container serves Husky.

For company LDAP sign-in, see [deployment settings](../docs/en/guides/user-guide.md#set-up-company-ldap-sign-in) and [isolated validation](../docs/en/guides/user-guide.md#validate-named-sign-in-in-a-lab).

## Start and operate

You need macOS or Linux with a local Docker Engine 28 or later, a Docker Compose version that supports `!reset`, and Python 3. The scripts use only the Python standard library. They prefer local images and download only what is missing. This lab was built with `gitlab/gitlab-ce:latest` (19.6.1), `postgres:16` and `gitlab/gitlab-runner:alpine-v19.6.1`. The first start waits up to 15 minutes for GitLab. [Docker Engine 28](https://docs.docker.com/engine/release-notes/28/) · [Compose merge](https://docs.docker.com/reference/compose-file/merge/)

```sh
python3 lab/lab.py up
python3 lab/lab.py smoke
python3 lab/lab.py status
```

`up` starts the containers and prepares the `husky` database. `smoke` creates the private project `root/husky-t11-smoke` and a project runner, then triggers one UAT pipeline through the API. The runner joins only the isolated network and mounts its own settings volume. Its container has `Privileged=false`, and jobs run as the `gitlab-runner` account. The shell executor is meant for trusted test projects on your machine.

| Service | Address on the host | Address on the lab network |
| --- | --- | --- |
| GitLab | `http://127.0.0.1:19881` | `http://gitlab` |
| PostgreSQL | `127.0.0.1:19882` | `postgres:5432` |
| Fake deployment | `http://127.0.0.1:19883` | `http://fake-deploy:8090` |

The default instance is `husky-t11-qa`. The active Compose settings, mount sources, records and credentials are in `~/.local/state/husky/t11/qa/`. The databases and settings of GitLab, the runners and PostgreSQL are in dedicated Docker volumes. You can operate the lab with the same commands from any checkout that contains `lab/`. `logs` shows recent output. Before `down`, stop any Husky API and QA project runners that you attached. `down` removes the instance’s containers and network and keeps the data.

| Path in the instance directory | Purpose |
| --- | --- |
| `settings.json` | Docker socket, images and host ports |
| `smoke.json` | Evidence of the last smoke run, without secrets |
| `qa.json` | QA provisioning list and credential paths |
| `qa-check.json` | Evidence that the QA network and schema work, for handoff |
| `secrets/gitlab-root-password` | Password of the GitLab web administrator `root` |
| `secrets/gitlab-provider-token` | API and Git token of the smoke project, valid for seven days |
| `secrets/gitlab-qa-token` | API token of the QA provisioning identity, valid for seven days |
| `secrets/postgres-password` | Password of the `husky` account in the `husky` database |
| `secrets/fake-deploy-token` | Bearer token of the fake deployment service |
| `deployments/` | Fake deployment evidence for each operation ID |

The scripts generate the credentials and store them in the instance directory with mode `0600`. Applications read the files they need at run time. `husky` owns its dedicated database and can create a schema for each QA case. To connect with `psql` on the host:

```sh
LAB_DIR="$HOME/.local/state/husky/t11/qa"
PGPASSWORD="$(cat "$LAB_DIR/secrets/postgres-password")" \
  psql -h 127.0.0.1 -p 19882 -U husky -d husky
```

For another instance, give it a name and free ports on the first `up`, and use the same `--instance` from then on. On the first start you can also choose a matching pair of versions with `LAB_GITLAB_IMAGE` and `LAB_RUNNER_IMAGE`.

```sh
LAB_GITLAB_PORT=19981 LAB_POSTGRES_PORT=19982 LAB_FAKE_PORT=19983 \
  python3 lab/lab.py --instance second up
```

## Create QA projects

```sh
python3 lab/lab.py qa-config
```

`qa-config` creates or reuses a short-lived PAT for `husky-qa` and prints the path of `qa.json`. In that list, `provision_token_file` points to the PAT. Processes on the host use `gitlab_url`, and containers use `gitlab_internal_url`. `postgres` has the connection fields and `password_file`, and `network` is the dedicated Docker network to join.

1. With the PAT, call `POST /api/v4/projects` to create a separate private project for each QA repo. Use the default personal namespace `husky-qa` and set `visibility=private`, `shared_runners_enabled=false`, `initialize_with_readme=true` and `default_branch=main`. [GitLab Projects API](https://docs.gitlab.com/api/projects/)
2. For each repo, call `POST /api/v4/projects/<project_id>/access_tokens` with Maintainer (`40`), the `api` and `write_repository` scopes, and an expiry date. Write each returned token to its own file with mode `0600`, and set the repo’s `credentialRef` through the product’s credential resolver. The QA list may record reference names and file locations. When you start Husky, list these references and the webhook references in `HUSKY_ALLOWED_SECRET_REFS`, and list the `host[:port]` of `gitlab_internal_url` (or of `gitlab_url` for processes on the host) in `HUSKY_GITLAB_ALLOWED_HOSTS`. [GitLab Project Access Tokens API](https://docs.gitlab.com/api/project_access_tokens/)
3. Run `python3 lab/lab.py qa-runner <project_id>`. This starts a separate runner container and settings volume, locked to that project. The JSON output has `project_id`, `runner_id` and the tag `husky-t11`. `qa-runner-down <project_id>` stops the container and keeps the registration.
4. Add the files below to each QA repo, following `ci_files` in `qa.json`. Set the listed masked CI variables in the isolated project, and let the QA preview branches read them.

| Source in the lab | Path in the QA repo |
| --- | --- |
| `lab/qa.gitlab-ci.yml` | `.gitlab-ci.yml` |
| `lab/smoke.gitlab-ci.yml` | `ci/husky-fake-deploy.yml` |
| `lab/validate-deployment.sh` | `ci/husky-validate-deployment.sh` |

| CI variable | Where the value comes from |
| --- | --- |
| `HUSKY_LAB_DEPLOY_TOKEN` | `fake_deploy_token_file` in `qa.json` |
| `HUSKY_RUNNER_TOKEN` | A temporary token for this QA run. It must match the runner setting of the Husky API |

## Attach the Husky API

Attach the QA container of the Husky API to the `network` in `qa.json` with the alias `husky-api`, listening on `0.0.0.0:8080` inside the container. You can add this Compose fragment to your QA settings. The host keeps using the loopback address, and test programs on the network can call the Husky API from their containers.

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

- **GitLab webhook.** Use `http://husky-api:8080/api/v1/hooks/gitlab/<connection>` and verify `X-Gitlab-Token` with the secret created for this QA run. Provisioning adds `husky-api:8080` to GitLab’s allowlist of local webhook destinations. [GitLab outbound request filtering](https://docs.gitlab.com/security/webhooks/)
- **Runner validation.** The QA job first calls `POST /api/v1/internal/deployments/{operationId}/validate` on `http://husky-api:8080`. It sends a bearer token with `projectId`, `runId`, `candidateRef`, `candidateSha`, `environment` and `artifactId`, and runs the fake deployment only after a `204`.
- **Husky container.** Reach GitLab at `http://gitlab` and the database at `postgres:5432`. If GitLab returns clone URLs with the host address, set `url.http://gitlab/.insteadOf` in the QA container to rewrite `http://127.0.0.1:19881/` to the internal address.

## Pipelines and evidence

Pipelines with `deploy_fake` start only from the API, a trigger or the web. Pass `HUSKY_OPERATION_ID`, `HUSKY_RUN_ID`, `HUSKY_CANDIDATE_SHA` and `HUSKY_ENVIRONMENT`, and optionally `HUSKY_ARTIFACT_ID`. A rollback also passes `HUSKY_DEPLOY_INTENT=rollback`. It then requires `HUSKY_ARTIFACT_ID`, and the job deploys only that existing artifact. Environment names use the ASCII characters GitLab allows: letters, digits, spaces, `_`, `-`, `.`, `/`, `$`, `{` and `}`, for example `UAT` or `dl5/uat-internal`. The candidate SHA must match what the pipeline checked out. UAT and the production release can use the same `sha256:<digest>` artifact ID for the same SHA. [GitLab CI/CD YAML](https://docs.gitlab.com/ci/yaml/#environmentname)

Find the pipeline with `name=husky:<operation_id>&source=api`, then check its variables. From `deployable.id` of the GitLab deployment, download `husky-deployment.json` and `artifact.txt` of that job. The JSON fields are `operation_id`, `run_id`, `candidate_sha`, `environment`, `artifact_id` and `artifact_sha256`. Artifacts are kept for 14 days. The fake deployment service stores evidence by operation ID. It returns `200` when the same evidence is sent again, and `409` when evidence for the same ID differs.

The results of the live validation are recorded in the instance directory.

| Validation | Steps and actual result | Evidence |
| --- | --- | --- |
| Dedicated containers and runner | Checked the Docker network, loopback ports, mount paths and permissions. `deploy_fake` finished under a non-root account. | `smoke.json` |
| GitLab deployment and artifact | Found the UAT pipeline by workflow name, downloaded the evidence and artifact of the same job and compared the digests. Sending the same evidence again returned `200`, and different evidence returned `409`. | `smoke.json` |
| Husky database | The PostgreSQL port on the host answered a protocol probe. The `husky` account read and wrote data and created a separate schema. The test transaction was rolled back. | `smoke.json`, `qa-check.json` |
| QA provisioning and internal traffic | A non-administrator PAT created a private QA project, the project runner came online and CI lint passed. A real GitLab push webhook reached a fake API on the internal network and got `201`, and the QA guard got `204` from the fake API. | `qa-check.json` |

Product-level T11 validation still follows AC-01 to AC-12 in the [product specification](../docs/en/requirements/spec.md).

## Separate route for DL5

`qa-lines-config` adds `husky-lines-api:8080` to the GitLab webhook allowlist of the given instance and creates `qa-lines.json` in the same instance directory. DL5 uses private projects named `husky-lines-qa/husky-dl5-*`, and `qa-lines-runner` creates project runners tagged `husky-lines`. The validation script starts its own `husky-lines-api` and `husky-lines-deploy`, and writes the fake deployment receipts to its evidence directory. See [DL5 validation](../scripts/qa/README.md#dl5-live-validation-of-multiple-release-lines).

To separate GitLab as well, create a `lines` instance on another set of loopback ports, if the host has the resources. Use `--instance lines` for every later `--check`, `--revision` and runner command.

```sh
LAB_GITLAB_PORT=19981 LAB_POSTGRES_PORT=19982 LAB_FAKE_PORT=19983 \
  python3 -B lab/lab.py --instance lines up
python3 -B lab/lab.py --instance lines qa-lines-config
python3 -B scripts/qa/dl5.py --instance lines --check
```
