"""Provision credentials and runners for private QA projects."""

import json
import secrets
import time
from datetime import date, timedelta

from lab import SOURCE, write_private
from smoke import HTTP, RUNNER_TAG, bootstrap_api, install_runner, project_runner


NAMESPACE = "husky-qa"
TOKEN_FILE = "gitlab-qa-token"


def configure_qa(lab):
    filename = lab.secrets / TOKEN_FILE
    base = lab.gitlab_url + "/api/v4"
    user = None
    if filename.is_file():
        api = HTTP(base, {"PRIVATE-TOKEN": lab.secret(TOKEN_FILE)})
        status, content = api.request("GET", "/user", allowed=(200, 401))
        if status == 200:
            user = json.loads(content)
    if user is None:
        with bootstrap_api(lab) as admin:
            matches = admin.get(f"/users?username={NAMESPACE}")
            user = matches[0] if matches else admin.post("/users", {
                "name": "Husky T11 QA", "username": NAMESPACE, "email": "husky-t11-qa@example.invalid",
                "admin": False, "skip_confirmation": True, "password": secrets.token_hex(32),
            })
            if user["username"] != NAMESPACE or user.get("is_admin") or user.get("admin"):
                raise ValueError("QA 憑證需要獨立的非管理員帳號。")
            token = admin.post(f"/users/{user['id']}/personal_access_tokens", {
                "name": "Husky T11 QA Provisioning", "scopes": ["api", "create_runner"],
                "expires_at": (date.today() + timedelta(days=7)).isoformat(),
            })["token"]
            api = HTTP(base, {"PRIVATE-TOKEN": token})
            user = api.get("/user")
            write_private(filename, (token + "\n").encode())
    if user["username"] != NAMESPACE or user.get("is_admin"):
        raise ValueError("QA 憑證需要獨立的非管理員帳號。")

    manifest = {
        "gitlab_url": lab.gitlab_url, "gitlab_internal_url": "http://gitlab",
        "project_namespace": NAMESPACE, "provision_token_file": str(filename),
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
    output = lab.home / "qa.json"
    write_private(output, (json.dumps(manifest, indent=2) + "\n").encode())
    print(output)


def manage_qa_runner(lab, project_id, *, start):
    name = f"{lab.project}-project-{project_id}"
    credential = lab.secrets / f"qa-runner-{project_id}.json"
    filename = "qa-runner.compose.yaml"
    options = {"project": name, "file": filename}
    if not start:
        if credential.is_file():
            lab.compose("down", **options)
        return

    api = HTTP(lab.gitlab_url + "/api/v4", {"PRIVATE-TOKEN": lab.secret(TOKEN_FILE)})
    path = f"/projects/{project_id}"
    project = api.get(path)
    if (project["namespace"]["full_path"] != NAMESPACE or project["visibility"] != "private"
            or project["shared_runners_enabled"]):
        raise ValueError("QA Runner 只用於 husky-qa 的私有專案，專案須停用實例 Runner。")
    runner = project_runner(api, path, credential, name)
    write_private(lab.home / filename, (SOURCE / filename).read_bytes())
    lab.compose("up", "--detach", "--wait", "--wait-timeout", "30", "--pull", "never", **options)
    install_runner(lab, runner, name, **options)
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if any(item["id"] == runner["id"] and item["status"] == "online" for item in api.get(f"{path}/runners")):
            print(json.dumps({"project_id": project_id, "runner_id": runner["id"], "runner_tag": RUNNER_TAG}))
            return
        time.sleep(2)
    raise ValueError(f"等候 {name} Runner 上線逾時。")
