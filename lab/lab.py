#!/usr/bin/env python3
"""Manage the local T11 instance from any checkout."""

import argparse
import fcntl
import hashlib
import json
import os
import re
import secrets
import subprocess
import sys
from pathlib import Path


SOURCE = Path(__file__).resolve().parent
DEFAULT_IMAGES = {
    "LAB_GITLAB_IMAGE": "gitlab/gitlab-ce:latest",
    "LAB_POSTGRES_IMAGE": "postgres:16",
    "LAB_RUNNER_IMAGE": "gitlab/gitlab-runner:alpine-v19.6.1",
    "LAB_FAKE_IMAGE": "python:3.13.7-alpine3.22",
    "LAB_INGRESS_IMAGE": "nginx:alpine",
}
DEFAULT_PORTS = {"LAB_GITLAB_PORT": 19881, "LAB_POSTGRES_PORT": 19882, "LAB_FAKE_PORT": 19883}
INITIAL_SECRETS = ("gitlab-root-password", "postgres-admin-password", "postgres-password", "fake-deploy-token")
RUNTIME_FILES = ("compose.yaml", "nginx.conf", "fake-deploy.py")


def write_private(path, data, mode=0o600):
    temp = path.with_name(f".{path.name}.tmp")
    temp.write_bytes(data)
    temp.chmod(mode)
    temp.replace(path)


def local_docker_endpoint():
    endpoint = os.environ.get("DOCKER_HOST")
    if not endpoint or os.environ.get("DOCKER_CONTEXT"):
        endpoint = subprocess.check_output(
            ["docker", "context", "inspect", "--format", '{{ (index .Endpoints "docker").Host }}'],
            text=True,
        ).strip()
    return endpoint


class Lab:
    def __init__(self, instance):
        if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,31}", instance):
            raise ValueError("實例名稱須由小寫英數字及連字號組成，最多 32 字元。")
        self.instance = instance
        self.project = f"husky-t11-{instance}"
        self.home = Path.home() / ".local" / "state" / "husky" / "t11" / instance
        self.settings_path = self.home / "settings.json"
        self.secrets = self.home / "secrets"
        self.env = {key: val for key, val in os.environ.items() if not key.startswith("COMPOSE_")}
        self.env.pop("DOCKER_CONTEXT", None)
        self.env.pop("DOCKER_HOST", None)
        self.env["COMPOSE_DISABLE_ENV_FILE"] = "1"

    def load(self, create=False):
        self.new = not self.settings_path.is_file()
        if not self.new:
            self.settings = json.loads(self.settings_path.read_text())
        elif create:
            ports = {key: int(os.environ.get(key, value)) for key, value in DEFAULT_PORTS.items()}
            if len(set(ports.values())) != len(ports) or any(not 1024 <= port <= 65535 for port in ports.values()):
                raise ValueError("三個宿主機連接埠須互異，且介於 1024 至 65535。")
            self.settings = {
                "docker_host": local_docker_endpoint(),
                "ports": ports,
                "images": {key: os.environ.get(key, value) for key, value in DEFAULT_IMAGES.items()},
            }
        else:
            raise ValueError(f"實例尚未初始化。請先執行 python3 lab/lab.py --instance {self.instance} up。")

        endpoint = self.settings["docker_host"]
        if not endpoint.startswith("unix:///"):
            raise ValueError("驗收環境需要本機 Docker Unix socket。")
        self.docker_command = ["docker", "--host", endpoint]
        self.env.update({key: str(val) for key, val in self.settings["ports"].items()})
        self.env.update(self.settings["images"])
        self.env.update(LAB_UID=str(os.getuid()), LAB_GID=str(os.getgid()))
        self.env["LAB_NETWORK"] = f"{self.project}_lab"

    def docker(self, *args, capture=False, check=True, input=None, timeout=None):
        return subprocess.run(
            [*self.docker_command, *args], cwd=self.home, env=self.env, text=True,
            capture_output=capture, check=check, input=input, timeout=timeout,
        )

    def compose(self, *args, project=None, file="compose.yaml", **kwargs):
        digest = hashlib.sha256()
        for name in ("nginx.conf", "fake-deploy.py"):
            digest.update((self.home / name).read_bytes())
        self.env["LAB_FIXTURE_REVISION"] = digest.hexdigest()
        return self.docker(
            "compose", "--project-name", project or self.project, "--project-directory", str(self.home),
            "-f", str(self.home / file), *args, **kwargs,
        )

    def secret(self, name):
        return (self.secrets / name).read_text().strip()

    @property
    def gitlab_url(self):
        return f"http://127.0.0.1:{self.settings['ports']['LAB_GITLAB_PORT']}"

    @property
    def fake_url(self):
        return f"http://127.0.0.1:{self.settings['ports']['LAB_FAKE_PORT']}"

    def initialize(self):
        if self.new:
            label = f"label=com.docker.compose.project={self.project}"
            volumes = self.docker("volume", "ls", "-q", "--filter", label, capture=True).stdout
            containers = self.docker("ps", "-aq", "--filter", label, capture=True).stdout
            if volumes.strip() or containers.strip():
                raise ValueError(f"{self.project} 已有 Docker 資料，請復原 {self.settings_path} 或選其他實例。")
            self.secrets.mkdir(exist_ok=True)
            (self.home / "deployments").mkdir(exist_ok=True)
            for name in INITIAL_SECRETS:
                write_private(self.secrets / name, (secrets.token_hex(32) + "\n").encode())
            write_private(self.settings_path, (json.dumps(self.settings, indent=2) + "\n").encode())

        for name in INITIAL_SECRETS:
            if not re.fullmatch(r"[a-f0-9]{64}", self.secret(name)):
                raise ValueError(f"請復原本機憑證檔 {self.secrets / name}。")
        for name in RUNTIME_FILES:
            target = self.home / name
            data = (SOURCE / name).read_bytes()
            if not target.is_file() or target.read_bytes() != data:
                write_private(target, data, mode=0o644)

    def up(self):
        self.initialize()
        for image in self.settings["images"].values():
            found = self.docker("image", "inspect", image, capture=True, check=False)
            if found.returncode:
                self.docker("pull", image)

        self.compose("up", "--detach", "--wait", "--wait-timeout", "900", "--pull", "never")
        password = self.secret("postgres-password")
        sql = f"""
SELECT 'CREATE ROLE husky LOGIN' WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'husky')
\\gexec
ALTER ROLE husky PASSWORD '{password}';
ALTER DATABASE husky OWNER TO husky;
"""
        self.compose(
            "exec", "-T", "--user", "postgres", "postgres", "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-d", "husky",
            input=sql, capture=True,
        )
        self.show_endpoints()

    def show_endpoints(self):
        print(f"Compose 實例 {self.project}")
        print(f"本機狀態 {self.home}")
        print(f"GitLab {self.gitlab_url}")
        print(f"PostgreSQL 127.0.0.1:{self.settings['ports']['LAB_POSTGRES_PORT']}/husky（帳號 husky）")
        print(f"假部署 {self.fake_url}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--instance", default="qa", help="本機實例名稱，預設 qa")
    runner_commands = ("qa-runner", "qa-runner-down", "qa-lines-runner", "qa-lines-runner-down")
    parser.add_argument("command", choices=("up", "smoke", "status", "logs", "down", "qa-config", "qa-lines-config", *runner_commands))
    parser.add_argument("project_id", nargs="?", type=int, help="QA Runner 對應的 GitLab 專案 ID")
    args = parser.parse_args()
    runner_command = args.command in runner_commands
    lines = args.command.startswith("qa-lines-")
    if runner_command and (args.project_id is None or args.project_id < 1):
        parser.error("請提供正整數的 GitLab 專案 ID。")
    if not runner_command and args.project_id is not None:
        parser.error("專案 ID 適用於 QA Runner 操作。")
    os.umask(0o077)
    lab = Lab(args.instance)
    lab.home.mkdir(parents=True, exist_ok=True)
    with (lab.home / ("lines.lock" if lines else "lock")).open("a") as lock:
        if args.command not in {"status", "logs"}:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError as error:
                raise ValueError(f"{lab.project} 有其他操作執行中。") from error
        lab.load(create=args.command == "up")
        if args.command == "up":
            lab.up()
        elif args.command == "smoke":
            from smoke import run_smoke

            run_smoke(lab)
        elif args.command == "status":
            lab.show_endpoints()
            lab.compose("ps", "--all")
        elif args.command == "logs":
            lab.compose("logs", "--tail", "60")
        elif args.command in {"qa-config", "qa-lines-config"}:
            from qa import configure_qa

            configure_qa(lab, lines=lines)
        elif runner_command:
            from qa import manage_qa_runner

            manage_qa_runner(lab, args.project_id, start=not args.command.endswith("-down"), lines=lines)
        else:
            lab.compose("down")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        if isinstance(error, subprocess.CalledProcessError):
            # Captured command output can include credentials from initialization.
            print(f"外部指令失敗（結束碼 {error.returncode}）。可查看 lab/lab.py logs。", file=sys.stderr)
        else:
            print(error, file=sys.stderr)
        sys.exit(1)
