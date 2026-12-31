# Deploy, back up, upgrade and roll back

English | [繁體中文](README.zh-TW.md)

Run PostgreSQL, the API (which serves the web interface) and the worker on one host with Docker Compose. The plugin worker is optional. The plugin runner needs its own host; see [Runner host](runner/README.md). Run every command below in `deploy/`. For the meaning of each startup variable, see the [governance contract](../docs/en/api/governance.md#startup-settings) and the [user guide](../docs/en/guides/user-guide.md).

| File | Contents |
| --- | --- |
| `Dockerfile` | The default target is the service image. It runs as a non-root user (UID 10001) and contains `git`, `husky-api`, `husky-worker`, `husky-plugin-worker`, `husky-session` and `husky-config`. `--target runner` builds the plugin runner image. |
| `compose.yaml` | `postgres`, `api` and `worker`. `--profile plugins` also starts `plugin-worker`. Data lives in the `postgres` and `artifacts` volumes. |
| `runner/` | Compose file, environment template and guide for the plugin runner host. |
| `.env` (from `.env.example`) | Image version, database password and published address. |
| `husky.env` (from `husky.env.example`) | Startup settings and secrets for the API and worker. |
| `secrets/` | Mounted read-only at `/etc/husky/`: LDAP bind password, CA, webhook signing keys and plugin machine endpoint credentials (`secrets/plugins/`). |

`.env`, `husky.env`, `secrets/` and `backups/` are excluded from version control. Restrict who can read them on the host.

## Manual release tool for a single host

Use Python 3.9 or later in this directory, with a Docker Compose version that supports `config --format json` and `up --wait --wait-timeout`. The tool covers the default project name `husky`, the three services, LDAP and a versioned image that can be pulled. First confirm the Docker context, project name, existing volumes and target host. Never mix it with another instance of the same name. For locally built images, plugins, HA, other project names or override files, follow the matching section below instead.

1. For a new installation, complete steps 1 to 3 of the next section. Keep the template’s fields, set both environment files to mode 0600, and use a database password of at least 16 letters and digits, for example from `openssl rand -hex 32`. For an existing database, changing the environment file alone does not change the password. Prefer pinning the image by digest, and remove example addresses and placeholders. For a named bind, put the password file directly in `secrets/`. Never put secrets on the command line.
2. Run `python3 release.py check` (the default when no argument is given). It parses the Compose configuration in memory and checks file permissions, the set of services, the version format, basic LDAP requirements and whether allowlisted references have values. It ignores `HUSKY_*` and `COMPOSE_*` from the calling shell and reads only the given Compose file and the two environment files, so avoid references to outside variables. The check does not pull images or connect to the database or LDAP, and it can’t prove that credentials, UID permissions or backups are valid.
3. For an upgrade, first complete steps 1 to 4 of [Upgrade](#upgrade), isolate traffic and drain running work. Then stop writes and take a [backup](#back-up), skipping the restart. Continue only when you know the backup can be restored. Don’t change settings during the operation.
4. Run `python3 release.py apply` by hand instead of starting the services yourself. It repeats the check, pulls the API and worker images, starts all services, waits up to 180 seconds for them to become healthy, then probes `/readyz` for both roles from inside the containers. Startup applies migrations automatically, and the worker may dispatch immediately. On failure it returns a non-zero code. Some services may already be updated, and nothing is rolled back automatically.
5. Run `python3 release.py health` to recheck the settings and readiness. Also run `docker compose ps` and `docker compose exec -T api husky-config check`. Through the proxy, test sign-in, confirm that an unauthorized account is refused and download an existing artifact before you restore traffic. To diagnose problems, read `docker compose logs --tail 60 api worker` on a controlled terminal. Don’t share raw logs or the full Compose configuration.

If the update fails, keep traffic isolated and stop dispatching. Check which migrations were applied and which pipelines are running, then use [Roll back](#roll-back) to decide whether the versions are compatible. If they are, switch to the original image with compatible settings and repeat `apply` and step 5. If not, keep everything as it is. First rehearse the [restore](#restore) in an isolated environment with the old version and the matching database, artifacts and keys. Switch only when you accept the data loss and have checked the external state. Never roll back with `down -v`.

To run the tool’s own test, use `python3 -B scripts/ci/test_release.py -v` in the repository root. It uses synthetic settings and the real Compose parser, and intercepts pulls, starts and commands inside containers. The `deploy-check` job in GitLab runs only this test.

## Install

1. Get an image. Use a version published by CI, or build one from the repository root: `docker build -f deploy/Dockerfile -t husky:local .`.
2. Create the settings files and replace every placeholder.

   ```sh
   cp .env.example .env
   cp husky.env.example husky.env
   mkdir -p secrets backups
   chmod 600 .env husky.env
   ```

3. Set the directory connection, group and service account as described in [Company LDAP or AD](#company-ldap-or-ad). Make sure UID 10001 can read the password file.
4. Start the services and confirm that all three are `healthy`. The API and worker apply migrations when they start.

   ```sh
   docker compose up -d
   docker compose ps
   docker compose exec api husky-config check
   curl -fsS http://127.0.0.1:8080/healthz
   ```

5. Set up a TLS reverse proxy that forwards to `127.0.0.1:8080`. [LDAP sign-in](../docs/en/guides/user-guide.md#set-up-company-ldap-sign-in) requires `HUSKY_PUBLIC_BASE_URL` to use HTTPS.

### Company LDAP or AD

Set the following in `husky.env`. For every field, see [LDAP environment variables](../docs/en/api/session.md#ldap-environment-variables).

- Set `HUSKY_AUTH_MODE=ldap`, and set `HUSKY_PUBLIC_BASE_URL` to the HTTPS address that browsers use, including any subpath.
- Set `HUSKY_LDAP_URL` to `ldaps://directory.example:636`, or to `ldap://directory.example:389` with `HUSKY_LDAP_STARTTLS=true`. The host name must match the certificate. Put the company CA in PEM format at `secrets/ldap-ca.pem` and set `HUSKY_LDAP_CA_FILE=/etc/husky/ldap-ca.pem`.
- Limit the user search with `HUSKY_LDAP_BASE_DN`. The defaults suit OpenLDAP: search by uid and identify users by entryUUID. For AD, set `HUSKY_LDAP_USER_FILTER='(&(objectClass=user)(!(objectClass=computer))(sAMAccountName=%s))'` and `HUSKY_LDAP_USER_ID_ATTR=objectGUID`.
- Set `HUSKY_LDAP_REQUIRED_GROUP_DN` to restrict sign-in to one group. If the directory has no memberOf attribute, also set `HUSKY_LDAP_GROUP_BASE_DN` and `HUSKY_LDAP_GROUP_FILTER` as shown in the example. Remove the group restriction and set `HUSKY_LDAP_ALLOW_ANY_USER=true` only when you intend to admit every account that authenticates.
- Set `HUSKY_LDAP_BIND_DN` to a service account that can read only the users, attributes and groups it needs. Store its non-empty password in `secrets/ldap-bind-password` and set `HUSKY_LDAP_BIND_PASSWORD_FILE=/etc/husky/ldap-bind-password`. If the directory allows anonymous queries, remove both settings.

On a Linux host, run the commands below. The check accepts only a regular password file with mode 0400 or 0600, and UID 10001 must be able to enter its parent directories.

```sh
sudo chown 10001 secrets/ldap-bind-password
sudo chmod 400 secrets/ldap-bind-password
```

`husky-config check` first verifies the LDAP settings, TLS handshake and service account bind, then checks the database against the allowlists. It never prints the password. Before you go live, also test the real search, password and group checks with one account that should be admitted and one that should be refused.

### Check against a local OpenLDAP

Complete installation steps 1 and 2 in a separate test copy of `deploy/`, using test settings only. The template verifies the bind with the admin account of the [OpenLDAP test image](https://github.com/osixia/docker-openldap/blob/v1.5.0/README.md) and creates no users or groups. The directory is reachable only inside the Compose network. This example needs Linux, OpenSSL 1.1.1 or later and Docker Compose.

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
lab_compose up -d --wait openldap api  # the API applies database migrations on startup
# Run this after the directory has initialized. It should report that the LDAP check
# passed (「LDAP 檢查通過」), followed by the allowlist result.
lab_compose exec api husky-config check
# Run this only to delete the test data.
# lab_compose down -v
```

### Network and paths

- By default the API listens only on `127.0.0.1:8080` of the host. If the proxy runs on another host, set `HUSKY_HTTP_BIND` to an internal address.
- The management port `9090` is not published on the host. A metrics collector must join the same Compose network.
- If CI uploads artifacts, the proxy’s request size limit must be larger than `HUSKY_ARTIFACT_MAX_BYTES`.
- To serve Husky under a subpath such as `/husky/`, build a separate image with `docker build -f deploy/Dockerfile --build-arg HUSKY_WEB_BASE=/husky/ -t husky:local .` and have the proxy strip the `/husky` prefix.

## Back up

Back up the database and artifacts in the same downtime window so that they match.

```sh
stamp=$(date +%Y%m%d-%H%M%S)
docker compose stop api worker  # also stop plugin-worker if plugins are enabled
docker compose exec -T postgres pg_dump -U husky -d husky -Fc > "backups/husky-$stamp.dump"
docker compose run --rm --no-deps -T api tar -C /var/lib/husky/artifacts -czf - . > "backups/artifacts-$stamp.tgz"
docker compose start api worker
```

Also save `.env`, `husky.env` and `secrets/`. Without `HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY`, the GitLab tokens in the database can’t be decrypted and must be entered again one by one. Keep this key apart from the database backup.

### Restore

Restoring overwrites the current data. Replace `TIMESTAMP` with the one in your backup’s file name.

```sh
docker compose stop api worker
docker compose exec -T postgres dropdb -U husky --force husky
docker compose exec -T postgres createdb -U husky husky
docker compose exec -T postgres pg_restore -U husky -d husky --exit-on-error < backups/husky-TIMESTAMP.dump
docker compose run --rm --no-deps -T api sh -c 'find /var/lib/husky/artifacts -mindepth 1 -delete && tar -C /var/lib/husky/artifacts -xzf -' < backups/artifacts-TIMESTAMP.tgz
docker compose up -d
```

Deployments, approvals and releases made after the backup are missing from the restored data, although the pipelines and main branch in GitLab have moved on. If anything was deployed after the backup, disable the sources of automatic deployment and compare with GitLab before you start the worker. Otherwise it may dispatch again from the old state.

## Upgrade

**Migrations only move forward. There are no downgrade scripts.** Always back up first.

1. Read the release notes for the version and add any new required variables.
2. Record the current `HUSKY_IMAGE` and the migrations already applied:

   ```sh
   docker compose exec -T postgres psql -U husky -d husky -Atc 'SELECT name FROM schema_migrations ORDER BY name'
   ```

3. Set `HUSKY_IMAGE` in `.env` to the new version and run `docker compose pull api worker`. Skip the pull for a locally built image.
4. Use the new image to check the LDAP connection and service account bind, and to confirm that the allowlists cover every reference in the database. If something is missing, add it to `husky.env` before you continue.

   ```sh
   docker compose run --rm api husky-config check
   ```

5. Stop the old version, take a [backup](#back-up) without the final `start`, then start the new version:

   ```sh
   docker compose up -d
   docker compose ps
   ```

### Settings required when upgrading from early versions

| Setting | If it is missing |
| --- | --- |
| `HUSKY_GITLAB_ALLOWED_HOSTS` | All GitLab connections are refused, so syncing, builds and deployments stop. |
| `HUSKY_ALLOWED_SECRET_REFS` | All `env:` credential and webhook references are refused. |
| `HUSKY_LDAP_REQUIRED_GROUP_DN` or `HUSKY_LDAP_ALLOW_ANY_USER=true` | The API doesn’t start in named sign-in mode. |

Anyone in the middle of signing in during the upgrade has to start again.

## Roll back

Set `HUSKY_IMAGE` in `.env` back to the previous version and run `docker compose up -d`. This does not undo changes to the database schema.

| This upgrade | What to do |
| --- | --- |
| Added no migrations (the list from step 2 is unchanged) | Switch the image back. Data and artifacts stay. |
| Added migrations that the release notes mark as compatible with the old version | Switch the image back. |
| Added migrations without that note | Restore the backup taken before the upgrade, then start the old version. Data written after the upgrade is lost. |

When an old version starts, it applies only the migrations it is missing. It doesn’t detect a newer schema, so starting successfully does not prove that it is compatible.

`0047_control_center_history` is compatible with the old version, so switching the image back is enough. It adds columns, tables and triggers, and folds existing successful deployments into them in the same transaction. Writes to deployment records pause while it runs. On a local machine 20,000 records took about 1 second. The actual time depends on your data and hardware.

`0048_message_codes` is compatible with the old version, so switching the image back is enough. It adds nullable columns and functions, and appends columns to existing views without rewriting data. If the old version updates only the Chinese text, a code that no longer matches the text is ignored and the interface shows the original sentence.

## Before you go live

Validation on live systems is not complete yet. Before a production rollout, work through the [release conditions](../docs/tracking/deploy-readiness.md) (Traditional Chinese) in an isolated environment.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The API keeps restarting | Read `docker compose logs api`. Common causes are placeholders left in place, no required group, or an unreadable LDAP bind password file. |
| An internal GitLab certificate isn’t trusted | Set `SSL_CERT_FILE` and `GIT_SSL_CAINFO` in `husky.env`. |
| You need to suspend a user | `docker compose exec api husky-session disable <user-uuid>` |
| Connections fail after changing the database password | `HUSKY_POSTGRES_PASSWORD` applies only when the database is first initialized. Run `ALTER USER husky` in the database. |

## Optional: follow-up flows for workspaces

All plugin switches are off by default. Back up PostgreSQL first, then start the new API in an isolated environment to apply the added migrations. The regular worker needs no Docker permissions. The service image also contains `husky-plugin-worker`, which runs as a separate process with the same `HUSKY_DATABASE_URL`. Never mount the Docker socket into the API, a worker or a plugin container.

Every variable below takes the `HUSKY_PLUGINS_` prefix. Boolean settings accept only `true`. Shared settings must be identical on the API and the plugin worker, and take effect after a restart.

| Setting | Purpose |
| --- | --- |
| CATALOG, DESIGN | Turn on the catalog and editing. PLATFORM_SUBJECTS lists the identity IDs of platform administrators, separated by commas. Assign people through workspace grants first |
| POOLS, RUNNERS | A list of pool IDs, and a JSON object that maps each runner client certificate’s fingerprint (`sha256:` plus the lowercase hex digest of its DER form) to a pool ID. Required on both the API and the worker |
| ADDR, CERT, KEY, CA | Listening address, server certificate, private key and client CA of the plugin worker. Limit it to the machine network. It uses mutual TLS 1.3 |
| REGISTRIES, SCRATCH | Allowed registry hosts, and an absolute private scratch path for the worker. Also give it the existing `HUSKY_ARTIFACT_DIRECTORY` read-only, plus the GitLab connection and read access |
| MANUAL | Allows synthetic test runs, manual dispatch and retries. Verify isolation and leases first |
| OBSERVE, SINCE, AUTOMATIC | Observation needs an explicit RFC 3339 start time. Turn on observation alone first and inspect plugin_events. Each minute scans the last ten minutes, and startup and every hour run a full catch-up, always from the start time onward. Shadow events are not dispatched later |
| OUTBOUND, DESTINATIONS, OUTBOUND_REFS, OUTBOUND_IPS | Outbound delivery has its own switch. Lists of full HTTPS URLs, `env:NAME` references and approved public IPv4 addresses, separated by commas. Also list each NAME in `HUSKY_ALLOWED_SECRET_REFS`, and give the value only to the plugin worker. Keep it off until validated |
| QUOTA_BYTES, HOUSEKEEPING | Platform storage limit. If unset and the workspace value is 0, there is no limit. Preview cleanup by hand before you turn on daily cleanup. It checks each workspace’s local time every 15 minutes and succeeds at most once a day from 02:00 |

### Start the plugin worker

`plugin-worker` in `compose.yaml` belongs to the `plugins` profile and shares `husky.env` with the API. The machine endpoint address, certificate paths and scratch directory are already set there, and regular artifacts are mounted read-only.

1. Put the machine endpoint certificates in `secrets/plugins/`. UID 10001 must be able to read them, for example after `sudo chown 10001 secrets/plugins/*.pem && sudo chmod 400 secrets/plugins/server-key.pem`.

   | File | Contents |
   | --- | --- |
   | `server.pem`, `server-key.pem` | Server certificate and private key of the plugin worker. The host name must match `HUSKY_RUNNER_WORKER` on the runner. |
   | `runner-ca.pem` | The CA that signs runner client certificates. |

2. Set the plugin variables above in `husky.env`, at least `CATALOG`, `POOLS`, `RUNNERS` and `REGISTRIES`. The end of `husky.env.example` has a template.
3. If the runner is on another host, set `HUSKY_PLUGINS_BIND` in `.env` to the address on the machine network, and use a firewall so that only runners can connect. The machine endpoint needs TLS passthrough. Don’t put it behind a proxy that terminates TLS or resends POST requests.
4. Start it and check its status. `/readyz` checks the database and the machine endpoint certificates, and the health check uses it.

   ```sh
   docker compose --profile plugins up -d
   docker compose ps plugin-worker
   ```

From then on, add `--profile plugins` to every `pull`, `up`, `stop` and `start`, or set `COMPOSE_PROFILES=plugins` in `.env`. Otherwise the plugin worker won’t be upgraded, started or stopped with the other services. Include `secrets/plugins/` in your backup. The `plugin-scratch` volume holds only temporary data and needs no backup.

### Plugin runner

The runner goes on a separate Linux Docker host. Its image is `$HUSKY_IMAGE/runner`, or build it with `--target runner`. For host requirements, why it needs its permissions, installation, draining, updates and orphan recovery, see [Runner host](runner/README.md).

Only one process may use a work directory. On restart it checks the ownership marker, container labels and output mounts before it reclaims anything. If a check fails, keep everything as it is. To stop dispatch in an emergency, turn off OUTBOUND, AUTOMATIC and MANUAL, then drain the nodes. Leave CATALOG on so that history stays readable. Watch claimed work until it ends or becomes unverified, and don’t resend anything until you have checked the receiver’s records. For all limits, see the [integration handoff](../docs/tracking/handoff/PL-integration.md) (Traditional Chinese).

## Optional: high availability (HA)

`HUSKY_HA_ENABLED` is off by default, and a single-host Compose setup behaves as before. For multiple replicas, your infrastructure must provide load balancing, one shared PostgreSQL, a shared POSIX directory for regular artifacts, time sync and an mTLS endpoint. The named volumes in this Compose file don’t prove that storage is shared across hosts. See the [HA requirements](../docs/requirements/service-ha.md) (Traditional Chinese) and the [HA contract](../docs/en/api/service-ha.md).

| Setting | Applies to | Purpose |
| --- | --- | --- |
| `HUSKY_HA_ENABLED=true` | All roles | Turns on HA. The API refuses `HUSKY_EMBEDDED_WORKER=true`, and background work moves to separate workers |
| `HUSKY_HA_MIGRATION_OWNER=true` | Exactly one replica | Only this replica applies migrations. Until the schema is complete, `/readyz` on the others returns `schema_pending` |
| `HUSKY_REPLICA_ID` | All roles | Replica name (letters, digits and `_.-`, up to 64 characters), shown in `/readyz`, structured logs and artifact probes |
| `HUSKY_HA_DRAIN_DELAY` | All roles | How long a replica stays alive but not ready after SIGTERM. The default is 5s. It must exceed the load balancer’s health check interval |
| `HUSKY_ARTIFACT_ROOT_ID` | API, worker | Contents of `.husky-artifact-root` in the shared artifact root. Required for HA. A mismatch or missing file stops startup. If it becomes invalid while running, writes, cleanup and downloads stop |
| `HUSKY_TRUSTED_PROXIES` | API | CIDRs of the proxies allowed to supply `X-Forwarded-For`. For any other source, only the TCP address is used |
| `HUSKY_METRICS_ADDR` | Worker, plugin worker | Management port that serves `/healthz`, `/readyz` and `/metrics` |

The load balancer uses `/readyz` to decide whether a replica can take requests, and `/healthz` to decide whether the process is alive. When `/readyz` returns 503, `code` is `draining`, `database_unavailable`, `schema_pending`, `artifact_root_unavailable`, `artifact_root_divergent` or `machine_tls_unavailable`. The machine endpoint needs end-to-end mTLS passthrough over TCP. Don’t use a proxy that resends POST requests.

### Go live

1. Take a backup and verify a restore in an isolated environment. Record the version, pending work and work in progress. Create `.husky-artifact-root` in the shared directory (file mode 0600, directory mode 0700) with the same contents as each replica’s `HUSKY_ARTIFACT_ROOT_ID`. Then move existing artifacts in, comparing the digest of every file.
2. With HA still off, upgrade all services and runners, applying 0044 to 0046 (which only add tables) and 0047 (see [Roll back](#roll-back)). Drain plugin work in progress: turn off `HUSKY_PLUGINS_AUTOMATIC` and `MANUAL`, drain the nodes through the platform API, and wait for `active` in `GET /api/v1/platform/plugins/queue` to reach zero.
3. When all replicas have the same settings, set `HUSKY_HA_MIGRATION_OWNER=true` on one and `HUSKY_HA_ENABLED=true` on all. Restart them one at a time, and open traffic and claiming only after `/readyz` returns 200.
4. Verify that each replica can leave: send SIGTERM, confirm that the replica turns to 503 and the load balancer stops sending it traffic, and that the others handle new webhooks, queries and runner lease renewals.

### Return to one replica

First isolate new traffic and stop dispatching new plugin work, and let claimed runners finish renewing and reporting. Work that can’t be drained becomes unverified under the expiry rules, and unknown work is never dispatched again. Keep the new data, receipts, shared directory and added schema. Scale down to one replica, turn off HA, and verify queries and deduplication before you resume. The old version can read the added tables. If it can’t read the new data, stay on the new version with one replica and fix the problem. Don’t overwrite the data with an old snapshot.

### Operational queries

Platform administrators can call `GET /api/v1/platform/plugins/queue` to see why work is queued and how much is unverified. `items[].reason` is, in order of precedence, `dispatch_paused`, `no_runner_binding`, `no_compatible_node`, `nodes_draining`, `nodes_offline`, `workspace_concurrency_full`, `retry_backoff`, `nodes_busy` or `waiting_for_claim`. `summary` has `queued`, `oldestQueuedAt`, `active`, `unknown`, `pendingReceipts`, `offlineNodes` and `drainingNodes`. Every call on the machine channel writes one structured `plugin machine call` log entry, linked by `replica`, `runId`, `generation`, `runner` (fingerprint prefix) and `status`, without contents or credentials. For the validation scripts, see [Two-replica HA validation](../scripts/qa/README.md#two-replica-ha-validation).
