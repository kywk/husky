# Plugin runner host

English | [繁體中文](README.zh-TW.md)

The runner executes the step containers of workspace plugins on a dedicated Linux Docker host. It claims work from the plugin worker over mutual TLS. For the server settings and switches, see the [deployment guide](../README.md#optional-follow-up-flows-for-workspaces). Run every command below in `deploy/runner/` on this host.

| File | Contents |
| --- | --- |
| The `runner` target of `../Dockerfile` | The image contains `husky-plugin-runner` and the Docker CLI, and runs as root. |
| `compose.yaml` | One `runner` service that mounts the Docker socket, work directory and certificates. |
| `.env` (from `.env.example`) | Image version, worker address, pool ID, capacity, work directory and registry allowlist. |
| `certs/` | Mounted read-only at `/etc/husky-runner/`. Contains `client.pem`, `client-key.pem` and `worker-ca.pem`. |

`.env` and `certs/` are excluded from version control.

## Host requirements

- A Linux host with a local daemon of Docker Engine 25 or later. Step containers use `bind-recursive=disabled`. A remote `DOCKER_HOST` and rootless daemons are not supported.
- The host runs nothing but the runner. Mounting the Docker socket is equivalent to root access on the host, so don’t share it with Husky services, GitLab Runner or other workloads.
- The daemon must be able to enforce CPU, memory and pids limits (cgroup v2). If it warns about resource limits, the runner treats isolation as unavailable and fails the step.
- Mount propagation of the host’s root directory must be shared, which is the default on systemd hosts. Check that `findmnt -o TARGET,PROPAGATION /` prints `shared`.
- The runner must reach the plugin worker’s machine endpoint and the registries listed in `HUSKY_RUNNER_REGISTRIES`. The step containers themselves have no network.
- The host clock must be in sync with the server, because leases expire by platform time.

### Why the container needs these permissions

For each step, the runner mounts a size-limited tmpfs inside the work directory as the output area, then asks the host daemon to create the step container and bind that path. A containerized runner therefore needs everything below. If one item is missing, the runner treats isolation as unavailable:

| Setting | Reason |
| --- | --- |
| `/var/run/docker.sock` | The host daemon creates and removes the step containers. |
| Work directory mounted at the same path with `rshared` | The daemon resolves bind sources as host paths, and the tmpfs that the runner mounts must propagate to the host to be visible. |
| `SYS_ADMIN`, `apparmor:unconfined` | Needed to `mount` and `umount` the tmpfs. Docker’s default AppArmor profile forbids mount. |
| `DAC_OVERRIDE`, `FOWNER`, `CHOWN` | Read and clean up output files that steps write as UID 65534. |

Don’t use `privileged` instead. The Compose file drops all other capabilities and sets `no-new-privileges`.

## Install

1. Create a client certificate for the runner. The CA that signs it must be the plugin worker’s `runner-ca.pem`. Then compute the fingerprint:

   ```sh
   openssl x509 -in client.pem -outform der | sha256sum | awk '{print "sha256:" $1}'
   ```

   Add the fingerprint and pool ID to `HUSKY_PLUGINS_RUNNERS` on the server. In the platform overview, register the fingerprint, platform (`linux/amd64` or `linux/arm64`, matching the host), capacity and pool. Finally, bind the same pool on the workspace’s Docker images page.

2. Create the work directory and add the certificates. The work directory can’t be a symbolic link, and its path can’t contain spaces or commas.

   ```sh
   sudo install -d -o root -g root -m 0700 /srv/husky-runner/work
   cp .env.example .env
   mkdir -p certs
   cp /path/to/client.pem /path/to/client-key.pem certs/
   cp /path/to/worker-ca.pem certs/      # the CA that signed the plugin worker’s server certificate
   chmod 600 .env certs/client-key.pem
   ```

3. Edit `.env`:
   - Pin `HUSKY_RUNNER_IMAGE` to the same version as the services.
   - Set `HUSKY_RUNNER_WORKER` to the worker’s HTTPS origin. The host name must match the worker’s server certificate.
   - `HUSKY_RUNNER_POOL` and `HUSKY_RUNNER_CAPACITY` must match what you registered on the platform.
   - `HUSKY_RUNNER_REGISTRIES` must match `HUSKY_PLUGINS_REGISTRIES` on the server.

4. Start the runner and confirm that it claims work:

   ```sh
   docker compose up -d
   docker compose ps
   docker compose logs runner
   ```

   No error messages means that it is polling normally. To confirm on the server, read the plugin worker’s structured log. Every claim leaves a `plugin machine call action=claim` entry with the fingerprint prefix in `runner=`, and `status=204` when there is no work.

### Build the image yourself

Run this in the repository root. The runner image must match the host’s platform. Add `--platform linux/amd64` when you build for another architecture.

```sh
docker build -f deploy/Dockerfile --target runner -t husky-runner:local .
```

CI also publishes `$HUSKY_IMAGE/runner:<tag>` with the same tag as the service image.

### Run without a container

To run the runner directly on the host, copy the executable out of the image and run it as root under systemd or another process manager. The host needs the Docker CLI. Use the same arguments as `command` in `compose.yaml`.

```sh
id=$(docker create husky-runner:local) && docker cp "$id:/usr/local/bin/husky-plugin-runner" . && docker rm "$id"
```

## Update and stop

SIGTERM interrupts running steps, so drain the node before you update or shut down:

1. Set the node to draining in the platform overview or through the platform API.
2. Wait until `active` in `GET /api/v1/platform/plugins/queue` lists no work on this node.
3. Change `HUSKY_RUNNER_IMAGE` in `.env` and run `docker compose pull && docker compose up -d`.
4. Turn off draining for the node.

To roll back, set `HUSKY_RUNNER_IMAGE` to the previous version and repeat these steps.

## Recovery after a restart, and troubleshooting

Only one runner process may use a work directory, enforced by a file lock. Don’t use `--scale` or let two services share a directory.

When the runner starts, it first reclaims steps left over from the last run. It uses the `.runner-owner` marker to find subdirectories whose names start with `husky-`, checks the container label `husky.pluginrunner=true` and the output mount, then removes the container, unmounts the tmpfs and deletes the directory. If any check fails, the runner refuses to start and Compose keeps retrying. Keep everything as it is, compare `docker ps -a --filter label=husky.pluginrunner=true` with `findmnt -R "$HUSKY_RUNNER_DIR"`, and resolve it by hand.

| Symptom | What to check |
| --- | --- |
| `invalid private base directory` | The work directory is missing, isn’t a directory or doesn’t have mode 0700, or the path in `.env` differs from the host. |
| `unsupported runner path` | The path contains a space, comma or backslash, or is not valid after symbolic links are resolved. |
| Exits right after starting with `resource temporarily unavailable` | Another runner holds the lock on the same work directory. |
| A step fails with `isolation_unavailable` | `SYS_ADMIN` is missing or AppArmor restricts it, the work directory isn’t mounted with `rshared`, the daemon is too old, or the daemon warns about resource limits. |
| The worker logs `tls: bad certificate` | `worker-ca.pem` isn’t the CA that signed the worker’s certificate, the worker’s host name doesn’t match its certificate, or the runner’s certificate wasn’t signed by `runner-ca.pem`. |
| The worker logs `action=claim status=409` | The fingerprint isn’t in `HUSKY_PLUGINS_RUNNERS`, or the API and plugin worker have different settings. |
| Always `status=204` while work is queued | Look up `reason` in `GET /api/v1/platform/plugins/queue`. `no_runner_binding` means that no pool is bound to the workspace’s image. `no_compatible_node` means that the registered platform, pool or capacity doesn’t match the runner. `nodes_draining` means that the node is still draining. |
