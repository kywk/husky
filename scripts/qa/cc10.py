#!/usr/bin/env python3
"""在 cc10-control 專用 lab 從最終整合提交執行 CC10 實機驗收。"""

import argparse
import fcntl
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit

from cc10_lab import CI_FILES, INSTANCE, ISSUER, ControlLab, runtime_for_cc10
from cc10_scenario import ControlScenario
from support import CheckFailed, Evidence, require
from t11 import command, source_at


def final_source(revision, source):
    head = command(["git", "rev-parse", "HEAD"], "讀取驗收 checkout 的 HEAD").decode().strip()
    require(head == revision, "請從最終整合提交的 checkout 執行 CC10")
    command(["git", "diff", "--quiet", revision, "--", "lab", "scripts/qa"], "核對 lab 與驗收入口屬於指定提交")
    require(not command(["git", "ls-tree", "--name-only", revision, "--", "TOKEN"], "核對匯出範圍"),
            "驗收建置只接受根目錄無 TOKEN 的產品提交")
    commit = source_at(revision, source, CI_FILES)
    migrations = source / "internal/store/migrations"
    require(all(list(migrations.glob(f"{number}_*.sql")) for number in ("0024", "0025", "0026")) and
            (source / "scripts/qa/cc10.py").is_file() and (source / "internal/webhooks/worker.go").is_file()
            and (source / "internal/domain/target_ci.go").is_file(), "最終提交須包含 CC07、CC08、CC09 與 CC10 驗收入口")
    return commit


def execute(args, evidence, directory, run_id):
    runtime = runtime_for_cc10()
    lab = ControlLab(evidence, run_id, runtime)
    if args.check:
        lab.preflight()
        evidence.record("CC10 前置檢查完成", status="preflight_only", instance=INSTANCE)
        return

    with (runtime.home / "lock").open("a") as lock, tempfile.TemporaryDirectory(prefix="husky-cc10-source-") as tmp:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise CheckFailed("cc10-control 正在執行其他 lab 操作") from None
        scratch = Path(tmp)
        source = scratch / "source"
        source.mkdir()
        commit = final_source(args.revision, source)
        lab.preflight()
        evidence.record("已固定 CC10 產品與 CI 版本", commit=commit, run_id=run_id, instance=INSTANCE,
                        webhook_mode="https_receiver" if args.webhook_receiver else "paused_outbox")
        lab.configure(scratch, directory, args.webhook_receiver)
        image = lab.build(source, commit, directory, dockerfile=source / "scripts/qa/Dockerfile")
        lab.build_runner(source, commit, directory)
        with lab.gitlab_issuer(scratch):
            try:
                lab.start_tls(source)
                project = lab.create_project("release", source)
                lab.sql(f"CREATE SCHEMA {lab.schema}")
                scenario = ControlScenario(lab, lab.start_api(image), evidence, runtime.home / "deployments", args.timeout)
                workspace = scenario.workspace()
                board = scenario.board(workspace, project, ISSUER, lab.config["husky_api_internal_url"],
                                       lab.app_env[project.env_key("HOOK_SECRET")])
                scenario.husky = lab.start_worker(image, {project.role: board})
                scenario.exercise(board, image)
            finally:
                cleaned = lab.stop(source)
            require(cleaned, "CC10 容器或 QA Runner 回收未確認，請查閱 evidence.jsonl")
        evidence.record("CC10 實機情境完成", status="scenario_passed", commit=commit, run_id=run_id,
                        workspace_id=workspace, board_id=board.id, project_id=project.id, schema=lab.schema,
                        webhook_delivered=bool(args.webhook_receiver))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true", help="核對 lab 連線、隔離網路、專用 PAT 與 smoke 證據")
    mode.add_argument("--revision", help="最終整合的完整 40 碼 Git SHA")
    parser.add_argument("--instance", default=INSTANCE, choices=(INSTANCE,), help="CC10 專用 lab")
    parser.add_argument("--timeout", type=int, default=240, help="各非同步驗收點的等待秒數")
    parser.add_argument("--webhook-receiver", help="平台核准的 CC09 HTTPS 測試接收端 base URL")
    args = parser.parse_args()
    if args.timeout <= 0 or (not args.check and not re.fullmatch(r"[0-9a-f]{40}", args.revision)):
        parser.error("請指定完整整合 SHA 及正數的 --timeout")
    if args.webhook_receiver:
        if args.check:
            parser.error("--webhook-receiver 適用於最終提交的實機執行")
        try:
            address = urlsplit(args.webhook_receiver)
            port = address.port
        except ValueError:
            parser.error("--webhook-receiver 的 HTTPS 網址無效")
        if (address.scheme != "https" or not address.hostname or "." not in address.hostname or
                port == 0 or address.username is not None or
                any(char in args.webhook_receiver for char in ("?", "#", "\\")) or
                any(char.isspace() for char in args.webhook_receiver)):
            parser.error("--webhook-receiver 須使用核准的 HTTPS DNS 名稱，並省略帳密、query 和 fragment")
        args.webhook_receiver = args.webhook_receiver.rstrip("/")

    os.umask(0o077)
    run_id = secrets.token_hex(6)
    directory = Path(tempfile.mkdtemp(prefix=f"husky-cc10-{run_id}-"))
    evidence = Evidence(directory)
    print(f"證據位置 {directory}", flush=True)
    try:
        execute(args, evidence, directory, run_id)
        return 0
    except CheckFailed as exc:
        reason = str(exc)
    except KeyboardInterrupt:
        reason = "CC10 驗收已中斷"
    except (OSError, KeyError, TypeError, ValueError, subprocess.SubprocessError) as exc:
        reason = f"CC10 設定、資料契約或執行環境錯誤（{type(exc).__name__}）"
    evidence.record("CC10 驗收中止", status="failed", reason=reason)
    print(reason, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
