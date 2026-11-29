"""Bootstrap a private project and verify its GitLab deployment evidence."""

import base64
import hashlib
import json
import secrets
import socket
import struct
import time
from contextlib import contextmanager
from datetime import date, datetime, timedelta, timezone
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener

from lab import SOURCE, write_private


PROJECT_PATH = "root/husky-t11-smoke"
RUNNER_TAG = "husky-t11"
DEPLOY_TOKEN = "HUSKY_LAB_DEPLOY_TOKEN"
DEPLOYMENT_FILE = "husky-deployment.json"


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class HTTP:
    def __init__(self, base, headers):
        self.base = base
        self.headers = headers
        self.opener = build_opener(ProxyHandler({}), NoRedirect())

    def request(self, method, path, data=None, *, allowed=(200,)):
        body = json.dumps(data).encode() if data is not None else None
        request = Request(self.base + path, body, self.headers, method=method)
        if body is not None:
            request.add_header("Content-Type", "application/json")
        try:
            with self.opener.open(request, timeout=20) as response:
                status, content = response.status, response.read()
        except HTTPError as error:
            status, content = error.code, error.read()
        except URLError as error:
            raise ValueError(f"無法連線 {method} {path}（{error.reason}）。") from error
        if status not in allowed:
            raise ValueError(f"{method} {path} 回傳 HTTP {status}，預期 {allowed}。")
        return status, content

    def get(self, path):
        return json.loads(self.request("GET", path)[1])

    def post(self, path, body):
        return json.loads(self.request("POST", path, body, allowed=(201,))[1])


def gitlab_rails(lab, ruby):
    lab.compose("exec", "-T", "gitlab", "gitlab-rails", "runner", "-e", "production", "-",
                input=ruby, capture=True, timeout=120)


@contextmanager
def bootstrap_api(lab, *, configure_t11=True):
    settings_code = """
settings = ApplicationSetting.current
settings.with_lock do
  allowlist = (Array(settings.outbound_local_requests_whitelist) + ['husky-api:8080']).uniq
  settings.update!(signup_enabled: false, enabled_git_access_protocol: 'http',
    allow_local_requests_from_web_hooks_and_services: false, outbound_local_requests_whitelist: allowlist)
end
""" if configure_t11 else ""
    raw_token = "glpat-" + secrets.token_urlsafe(32)
    ruby = settings_code + f"""
user = User.find_by_username!('root')
token = user.personal_access_tokens.build(name: 'Husky T11 Bootstrap', scopes: %w[api create_runner], expires_at: Date.current + 1)
token.set_token({json.dumps(raw_token)})
token.save!
"""
    gitlab_rails(lab, ruby)
    api = HTTP(lab.gitlab_url + "/api/v4", {"PRIVATE-TOKEN": raw_token})
    try:
        yield api
    finally:
        api.request("DELETE", "/personal_access_tokens/self", allowed=(204,))


def prepare_project(api, lab):
    status, content = api.request("GET", f"/projects/{quote(PROJECT_PATH, safe='')}", allowed=(200, 404))
    if status == 200:
        project = json.loads(content)
    else:
        project = api.post("/projects", {
            "name": "husky-t11-smoke", "visibility": "private", "initialize_with_readme": True,
            "default_branch": "main", "shared_runners_enabled": False, "auto_devops_enabled": False,
        })
    if project["visibility"] != "private" or project["shared_runners_enabled"]:
        raise ValueError(f"{PROJECT_PATH} 須維持私有且停用實例 Runner。")
    path = f"/projects/{project['id']}"

    file = f"{path}/repository/files/{quote('.gitlab-ci.yml', safe='')}"
    fixture = (SOURCE / "smoke.gitlab-ci.yml").read_bytes()
    update = {"branch": "main", "content": base64.b64encode(fixture).decode(), "encoding": "base64"}
    status, content = api.request("GET", f"{file}?ref=main", allowed=(200, 404))
    if status == 404:
        api.post(file, {**update, "commit_message": "Add the T11 fake deployment fixture"})
    else:
        current = json.loads(content)
        installed = base64.b64decode(current["content"])
        if installed != fixture:
            fixed_names = (
                b"      environment_name='^[A-Za-z0-9_. /${}-]{1,255}$'\n"
                b'      [[ "$HUSKY_ENVIRONMENT" =~ $environment_name && -n "${HUSKY_ENVIRONMENT// /}" ]]'
            )
            previous = fixture.replace(b"      export LC_ALL=C\n", b"").replace(
                fixed_names, b'      case "$HUSKY_ENVIRONMENT" in DEV|SIT|UAT|PROD) ;; *) exit 1 ;; esac',
            )
            if installed not in (previous, previous.replace(b"DEV|SIT|UAT|PROD", b"DEV|QAS|REG|PROD")):
                raise ValueError(f"{PROJECT_PATH} 的 main 已有不同的 CI 設定。請將 lab/smoke.gitlab-ci.yml 同步到該分支。")
            api.request("PUT", file, {**update, "last_commit_id": current["last_commit_id"],
                                     "commit_message": "Accept dynamic deployment target names in the lab fixture"})

    status, _ = api.request("GET", f"{path}/variables/{DEPLOY_TOKEN}", allowed=(200, 404))
    if status == 404:
        api.post(f"{path}/variables", {
            "key": DEPLOY_TOKEN, "value": lab.secret("fake-deploy-token"),
            "masked": True, "masked_and_hidden": True, "raw": True,
        })
    return path


def project_runner(api, path, credential, name, *, tag=RUNNER_TAG):
    if credential.is_file():
        runner = json.loads(credential.read_text())
        runners = api.get(f"{path}/runners")
        if not any(item["id"] == runner["id"] for item in runners):
            raise ValueError("本機 Runner 憑證對應的 Runner 已從專案移除。")
    else:
        runner = api.post("/user/runners", {
            "runner_type": "project_type", "project_id": int(path.rsplit("/", 1)[1]),
            "description": name, "tag_list": [tag], "run_untagged": False, "locked": True,
        })
        write_private(credential, (json.dumps(runner) + "\n").encode())
    return runner


def install_runner(lab, runner, name, **compose_options):
    config = f"""concurrent = 1
check_interval = 2

[[runners]]
  name = {json.dumps(name)}
  url = "http://gitlab"
  clone_url = "http://gitlab"
  id = {int(runner['id'])}
  token = {json.dumps(runner['token'])}
  executor = "shell"
  shell = "bash"
"""
    lab.compose("exec", "-T", "runner", "sh", "-ec", """
umask 077
cat > /etc/gitlab-runner/.config.toml.tmp
mv /etc/gitlab-runner/.config.toml.tmp /etc/gitlab-runner/config.toml
""", input=config, capture=True, **compose_options)


def provider_api(admin, path, lab):
    filename = lab.secrets / "gitlab-provider-token"
    if filename.is_file():
        api = HTTP(admin.base, {"PRIVATE-TOKEN": filename.read_text().strip()})
        status, _ = api.request("GET", path, allowed=(200, 401, 403, 404))
        if status == 200:
            return api
    token = admin.post(f"{path}/access_tokens", {
        "name": "Husky T11 Provider", "scopes": ["api", "write_repository"],
        "access_level": 40, "expires_at": (date.today() + timedelta(days=7)).isoformat(),
    })["token"]
    write_private(filename, (token + "\n").encode())
    return HTTP(admin.base, {"PRIVATE-TOKEN": token})


def verify_isolation(lab):
    containers = lab.compose("ps", "-q", capture=True).stdout.splitlines()
    if len(containers) != 5:
        raise ValueError("預期五個 lab 容器正在執行。")
    template = ('''{"service":{{json (index .Config.Labels "com.docker.compose.service")}},'''
                '''"working_dir":{{json (index .Config.Labels "com.docker.compose.project.working_dir")}},'''
                '''"ports":{{json .HostConfig.PortBindings}},"mounts":{{json .Mounts}},'''
                '''"networks":{{json .NetworkSettings.Networks}},"privileged":{{.HostConfig.Privileged}}}''')
    inspected = lab.docker("inspect", "--format", template, *containers, capture=True).stdout
    for line in inspected.splitlines():
        item = json.loads(line)
        service = item["service"]
        network = f"{lab.project}_lab"
        networks = {network}
        bindings = {}
        if service == "ingress":
            networks.add(f"{lab.project}_edge")
            for internal, key in [(8080, "LAB_GITLAB_PORT"), (5432, "LAB_POSTGRES_PORT"), (8090, "LAB_FAKE_PORT")]:
                bindings[f"{internal}/tcp"] = [{"HostIp": "127.0.0.1", "HostPort": str(lab.settings["ports"][key])}]
        if item["privileged"] or set(item["networks"]) != networks or (item["ports"] or {}) != bindings:
            raise ValueError(f"{service} 的容器權限、網路或連接埠與 lab 設定不符。")
        if item["working_dir"] != str(lab.home):
            raise ValueError(f"{service} 的 Compose 工作目錄不在持久路徑。")
        for mount in item["mounts"]:
            if mount["Type"] == "bind" and (service == "runner" or not mount["Source"].startswith(f"{lab.home}/")):
                raise ValueError(f"{service} 掛載了非預期的宿主機檔案。")

    internal = lab.docker("network", "inspect", "--format",
                          '{{.Internal}} {{index .Options "com.docker.network.bridge.gateway_mode_ipv4"}}',
                          network, capture=True).stdout.strip()
    if internal != "true isolated":
        raise ValueError("lab 內部網路未處於 isolated 模式。")


def verify_postgres(lab):
    with socket.create_connection(("127.0.0.1", lab.settings["ports"]["LAB_POSTGRES_PORT"]), timeout=5) as sock:
        sock.sendall(struct.pack("!II", 8, 80877103))  # PostgreSQL SSLRequest
        if sock.recv(1) not in (b"S", b"N"):
            raise ValueError("回環入口未收到 PostgreSQL 協定回應。")

    password = lab.secret("postgres-password")
    sql = """BEGIN;
CREATE TEMP TABLE husky_t11_smoke (value integer);
INSERT INTO husky_t11_smoke VALUES (11);
SELECT current_database(), current_user, current_setting('server_version_num')::int / 10000,
       (SELECT rolsuper FROM pg_roles WHERE rolname = current_user), value FROM husky_t11_smoke;
ROLLBACK;
"""
    output = lab.compose("exec", "-T", "postgres", "sh", "-ec", """
IFS= read -r PGPASSWORD
export PGPASSWORD
exec psql -X -Atq -v ON_ERROR_STOP=1 -h postgres -U husky -d husky
""", input=f"{password}\n{sql}", capture=True).stdout.strip()
    if output != "husky|husky|16|f|11":
        raise ValueError("PostgreSQL 應用帳號或交易驗證失敗。")


def verify_deployment(api, path, metadata, variables, lab):
    pipeline_id = metadata["pipeline_id"]
    pipeline_path = f"{path}/pipelines/{pipeline_id}"
    deadline = time.monotonic() + 300
    while time.monotonic() < deadline:
        pipeline = api.get(pipeline_path)
        if pipeline["status"] == "success":
            break
        if pipeline["status"] in {"failed", "canceled", "skipped", "manual"}:
            raise ValueError(f"Pipeline {pipeline_id} 最終狀態為 {pipeline['status']}。{metadata['pipeline_url']}")
        time.sleep(3)
    else:
        raise ValueError(f"等候 pipeline {pipeline_id} 逾時。{metadata['pipeline_url']}")

    query = urlencode({"name": f"husky:{metadata['operation_id']}", "source": "api"})
    filtered = api.get(f"{path}/pipelines?{query}")
    if [item["id"] for item in filtered] != [pipeline_id]:
        raise ValueError("無法依 workflow name 與 API 來源找回唯一的 pipeline。")
    actual_variables = {item["key"]: item["value"] for item in api.get(f"{pipeline_path}/variables")}
    if actual_variables != variables:
        raise ValueError("GitLab pipeline variables 與部署請求不符。")

    jobs = api.get(f"{pipeline_path}/jobs")
    matches = [item for item in jobs if item["name"] == "deploy_fake" and item["status"] == "success"]
    if len(matches) != 1:
        raise ValueError("預期有一個成功的 deploy_fake job。")
    job = matches[0]
    if job["runner"]["id"] != metadata["runner_id"]:
        raise ValueError("部署 job 未由專屬 Runner 執行。")
    deployments = api.get(f"{path}/deployments?environment=UAT&status=success&order_by=id&sort=desc")
    matches = [item for item in deployments if (item.get("deployable") or {}).get("id") == job["id"]]
    if len(matches) != 1:
        raise ValueError("預期有一筆對應 deploy_fake job 的 UAT 部署紀錄。")
    deployment = matches[0]
    if deployment["sha"] != metadata["sha"]:
        raise ValueError("GitLab deployment SHA 與候選版本不符。")

    artifacts = f"{path}/jobs/{deployment['deployable']['id']}/artifacts"
    artifact = api.request("GET", f"{artifacts}/artifact.txt")[1]
    digest = hashlib.sha256(artifact).hexdigest()
    evidence = api.get(f"{artifacts}/{DEPLOYMENT_FILE}")
    expected = {
        "operation_id": metadata["operation_id"], "run_id": metadata["run_id"],
        "environment": "UAT", "candidate_sha": metadata["sha"],
        "artifact_id": f"sha256:{digest}", "artifact_sha256": digest,
    }
    if evidence != expected or artifact != (metadata["sha"] + "\n").encode():
        raise ValueError("部署證據與實際下載的產物或 SHA 不符。")

    fake = HTTP(lab.fake_url, {"Authorization": f"Bearer {lab.secret('fake-deploy-token')}"})
    receipt = f"/deployments/{metadata['operation_id']}"
    if fake.get(receipt) != evidence:
        raise ValueError("假部署服務與 GitLab artifact 保存的證據不符。")
    _, replay = fake.request("PUT", receipt, evidence)
    if json.loads(replay) != evidence:
        raise ValueError("重送同一操作時未回傳原紀錄。")
    fake.request("PUT", receipt, {**evidence, "environment": "SIT"}, allowed=(409,))
    return {"job_id": job["id"], "deployment_id": deployment["id"], **evidence}


def run_smoke(lab):
    print("檢查隔離設定與 PostgreSQL 讀寫。", flush=True)
    verify_isolation(lab)
    verify_postgres(lab)
    print("準備私有 GitLab 專案、專屬 Runner 與短效 API 憑證。", flush=True)
    with bootstrap_api(lab) as admin:
        path = prepare_project(admin, lab)
        runner = project_runner(admin, path, lab.secrets / "runner.json", lab.project)
        install_runner(lab, runner, lab.project)
        api = provider_api(admin, path, lab)

    branch = api.get(f"{path}/repository/branches/main")
    sha = branch["commit"]["id"]
    operation = f"smoke-{secrets.token_hex(8)}"
    run = f"run-{operation}"
    variables = {
        "HUSKY_OPERATION_ID": operation, "HUSKY_RUN_ID": run, "HUSKY_CANDIDATE_SHA": sha,
        "HUSKY_ENVIRONMENT": "UAT",
    }
    pipeline = api.post(f"{path}/pipeline", {
        "ref": "main", "variables": [{"key": key, "value": value} for key, value in variables.items()],
    })
    metadata = {
        "status": "pending", "verified_at": None, "project_id": int(path.rsplit("/", 1)[1]),
        "project_path": PROJECT_PATH, "runner_id": runner["id"], "pipeline_id": pipeline["id"],
        "pipeline_url": pipeline["web_url"], "ref": "main", "sha": sha,
        "operation_id": operation, "run_id": run,
    }
    filename = lab.home / "smoke.json"
    write_private(filename, (json.dumps(metadata, indent=2) + "\n").encode())
    print(f"等候 GitLab pipeline {pipeline['id']}。{pipeline['web_url']}", flush=True)
    metadata.update(verify_deployment(api, path, metadata, variables, lab))
    metadata.update(status="success", verified_at=datetime.now(timezone.utc).isoformat(), postgres_major=16)
    write_private(filename, (json.dumps(metadata, indent=2) + "\n").encode())
    print(f"GitLab CI、部署證據與 PostgreSQL 驗證通過。紀錄在 {filename}")
