"""單機 Compose 發布。預設只解析設定，不連線到 Docker daemon。"""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parent


def compose(*args):
    # 固定設定來源，避免呼叫端覆寫映像、專案或 profile。
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("COMPOSE_", "HUSKY_"))}
    result = subprocess.run(
        ["docker", "compose", "--env-file", ".env", "-f", "compose.yaml", *args],
        cwd=ROOT, env=env, capture_output=True, check=True,
    )
    return result.stdout


def preflight():
    for name in (".env", "husky.env"):
        path = ROOT / name
        if not path.is_file() or path.stat().st_mode & 0o077:
            sys.exit(f"請建立 {name} 並限制為擁有者可讀寫（0600）。")
    if not (ROOT / "secrets").is_dir():
        sys.exit("請先建立 secrets 目錄。")
    # 解析結果含機密，不寫檔、不轉印 Compose 訊息。
    model = json.loads(compose("config", "--format", "json"))
    services = model["services"]
    if set(services) != {"api", "worker", "postgres"} or model["name"] != "husky":
        sys.exit("僅支援預設 husky 單機三服務，其他拓撲請依手冊操作。")
    image = services["api"]["image"]
    if (image.startswith("registry.example/") or image.endswith(":latest")
            or not re.fullmatch(r"[^:@]+(?::[\w.-]+)?@sha256:[a-f0-9]{64}|[^:@]+:[\w.-]+", image.split("/")[-1])):
        sys.exit("請指定實際的 HUSKY_IMAGE 版本或 digest。")
    password = services["postgres"]["environment"]["POSTGRES_PASSWORD"]
    if not re.fullmatch("[A-Za-z0-9]{16,}", password):
        sys.exit("HUSKY_POSTGRES_PASSWORD 須至少 16 個英數字元。")
    settings = services["api"]["environment"]
    if settings.get("HUSKY_HA_ENABLED", "false").lower() not in ("false", "0"):
        sys.exit("HA 請依專用流程操作。")
    required = ("HUSKY_GITLAB_ALLOWED_HOSTS", "HUSKY_PUBLIC_BASE_URL",
                "HUSKY_LDAP_URL", "HUSKY_LDAP_BASE_DN")
    for key in required:
        value = settings.get(key) or ""
        if not value.strip() or ".example" in value:
            sys.exit(f"請設定 {key} 並移除範例位址。")
    if settings.get("HUSKY_AUTH_MODE") != "ldap" or not settings["HUSKY_PUBLIC_BASE_URL"].startswith("https://"):
        sys.exit("需要 LDAP 具名登入及 HTTPS 公開網址。")
    if not (settings["HUSKY_LDAP_URL"].startswith("ldaps://") or
            (settings["HUSKY_LDAP_URL"].startswith("ldap://") and
             settings.get("HUSKY_LDAP_STARTTLS") == "true")):
        sys.exit("LDAP 需要 LDAPS 或 StartTLS。")
    if not settings.get("HUSKY_LDAP_REQUIRED_GROUP_DN") and settings.get("HUSKY_LDAP_ALLOW_ANY_USER") != "true":
        sys.exit("請明確設定 LDAP 群組政策。")
    if settings.get("HUSKY_LDAP_BIND_DN"):
        path = settings.get("HUSKY_LDAP_BIND_PASSWORD_FILE", "")
        if not re.fullmatch(r"/etc/husky/[\w.-]+", path) or not (ROOT / "secrets" / Path(path).name).is_file():
            sys.exit("請確認 LDAP Bind 密碼檔位於 secrets 直屬目錄。")
    for ref in settings.get("HUSKY_ALLOWED_SECRET_REFS", "").split(","):
        if ref.strip() and settings.get(ref.strip()) in (None, "", "change-me"):
            sys.exit("請補齊 HUSKY_ALLOWED_SECRET_REFS 對應值。")
    print("單機設定預檢通過。", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", nargs="?", default="check", choices=["check", "apply", "health"])
    action = parser.parse_args().action
    preflight()
    if action == "check":
        return
    if action == "apply":
        compose("pull", "api", "worker")
        compose("up", "-d", "--wait", "--wait-timeout", "180")
    for service, port in (("api", 8080), ("worker", 9090)):
        compose("exec", "-T", service, "wget", "-T", "5", "-q", "-O", "/dev/null",
                f"http://127.0.0.1:{port}/readyz")
        print(f"{service} 已就緒。")


if __name__ == "__main__":
    try:
        main()
    except subprocess.CalledProcessError as error:
        sys.exit(f"Compose {error.cmd[6]} 失敗，請依手冊檢查設定與服務狀態。")
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        sys.exit("請確認 Docker Compose 版本、檔案權限與設定格式。")
