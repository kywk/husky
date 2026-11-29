#!/usr/bin/env python3
"""在固定整合 SHA 上以真實 GitLab、Runner 驗收多部署線。"""

import argparse
from datetime import datetime, timedelta, timezone
import fcntl
import json
import os
from pathlib import Path
import re
import secrets
import sys
import tempfile

from lines_scenario import DeploymentLinesScenario
from support import CheckFailed, Evidence, require, wait_for
from t11 import Lab, source_at, walkthrough


DL5_CI_FILES = {
    "qa-lines.gitlab-ci.yml": ".gitlab-ci.yml",
    "validate-deployment.sh": "ci/husky-validate-deployment.sh",
    "deploy-lines.sh": "ci/husky-deploy-lines.sh",
}


class LinesLab(Lab):
    suite = "DL5"
    namespace = "husky-lines-qa"
    api_alias = "husky-lines-api"
    fake_alias = "husky-lines-deploy"
    ci_files = DL5_CI_FILES
    setup_command = "qa-lines-config"
    runner_command = "qa-lines-runner"
    manifest = "qa-lines.json"

    def __init__(self, evidence, run_id, *, instance):
        super().__init__(evidence, run_id, instance=instance)
        self.fake_token = secrets.token_hex(32)
        port = self.settings["ports"]["LAB_GITLAB_PORT"]
        require(self.config["gitlab_url"] == f"http://127.0.0.1:{port}"
                and self.config["runner_tag"] == "husky-lines"
                and self.config["fake_deploy_internal_url"] == f"http://{self.fake_alias}:8090",
                "DL5 manifest 的 GitLab、Runner 或假部署路由不符 lab 設定")

    def preflight(self):
        self.docker(["info", "--format", "{{.ServerVersion}}"],
                    "讀取 Docker Engine 版本，需要本機 Docker socket 權限")
        version = self.check_connections()
        network_info = self.docker(["network", "inspect", "--format",
                                   '{{index .Options "com.docker.network.bridge.gateway_mode_ipv4"}} {{json .Containers}}',
                                   self.network], "核對 lab 網路與容器")
        network_mode, _, attached = network_info.partition(" ")
        require(network_mode == "isolated", "lab 網路須使用 isolated gateway mode")
        container_ids = list(json.loads(attached) or {})
        if container_ids:
            attached_networks = self.docker(["container", "inspect", "--format", "{{json .NetworkSettings.Networks}}",
                                            *container_ids], "核對 DL5 網路別名尚未使用")
            for line in attached_networks.splitlines():
                endpoint = json.loads(line).get(self.network, {})
                names = set((endpoint.get("Aliases") or []) + (endpoint.get("DNSNames") or []))
                require(not names.intersection({self.api_alias, self.fake_alias}),
                        "DL5 網路別名已在使用，請查核該 DL5 執行的容器")
        self.evidence.record("DL5 GitLab、PostgreSQL 與 Docker 網路檢查完成", network=self.network,
                             postgres_version=version, api_alias=self.api_alias, namespace=self.namespace)

    def project_settings(self):
        return {"auto_devops_enabled": False, "auto_cancel_pending_pipelines": "disabled"}

    def deploy_token(self):
        return self.fake_token

    def start_fake_deploy(self, source, scratch, receipts):
        fixture = source / "lab/fake-deploy.py"
        token = scratch / "fake-deploy-token"
        token.write_text(self.fake_token + "\n", encoding="utf-8")
        receipts.mkdir(mode=0o700)
        name = self.name + "-fake-deploy"
        self.containers["fake-deploy"] = self.docker([
            "run", "--rm", "-d", "--name", name, "--network", f"name={self.network},alias={self.fake_alias}",
            "--user", f"{os.getuid()}:{os.getgid()}", "--read-only", "--cap-drop", "ALL",
            "--security-opt", "no-new-privileges:true",
            "--mount", f"type=bind,src={fixture},dst=/app/fake-deploy.py,readonly",
            "--mount", f"type=bind,src={token},dst=/run/secrets/fake-deploy-token,readonly",
            "--mount", f"type=bind,src={receipts},dst=/data",
            self.settings["images"]["LAB_FAKE_IMAGE"], "python3", "-B", "/app/fake-deploy.py",
        ], "啟動 DL5 專用假部署服務")

        def ready():
            try:
                self.docker(["exec", name, "python3", "-c",
                             'from urllib.request import urlopen; urlopen("http://127.0.0.1:8090/healthz", timeout=2)'],
                            "核對 DL5 假部署服務", timeout=10)
            except CheckFailed:
                return None
            return True

        wait_for("DL5 假部署服務 healthz", ready, 30)

    def create_artifact_reader(self, project):
        expires = (datetime.now(timezone.utc) + timedelta(days=1)).date().isoformat()
        token = self.gitlab.call("POST", project.api_path + "/access_tokens", {
            "name": "husky-dl5-artifact-reader", "scopes": ["read_api"],
            "access_level": 20, "expires_at": expires,
        }, 201)["token"]
        self.variable(project.api_path, "HUSKY_DL5_ARTIFACT_TOKEN", token, masked=True)


def execute(args, evidence, directory, run_id, scratch):
    lab = LinesLab(evidence, run_id, instance=args.instance)
    lab.preflight()
    if args.check:
        evidence.record("DL5 前置檢查完成", status="preflight_only")
        return

    source = scratch / "source"
    source.mkdir()
    commit = source_at(args.revision, source, DL5_CI_FILES)
    require(commit == args.revision, "驗收須指定完整整合 SHA")
    recipe = source / "scripts/qa/Dockerfile"
    require(recipe.is_file() and (source / "lab/fake-deploy.py").is_file(), "整合 SHA 缺少 DL5 驗收 fixtures")
    evidence.record("已固定本次驗收的產品與 CI 版本", commit=commit, run_id=run_id, instance=args.instance)
    image = lab.build(source, commit, directory, dockerfile=recipe)

    try:
        projects = [lab.create_project(role, source) for role in (("lines", "lines2") if args.template_pair else ("lines",))]
        if not args.template_pair:
            lab.create_artifact_reader(projects[0])
        lab.sql(f"CREATE SCHEMA {lab.schema}")
        receipts = directory / "deployments"
        lab.start_fake_deploy(source, scratch, receipts)
        scenario = DeploymentLinesScenario(lab, lab.start_api(image), evidence, receipts, args.timeout)
        workspace = scenario.workspace()
        boards = [scenario.board(workspace, project, lab.config["gitlab_internal_url"],
                                 lab.config["husky_api_internal_url"], lab.app_env[project.env_key("HOOK_SECRET")])
                  for project in projects]
        scenario.husky = lab.start_worker(image, {b.project.role: b for b in boards})
        if args.template_pair:
            scenario.exercise_template_pair(workspace, boards)
        else:
            board = boards[0]
            view = scenario.exercise(board)
        if args.with_ui:
            walkthrough(source, directory, lab, {**view, "workspaceId": workspace, "boardId": board.id},
                        filename="lines_walkthrough.mjs", checks=["DL-05", "DL-06"])
    finally:
        cleaned = lab.stop(source)
    require(cleaned, "DL5 容器或 Runner 回收未確認，請核對 evidence.jsonl")
    evidence.record("DL5 實機驗收完成", status="scenario_passed", commit=commit, run_id=run_id,
                    project_ids=[project.id for project in projects], schema=lab.schema)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--template-pair", action="store_true", help="驗證兩個 repo 的樣板環境與成功分支")
    mode.add_argument("--with-ui", action="store_true", help="用相同版本的前端核對目標與跨線工單摘要")
    parser.add_argument("--instance", default="qa", help="lab 實例名稱，預設 qa")
    parser.add_argument("--revision", help="最終整合的完整 Git SHA")
    parser.add_argument("--check", action="store_true", help="只檢查 lab 連線與隔離設定")
    parser.add_argument("--timeout", type=int, default=240, help="每個非同步驗收點的逾時秒數")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,31}", args.instance) or args.timeout <= 0:
        parser.error("請指定有效的 --instance 與正數 --timeout")
    if args.check and args.revision:
        parser.error("--check 僅執行前置檢查，請省略 --revision")
    if not args.check and not re.fullmatch(r"[0-9a-f]{40}", args.revision or ""):
        parser.error("實機驗收需要 --revision 最終整合的完整 Git SHA")

    os.umask(0o077)
    run_id = secrets.token_hex(6)
    directory = Path(tempfile.mkdtemp(prefix=f"husky-dl5-{run_id}-"))
    evidence = Evidence(directory)
    print(f"證據位置 {directory}", flush=True)
    try:
        with (Path(tempfile.gettempdir()) / f"husky-dl5-{args.instance}.lock").open("a") as lock:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                raise CheckFailed("此 lab 實例已有 DL5 執行") from None
            with tempfile.TemporaryDirectory(prefix="husky-dl5-source-") as scratch:
                execute(args, evidence, directory, run_id, Path(scratch))
        return 0
    except CheckFailed as exc:
        reason = str(exc)
    except KeyboardInterrupt:
        reason = "DL5 驗收已中斷"
    except (KeyError, TypeError, ValueError, OSError) as exc:
        reason = f"DL5 設定、資料契約或執行環境錯誤（{type(exc).__name__}）"
    evidence.record("DL5 驗收中止", status="failed", reason=reason)
    print(reason, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
