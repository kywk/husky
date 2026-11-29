"""Provision credentials and runners for private QA projects."""

import json
import re
import secrets
import time
from datetime import date, timedelta

from lab import SOURCE, write_private
from smoke import HTTP, RUNNER_TAG, bootstrap_api, gitlab_rails, install_runner, project_runner


NAMESPACE = "husky-qa"
TOKEN_FILE = "gitlab-qa-token"
LINES_NAMESPACE = "husky-lines-qa"
LINES_TOKEN_FILE = "gitlab-lines-qa-token"
LINES_RUNNER_TAG = "husky-lines"


def allow_lines_webhook(lab):
    gitlab_rails(lab, """
settings = ApplicationSetting.current
settings.with_lock do
  allowlist = Array(settings.outbound_local_requests_whitelist)
  entry = 'husky-lines-api:8080'
  settings.update!(outbound_local_requests_whitelist: allowlist + [entry]) unless allowlist.include?(entry)
end
""")


def configure_qa(lab, *, lines=False):
    namespace = LINES_NAMESPACE if lines else NAMESPACE
    title = "Husky Deployment Lines QA" if lines else "Husky T11 QA"
    email = "husky-lines-qa@example.invalid" if lines else "husky-t11-qa@example.invalid"
    filename = lab.secrets / (LINES_TOKEN_FILE if lines else TOKEN_FILE)
    base = lab.gitlab_url + "/api/v4"
    user = None
    if filename.is_file():
        api = HTTP(base, {"PRIVATE-TOKEN": lab.secret(filename.name)})
        status, content = api.request("GET", "/user", allowed=(200, 401))
        if status == 200:
            user = json.loads(content)
    if user is None:
        with bootstrap_api(lab, configure_t11=not lines) as admin:
            matches = admin.get(f"/users?username={namespace}")
            user = matches[0] if matches else admin.post("/users", {
                "name": title, "username": namespace, "email": email,
                "admin": False, "skip_confirmation": True, "password": secrets.token_hex(32),
            })
            if user["username"] != namespace or user.get("is_admin") or user.get("admin"):
                raise ValueError("QA 憑證需要獨立的非管理員帳號。")
            token = admin.post(f"/users/{user['id']}/personal_access_tokens", {
                "name": title + " Provisioning", "scopes": ["api", "create_runner"],
                "expires_at": (date.today() + timedelta(days=7)).isoformat(),
            })["token"]
            api = HTTP(base, {"PRIVATE-TOKEN": token})
            user = api.get("/user")
            write_private(filename, (token + "\n").encode())
    if user["username"] != namespace or user.get("is_admin"):
        raise ValueError("QA 憑證需要獨立的非管理員帳號。")

    manifest = {
        "gitlab_url": lab.gitlab_url, "gitlab_internal_url": "http://gitlab",
        "project_namespace": namespace, "provision_token_file": str(filename),
        "runner_tag": RUNNER_TAG, "network": lab.env["LAB_NETWORK"],
        "husky_api_internal_url": "http://husky-api:8080",
        "fake_deploy_url": lab.fake_url, "fake_deploy_internal_url": "http://fake-deploy:8090",
        "fake_deploy_token_file": str(lab.secrets / "fake-deploy-token"),
        "ci_files": {
            ".gitlab-ci.yml": "lab/qa.gitlab-ci.yml",
            "ci/husky-fake-deploy.yml": "lab/smoke.gitlab-ci.yml",
            "ci/husky-validate-deployment.sh": "lab/validate-deployment.sh",
        },
        "ci_variables": ["HUSKY_RUNNER_TOKEN", "HUSKY_LAB_DEPLOY_TOKEN"],
        "postgres": {
            "host": "127.0.0.1", "port": lab.settings["ports"]["LAB_POSTGRES_PORT"],
            "internal_host": "postgres", "internal_port": 5432, "database": "husky", "user": "husky",
            "password_file": str(lab.secrets / "postgres-password"),
        },
    }
    if lines:
        allow_lines_webhook(lab)
        del manifest["fake_deploy_url"], manifest["fake_deploy_token_file"]
        manifest.update(
            husky_api_internal_url="http://husky-lines-api:8080",
            fake_deploy_internal_url="http://husky-lines-deploy:8090",
            runner_tag=LINES_RUNNER_TAG,
            ci_files={
                ".gitlab-ci.yml": "lab/qa-lines.gitlab-ci.yml",
                "ci/husky-validate-deployment.sh": "lab/validate-deployment.sh",
                "ci/husky-deploy-lines.sh": "lab/deploy-lines.sh",
            },
            ci_variables=["HUSKY_RUNNER_TOKEN", "HUSKY_LAB_DEPLOY_TOKEN", "HUSKY_DL5_ARTIFACT_TOKEN"],
        )
    output = lab.home / ("qa-lines.json" if lines else "qa.json")
    write_private(output, (json.dumps(manifest, indent=2) + "\n").encode())
    print(output)


def manage_qa_runner(lab, project_id, *, start, lines=False):
    namespace = LINES_NAMESPACE if lines else NAMESPACE
    tag = LINES_RUNNER_TAG if lines else RUNNER_TAG
    prefix = "qa-lines-runner" if lines else "qa-runner"
    name = f"{lab.project}-{'lines-' if lines else ''}project-{project_id}"
    credential = lab.secrets / f"{prefix}-{project_id}.json"
    filename = f"{prefix}.compose.yaml"
    options = {"project": name, "file": filename}
    if not start:
        if credential.is_file():
            lab.compose("down", **options)
        return

    api = HTTP(lab.gitlab_url + "/api/v4", {"PRIVATE-TOKEN": lab.secret(LINES_TOKEN_FILE if lines else TOKEN_FILE)})
    path = f"/projects/{project_id}"
    project = api.get(path)
    if (project["namespace"]["full_path"] != namespace or project["visibility"] != "private"
            or project["shared_runners_enabled"]):
        raise ValueError(f"QA Runner 只用於 {namespace} 的私有專案，專案須停用實例 Runner。")
    if lines and not re.fullmatch(r"husky-dl5-[a-f0-9]{12}-lines2?", project["path"]):
        raise ValueError("DL5 Runner 需要本次 DL5 腳本產生的 QA 專案。")
    runner = project_runner(api, path, credential, name, tag=tag)
    write_private(lab.home / filename, (SOURCE / "qa-runner.compose.yaml").read_bytes())
    lab.compose("up", "--detach", "--wait", "--wait-timeout", "30", "--pull", "never", capture=True, **options)
    install_runner(lab, runner, name, **options)
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if any(item["id"] == runner["id"] and item["status"] == "online" for item in api.get(f"{path}/runners")):
            print(json.dumps({"project_id": project_id, "runner_id": runner["id"], "runner_tag": tag}))
            return
        time.sleep(2)
    raise ValueError(f"等候 {name} Runner 上線逾時。")
