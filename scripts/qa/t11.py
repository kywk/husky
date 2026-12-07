#!/usr/bin/env python3
"""使用 t124 lab，在同一產品提交上執行 Husky T11 整合情境。"""

import argparse
import fcntl
import io
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import tarfile
import tempfile
from datetime import datetime, timedelta, timezone
from urllib.parse import quote, urlsplit

from scenarios import Project, Scenario
from support import API, CheckFailed, Evidence, require, segment, wait_for


ROOT = Path(__file__).resolve().parents[2]
STATE = Path.home() / ".local/state/husky/t11/qa"
CI_FILES = {
    "qa.gitlab-ci.yml": ".gitlab-ci.yml",
    "smoke.gitlab-ci.yml": "ci/husky-fake-deploy.yml",
    "validate-deployment.sh": "ci/husky-validate-deployment.sh",
}


def command(args, label, *, cwd=ROOT, env=None, timeout=120, log=None, data=None):
    try:
        result = subprocess.run(args, cwd=cwd, env=env, capture_output=True, timeout=timeout, input=data, check=False)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise CheckFailed(f"{label} 無法執行（{type(exc).__name__}）") from None
    if log is not None:
        log.write_bytes(result.stdout + result.stderr)
    require(result.returncode == 0, f"{label} 失敗（exit {result.returncode}）")
    return result.stdout


def metadata(name, state=STATE, setup="qa-config"):
    path = state / name
    require(path.is_file(), f"缺少 lab 的 {name}，先執行 lab/lab.py {setup}")
    return json.loads(path.read_text(encoding="utf-8"))


def credential(filename, state=STATE):
    path = Path(filename).resolve()
    require((state / "secrets").resolve() in path.parents and path.is_file(), "lab 憑證路徑不在專屬 secrets 目錄")
    value = path.read_text(encoding="utf-8").strip()
    require(value and not any(char.isspace() for char in value), "lab 憑證為空或格式錯誤")
    return value


def source_at(revision, destination, ci_files=CI_FILES):
    commit = command(["git", "rev-parse", "--verify", "--end-of-options", revision + "^{commit}"], "解析產品提交").decode().strip()
    archive = command(["git", "archive", "--format=tar", commit], "匯出產品提交")
    with tarfile.open(fileobj=io.BytesIO(archive), mode="r:") as files:
        files.extractall(destination, filter="data")
    required = ["cmd/api/main.go", "cmd/worker/main.go", "lab/lab.py", *(f"lab/{name}" for name in ci_files)]
    missing = [path for path in required if not (destination / path).is_file()]
    require(not missing, f"產品提交 {commit[:12]} 缺少整合入口 {', '.join(missing)}")
    return commit


class Lab:
    suite = "T11"
    namespace = "husky-qa"
    api_alias = "husky-api"
    ci_files = CI_FILES
    setup_command = "qa-config"
    runner_command = "qa-runner"
    manifest = "qa.json"

    def __init__(self, evidence, run_id, *, instance="qa"):
        self.evidence = evidence
        self.run_id = run_id
        self.instance = instance
        self.compose_project = f"husky-t11-{instance}"
        self.state = STATE.parent / instance
        self.name = f"husky-{self.suite.lower()}-{run_id}"
        self.schema = f"{self.suite.lower()}_{run_id}"
        self.config = metadata(self.manifest, self.state, self.setup_command)
        self.settings = metadata("settings.json", self.state, self.setup_command)
        self.network = self.config["network"]
        require(self.network == self.compose_project + "_lab", "QA 設定指向非指定 lab 網路")
        require(self.config["husky_api_internal_url"] == f"http://{self.api_alias}:8080"
                and self.config["gitlab_internal_url"] == "http://gitlab", "QA 設定的內網入口已變更")
        require(self.config["project_namespace"] == self.namespace, "QA 設定指向其他 GitLab namespace")
        docker_host = urlsplit(self.settings["docker_host"])
        require(docker_host.scheme == "unix" and docker_host.path.startswith("/"), "lab Docker socket 須在本機")
        self.docker_env = os.environ.copy()
        self.docker_env.pop("DOCKER_CONTEXT", None)
        self.docker_env["DOCKER_HOST"] = self.settings["docker_host"]
        self.pg = self.config["postgres"]
        require(self.pg["internal_host"] == "postgres" and self.pg["database"] == "husky"
                and self.pg["user"] == "husky", "QA 設定指向非 QA PostgreSQL")
        self.pg_password = credential(self.pg["password_file"], self.state)
        self.pg_image = self.settings["images"]["LAB_POSTGRES_IMAGE"]
        self.gitlab = API("GitLab", self.config["gitlab_url"], "/api/v4",
                          {"PRIVATE-TOKEN": credential(self.config["provision_token_file"], self.state)})
        self.app_env = {
            "HUSKY_DATABASE_URL": f"postgres://husky:{quote(self.pg_password, safe='')}@postgres:{self.pg['internal_port']}"
                                  f"/husky?sslmode=disable&search_path={self.schema}",
            "HUSKY_API_ADDR": "0.0.0.0:8080",
            "HUSKY_DEV_ADMIN_ENABLED": "true",
            "HUSKY_DEV_ADMIN_TOKEN": secrets.token_hex(24),
            "HUSKY_GITLAB_ALLOWED_HOSTS": urlsplit(self.config["gitlab_internal_url"]).netloc,
        }
        self.containers = {}
        self.runner_projects = []
        self.edge = None

    def docker(self, args, label, *, env=None, **kwargs):
        environment = {**self.docker_env, **(env or {})}
        return command(["docker", *args], label, env=environment, **kwargs).decode().strip()

    def sql(self, statement):
        return self.docker([
            "run", "--rm", "--network", self.network, "--env", "PGPASSWORD", "--env", "PGCONNECT_TIMEOUT",
            self.pg_image, "psql", "-XAtq", "-h", self.pg["internal_host"], "-p", str(self.pg["internal_port"]),
            "-U", self.pg["user"], "-d", self.pg["database"], "-v", "ON_ERROR_STOP=1", "-c", statement,
        ], "QA PostgreSQL", env={"PGPASSWORD": self.pg_password, "PGCONNECT_TIMEOUT": "10"})

    def check_connections(self):
        result = self.docker(["network", "inspect", "--format", '{{.Internal}} {{index .Labels "com.docker.compose.project"}}',
                              self.network], "核對 QA Docker 網路")
        require(result == "true " + self.compose_project, "Docker 網路須為指定 lab 的 internal 網路")
        owner = self.gitlab.call("GET", "/user")
        require(owner["username"] == self.namespace and not owner.get("is_admin"),
                "lab PAT 應屬於專用非管理員帳號")
        return self.sql("SHOW server_version")

    def preflight(self):
        version = self.check_connections()
        smoke = metadata("smoke.json", self.state, self.setup_command)
        require(smoke["status"] == "success", "t124 的 Runner smoke 尚無成功證據")
        self.evidence.record("lab PostgreSQL 與 GitLab 已連線，Runner smoke 有成功證據", postgres_version=version,
                             network=self.network, lab_smoke_project_id=smoke["project_id"],
                             lab_smoke_pipeline_id=smoke["pipeline_id"], lab_smoke_runner_id=smoke["runner_id"])

    def create_project(self, role, source):
        name = f"{self.name}-{role}"
        response = self.gitlab.call("POST", "/projects", {"name": name, "path": name, "visibility": "private",
                                    "shared_runners_enabled": False, "initialize_with_readme": True,
                                    **self.project_settings(),
                                    "default_branch": "main"}, 201)
        project_id = str(response["id"])
        path = response["path_with_namespace"]
        require(path == f"{self.namespace}/{name}" and response["visibility"] == "private"
                and not response["shared_runners_enabled"],
                "新 GitLab project 的路徑或可見性不符 QA 範圍")
        api_path = f"/projects/{segment(project_id)}"
        self.evidence.record("QA 專用 GitLab project 已建立", role=role, project_id=project_id, project_path=path)
        expires = (datetime.now(timezone.utc) + timedelta(days=1)).date().isoformat()
        token = self.gitlab.call("POST", api_path + "/access_tokens", {
            "name": f"husky-{self.suite.lower()}-provider", "scopes": ["api", "write_repository"],
            "access_level": 40, "expires_at": expires,
        }, 201)["token"]
        runner_token = secrets.token_hex(24)
        self.variable(api_path, "HUSKY_RUNNER_TOKEN", runner_token, masked=True)
        self.variable(api_path, "HUSKY_LAB_DEPLOY_TOKEN", self.deploy_token(), masked=True)
        actions = [{"action": "create", "file_path": path, "content": (source / "lab" / name).read_text(encoding="utf-8")}
                   for name, path in self.ci_files.items()]
        base = self.gitlab.call("POST", api_path + "/repository/commits", {
            "branch": "main", "commit_message": f"{self.suite} {self.run_id} CI fixture", "actions": actions,
        }, 201)["id"]
        self.runner_projects.append(project_id)
        runner = self.start_runner(source, project_id)
        require(str(runner["project_id"]) == project_id and runner["runner_tag"] == self.config["runner_tag"],
                "QA Runner 綁定了不同的專案或標籤")
        project = Project(role, project_id, path, base, int(runner["runner_id"]), self.suite)
        self.app_env[project.env_key("GITLAB_TOKEN")] = token
        self.app_env[project.env_key("HOOK_SECRET")] = secrets.token_hex(24)
        self.app_env[project.env_key("RUNNER_TOKEN")] = runner_token
        self.app_env["HUSKY_ALLOWED_SECRET_REFS"] = ",".join(filter(None, [
            self.app_env.get("HUSKY_ALLOWED_SECRET_REFS"),
            project.env_key("GITLAB_TOKEN"), project.env_key("HOOK_SECRET"),
        ]))
        self.evidence.record("QA CI 與專用 Runner 已就緒", role=role, project_id=project_id, base_sha=base,
                             runner_id=project.runner_id)
        return project

    def start_runner(self, source, project_id):
        return json.loads(command([sys.executable, "lab/lab.py", "--instance", self.instance, self.runner_command, project_id],
                                  "註冊 QA 專用 GitLab Runner", cwd=source, env=self.docker_env))

    def project_settings(self):
        return {}

    def deploy_token(self):
        return credential(self.config["fake_deploy_token_file"], self.state)

    def variable(self, project_path, key, value, *, masked=False, variable_type="env_var"):
        self.gitlab.call("POST", project_path + "/variables", {"key": key, "value": value,
                         "masked": masked, "protected": False, "raw": True, "variable_type": variable_type}, 201)

    def build(self, source, commit, directory, *, dockerfile=ROOT / "scripts/qa/Dockerfile"):
        image = f"husky-{self.suite.lower()}-qa:{commit[:12]}"
        self.docker(["build", "--file", str(dockerfile), "--tag", image, str(source)],
                    "建置產品 API 與 worker", timeout=900, log=directory / "build.log")
        return image

    def launch(self, image, service, networks):
        env_args = [argument for key in self.app_env for argument in ("--env", key)]
        name = self.name + "-" + service
        self.containers[service] = self.docker(["run", "--rm", "-d", "--name", name,
                                                *networks, *env_args, image, f"husky-{service}"],
                                               f"啟動 Husky {service}", env=self.app_env)

    def start_api(self, image):
        if self.edge is None:
            self.edge = self.docker(["network", "create", self.name + "-edge"], "建立本次 QA 回環網路")
        self.launch(image, "api", ["--network", f"name={self.network},alias={self.api_alias}",
                                   "--network", f"name={self.edge},gw-priority=1", "--publish", "127.0.0.1::8080"])
        address = self.docker(["port", self.containers["api"], "8080/tcp"], "取得 QA API 專用連接埠")
        url = "http://" + address
        health = API("Husky", url, "")

        def observe():
            try:
                return health.call("GET", "/healthz")
            except CheckFailed:
                return None

        wait_for("Husky API healthz", observe, 60)
        self.api_url = url
        return API("Husky", url, "/api/v1", {"Authorization": "Bearer " + self.app_env["HUSKY_DEV_ADMIN_TOKEN"]})

    def start_worker(self, image, boards):
        self.app_env["HUSKY_RUNNER_TOKEN_REFS"] = json.dumps({
            f"{board.instance}/{board.project.id}": "env:" + board.project.env_key("RUNNER_TOKEN")
            for board in boards.values()
        })
        self.stop_service("api")
        husky = self.start_api(image)
        self.launch(image, "worker", ["--network", self.network])
        migrations = self.sql(f"SELECT count(*) FROM {self.schema}.schema_migrations")
        require(int(migrations) > 0, "Husky 未使用本次 PostgreSQL schema")
        self.evidence.record("產品 API 與 worker 已接上本次 PostgreSQL schema", schema=self.schema, api_url=self.api_url,
                             api_container=self.name + "-api", worker_container=self.name + "-worker", migrations=int(migrations))
        return husky

    def stop_service(self, service):
        ident = self.containers[service]
        self.docker(["stop", "--time", "5", ident], "停止本次 QA 容器", timeout=20)

        def removed():
            current = self.docker(["container", "ls", "-aq", "--filter", f"id={ident}"], "核對本次 QA 容器已回收")
            return True if not current else None

        # Docker stop 可在 --rm 釋放名稱之前回傳。
        wait_for(f"QA {service} 容器回收", removed, 15, interval=0.2)
        del self.containers[service]

    def stop(self, source):
        cleaned = True
        for service in reversed(tuple(self.containers)):
            try:
                self.stop_service(service)
            except CheckFailed:
                cleaned = False
                self.evidence.record("本次 QA 容器停止未確認", container_id=self.containers[service])
        if self.edge:
            try:
                self.docker(["network", "rm", self.edge], "移除本次 QA 回環網路")
            except CheckFailed:
                cleaned = False
                self.evidence.record("本次 QA 回環網路移除未確認", network_id=self.edge)
        for project_id in reversed(self.runner_projects):
            try:
                self.stop_runner(source, project_id)
            except CheckFailed:
                cleaned = False
                self.evidence.record("本次專案 Runner 停止未確認", project_id=project_id)
        return cleaned

    def stop_runner(self, source, project_id):
        command([sys.executable, "lab/lab.py", "--instance", self.instance, self.runner_command + "-down", project_id],
                "停止本次專案 Runner", cwd=source, env=self.docker_env)


def walkthrough(source, directory, lab, view, *, filename="walkthrough.mjs", checks=("AC-01", "AC-05", "AC-07", "AC-10", "AC-11")):
    web = source / "web"
    require((web / "package-lock.json").is_file(), "產品提交缺少 Web 入口")
    command(["npm", "ci", "--no-audit", "--no-fund"], "安裝固定版本的 Web 相依套件", cwd=web, timeout=300,
            log=directory / "npm-ci.log")
    command(["npm", "run", "build"], "建置同一產品提交的 Web", cwd=web, timeout=300, log=directory / "web-build.log")
    script = web / ".t11-walkthrough.mjs"
    shutil.copyfile(source / "scripts/qa" / filename, script)
    config = {**view, "apiURL": lab.api_url, "evidenceDir": str(directory), "token": lab.app_env["HUSKY_DEV_ADMIN_TOKEN"]}
    command(["node", str(script)], "瀏覽器走查入口", cwd=web, timeout=120, data=json.dumps(config).encode())
    report = json.loads((directory / "walkthrough.json").read_text(encoding="utf-8"))
    require(report["status"] == "passed", f"瀏覽器走查未完成（{report['stage']}）")
    lab.evidence.record("瀏覽器走查完成", ac=checks, report="walkthrough.json")


def execute(args, evidence, directory, run_id, source):
    if not args.check:
        commit = source_at(args.revision, source)
        evidence.record("已固定本次驗收產品提交", commit=commit, run_id=run_id)
    lab = Lab(evidence, run_id)
    try:
        lab.preflight()
        if args.check:
            evidence.record("lab 連線檢查已完成", status="preflight_only")
            return
        image = lab.build(source, commit, directory)
        projects = [lab.create_project(role, source) for role in ("release", "dev", "sit")]
        lab.sql(f"CREATE SCHEMA {lab.schema}")
        scenario = Scenario(lab.start_api(image), lab.gitlab, evidence, run_id, args.timeout)
        workspace = scenario.workspace()
        other = scenario.workspace("-other")
        boards = {project.role: scenario.board(workspace, project, lab.config["gitlab_internal_url"],
                                                lab.config["husky_api_internal_url"],
                                                lab.app_env[project.env_key("HOOK_SECRET")]) for project in projects}
        scenario.husky = lab.start_worker(image, boards)
        view = scenario.exercise(boards, workspace, other, f"QA-{int(run_id, 16)}")
        archived = json.loads(lab.sql(f"SELECT snapshot FROM {lab.schema}.release_archives"))
        require(archived["id"] == view["archiveId"] and archived["mainSha"] == view["mainSha"]
                and archived["artifactId"] == view["artifactId"], "PostgreSQL 封存與產品 API 證據不一致")
        evidence.record("PostgreSQL 封存快照與 API 證據一致", ac=["AC-10"], schema=lab.schema,
                        archive_id=view["archiveId"], main_sha=view["mainSha"], artifact_id=view["artifactId"])
        evidence.record("T11 產品 API 情境已完成", status="scenario_passed", commit=commit, run_id=run_id)
        if args.with_ui:
            walkthrough(source, directory, lab, view)
    finally:
        lab.stop(source)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--revision", default="HEAD", help="測試的產品 commit 或 ref")
    parser.add_argument("--check", action="store_true", help="只核對 t124 lab、GitLab 與 PostgreSQL")
    parser.add_argument("--with-ui", action="store_true", help="用同一版本的 Web 和 Playwright 走查真實產品 API")
    parser.add_argument("--timeout", type=int, default=240, help="每個非同步驗收點的逾時秒數")
    args = parser.parse_args()
    if args.timeout <= 0:
        parser.error("--timeout 必須大於零")

    run_id = secrets.token_hex(6)
    directory = Path(tempfile.mkdtemp(prefix=f"husky-t11-{run_id}-"))
    evidence = Evidence(directory)
    print(f"證據位置 {directory}", flush=True)
    try:
        # GitLab webhook allowlist 指向固定的內網別名。同一時間由一個 QA API 接收。
        with (Path(tempfile.gettempdir()) / "husky-t11-qa-run.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            with tempfile.TemporaryDirectory(prefix="husky-t11-source-") as tmp:
                execute(args, evidence, directory, run_id, Path(tmp))
        return 0
    except CheckFailed as exc:
        evidence.record("驗收中止", status="failed", reason=str(exc))
        print(str(exc), file=sys.stderr)
    except (KeyError, TypeError, ValueError, OSError) as exc:
        # 原始回應、設定內容和子程序輸出可能包含憑證。
        reason = f"QA 設定、資料契約或執行環境錯誤（{type(exc).__name__}）"
        evidence.record("驗收中止", status="failed", reason=reason)
        print(reason, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
