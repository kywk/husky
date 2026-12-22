#!/usr/bin/env python3
"""HA 雙副本驗收入口。

建置同一提交的 API 與 hadb，於拋棄式 schema 啟動兩組獨立程序（各自的埠與私有目錄，
共用同一資料庫），執行程序層情境，再執行 Go 的同程序雙副本故障案例。所有結果寫入
--evidence 目錄的 report.json 與 timeline.jsonl。

預設模式下，尚未修正的缺口列為 GAP 並保持退出碼 0；--strict 時任何 GAP 或 FAIL 都失敗。
"""

from __future__ import annotations

import argparse
import contextlib
import json
import os
import re
import secrets
import shutil
import signal
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request
from dataclasses import asdict, dataclass, field
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
GAP = re.compile(r"known gap \[(HA\d\d) (HA-AC\d\d)\] (.*?)(?: \(set HUSKY_HA_STRICT=1 to fail\))?$")
GO_PACKAGES = ["./internal/gitlabsync", "./internal/plugins", "./internal/server", "./internal/artifacts", "./internal/store"]


@dataclass
class Result:
    case: str
    ac: str
    status: str  # PASS, GAP, FAIL, NOT_RUN
    level: str  # process, in-process
    detail: str = ""
    owner: str = ""


@dataclass
class Report:
    revision: str
    strict: bool
    results: list[Result] = field(default_factory=list)

    def add(self, result: Result) -> None:
        self.results.append(result)
        print(f"[{result.status}] {result.ac} {result.case} {result.detail}", flush=True)

    def failed(self) -> bool:
        bad = {"FAIL", "GAP"} if self.strict else {"FAIL"}
        return any(r.status in bad for r in self.results)


def parse_go_events(lines: list[str]) -> list[Result]:
    """Fold `go test -json` output into one result per HA test."""
    out: dict[str, Result] = {}
    for line in lines:
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        test = event.get("Test", "")
        if not test.startswith("TestHA") or "/" in test:
            continue
        action = event.get("Action")
        if action == "output":
            match = GAP.search(event.get("Output", ""))
            if match:
                out[test] = Result(test, match.group(2), "GAP", "in-process", match.group(3).strip(), match.group(1))
        elif action in ("pass", "fail", "skip"):
            prior = out.get(test)
            if action == "pass":
                out[test] = Result(test, "", "PASS", "in-process")
            elif action == "fail":
                detail = prior.detail if prior else ""
                out[test] = Result(test, prior.ac if prior else "", "FAIL", "in-process", detail, prior.owner if prior else "")
            elif prior is None:
                out[test] = Result(test, "", "NOT_RUN", "in-process", "skipped without HA gap (database missing?)")
    return list(out.values())


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def http(method: str, url: str, body: bytes | None = None, headers: dict[str, str] | None = None, timeout: float = 10) -> int:
    """Return the status code, or 0 when the request timed out or failed."""
    req = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as res:
            return res.status
    except urllib.error.HTTPError as err:
        return err.code
    except (urllib.error.URLError, TimeoutError, OSError):
        return 0


class Replica:
    def __init__(self, name: str, binary: Path, workdir: Path, env: dict[str, str], timeline):
        self.name, self.binary, self.env, self.timeline = name, binary, env, timeline
        self.dir = workdir / name
        self.dir.mkdir(parents=True, exist_ok=True)
        self.port = free_port()
        self.proc: subprocess.Popen | None = None

    @property
    def url(self) -> str:
        return f"http://127.0.0.1:{self.port}"

    def start(self) -> None:
        env = dict(self.env, HUSKY_API_ADDR=f"127.0.0.1:{self.port}", TMPDIR=str(self.dir))
        log = open(self.dir / "api.log", "ab")
        self.proc = subprocess.Popen([str(self.binary)], env=env, cwd=self.dir, stdout=log, stderr=log)
        deadline = time.time() + 30
        while time.time() < deadline:
            with contextlib.suppress(OSError):
                if http("GET", self.url + "/healthz", timeout=1) == 200:
                    self.timeline("start", self.name)
                    return
            if self.proc.poll() is not None:
                raise RuntimeError(f"{self.name} exited, see {self.dir / 'api.log'}")
            time.sleep(0.2)
        raise RuntimeError(f"{self.name} not healthy")

    def kill(self) -> None:
        if self.proc and self.proc.poll() is None:
            self.proc.send_signal(signal.SIGKILL)
            self.proc.wait(10)
            self.timeline("kill", self.name)

    def stop(self) -> None:
        if self.proc and self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(10)
            except subprocess.TimeoutExpired:
                self.proc.kill()


def run(cmd: list[str], env: dict[str, str], **kw) -> str:
    proc = subprocess.run(cmd, env=env, cwd=ROOT, capture_output=True, text=True, **kw)
    if proc.returncode != 0:
        raise RuntimeError(f"{Path(cmd[0]).name} {' '.join(cmd[1:2])} failed: {proc.stderr.strip()[-500:]}")
    return proc.stdout


def scenario_webhook(report: Report, a: Replica, b: Replica, seed: dict, hadb) -> None:
    body = json.dumps({"object_kind": "push", "project_id": int(seed["project"]), "ref": "refs/heads/ticket/HA-1-api", "after": "a" * 40}).encode()
    headers = {"X-Gitlab-Event": "Push Hook", "X-Gitlab-Token": a.env["HUSKY_HA_WEBHOOK_SECRET"], "Idempotency-Key": "ha-delivery-1", "Content-Type": "application/json"}
    path = f"/api/v1/hooks/gitlab/{seed['connection']}"
    first = http("POST", a.url + path, body, headers)
    a.kill()
    second = http("POST", b.url + path, body, headers)
    a.start()
    rows = int(hadb("count", "gitlab_event_inbox").strip())
    sync = http("GET", a.url + f"/api/v1/boards/{seed['board']}/sync", headers={"Authorization": "Bearer " + a.env["HUSKY_DEV_ADMIN_TOKEN"]})
    ok = first == 204 and second == 204 and rows == 1 and sync == 200
    report.add(Result("webhook-kill-resend", "HA-AC01", "PASS" if ok else "FAIL", "process", f"A={first} B={second} rows={rows} query-after-restart={sync}"))
    bad = http("POST", b.url + path, body, dict(headers, **{"X-Gitlab-Token": "wrong", "Idempotency-Key": "ha-delivery-2"}))
    rows = int(hadb("count", "gitlab_event_inbox").strip())
    report.add(Result("webhook-wrong-secret", "HA-AC01", "PASS" if bad == 401 and rows == 1 else "FAIL", "process", f"status={bad} rows={rows}"))


def scenario_readiness(report: Report, replicas: list[Replica]) -> None:
    codes = {r.name: http("GET", r.url + "/readyz") for r in replicas}
    status = "PASS" if all(c == 200 for c in codes.values()) else "GAP"
    report.add(Result("role-readiness", "HA-AC09", status, "process", json.dumps(codes), "" if status == "PASS" else "HA02"))


def scenario_drain(report: Report, a: Replica, b: Replica) -> None:
    """SIGTERM turns A unready first while it still answers; B keeps serving."""
    a.proc.send_signal(signal.SIGTERM)
    time.sleep(0.5)
    ready, health = http("GET", a.url + "/readyz"), http("GET", a.url + "/healthz")
    other = http("GET", b.url + "/readyz")
    a.timeline("sigterm", a.name, ready=ready, health=health)
    a.proc.wait(30)
    ok = ready == 503 and health == 200 and other == 200
    report.add(Result("api-drain-sigterm", "HA-AC09", "PASS" if ok else "FAIL", "process", f"A readyz={ready} healthz={health} B readyz={other} exit={a.proc.returncode}"))
    a.start()


def scenario_database_outage(report: Report, a: Replica, b: Replica, seed: dict, hadb, container: str) -> None:
    """Pause the disposable database: replicas stop taking writes, then recover."""
    body = json.dumps({"object_kind": "push", "project_id": int(seed["project"]), "ref": "refs/heads/ticket/HA-2-api", "after": "b" * 40}).encode()
    headers = {"X-Gitlab-Event": "Push Hook", "X-Gitlab-Token": a.env["HUSKY_HA_WEBHOOK_SECRET"], "Idempotency-Key": "ha-outage-1", "Content-Type": "application/json"}
    path = f"/api/v1/hooks/gitlab/{seed['connection']}"
    before = int(hadb("count", "gitlab_event_inbox").strip())
    subprocess.run(["docker", "pause", container], check=True, capture_output=True)
    a.timeline("db-pause", container)
    try:
        during = [http("GET", r.url + "/readyz", timeout=8) for r in (a, b)]
        write = http("POST", b.url + path, body, headers, timeout=20)
    finally:
        subprocess.run(["docker", "unpause", container], check=True, capture_output=True)
        a.timeline("db-unpause", container)
    deadline, after = time.time() + 30, []
    while time.time() < deadline:
        after = [http("GET", r.url + "/readyz") for r in (a, b)]
        if after == [200, 200]:
            break
        time.sleep(0.5)
    resend = http("POST", a.url + path, body, headers)
    rows = int(hadb("count", "gitlab_event_inbox").strip())
    ok = all(c == 503 for c in during) and write in (0, 503) and after == [200, 200] and resend == 204 and rows == before + 1
    report.add(Result("database-pause-resume", "HA-AC09", "PASS" if ok else "FAIL", "process", f"during={during} write={write} after={after} resend={resend} rows={before}->{rows}"))


def build_revision(revision: str, out: Path, env: dict[str, str]) -> Path:
    """Build cmd/api from a fixed revision via git archive, outside the source tree."""
    src = out / f"src-{revision[:12]}"
    shutil.rmtree(src, ignore_errors=True)
    src.mkdir(parents=True)
    archive = subprocess.run(["git", "archive", revision], cwd=ROOT, capture_output=True, check=True).stdout
    subprocess.run(["tar", "-x", "-C", str(src)], input=archive, check=True)
    binary = out / f"api-{revision[:12]}"
    proc = subprocess.run(["go", "build", "-o", str(binary), "./cmd/api"], cwd=src, env=env, capture_output=True, text=True)
    shutil.rmtree(src, ignore_errors=True)
    if proc.returncode != 0:
        raise RuntimeError(f"build {revision[:12]} failed: {proc.stderr[-500:]}")
    return binary


def scenario_upgrade_rollback(report: Report, old_bin: Path, new_bin: Path, evidence: Path, base: dict, run_hadb, timeline) -> None:
    """Single-node old release -> HA release -> old release again on one schema."""
    schema = "ha_up_" + secrets.token_hex(4)
    url = base["HUSKY_DATABASE_URL"].split("search_path=")[0].rstrip("?&")
    sep = "&" if "?" in url else "?"
    run_hadb("create-empty", schema)
    try:
        single = {k: v for k, v in base.items() if k not in ("HUSKY_HA_ENABLED", "HUSKY_HA_MIGRATION_OWNER", "HUSKY_HA_DRAIN_DELAY")}
        single.update(HUSKY_DATABASE_URL=f"{url}{sep}search_path={schema}", HUSKY_DEV_ADMIN_ENABLED="true", HUSKY_DEV_ADMIN_TOKEN=secrets.token_hex(16))
        old = Replica("api-old", old_bin, evidence, single, timeline)
        old.start()
        seed = json.loads(run_hadb("seed", schema))
        body = json.dumps({"object_kind": "push", "project_id": int(seed["project"]), "ref": "refs/heads/ticket/HA-3-api", "after": "c" * 40}).encode()
        headers = {"X-Gitlab-Event": "Push Hook", "X-Gitlab-Token": single["HUSKY_HA_WEBHOOK_SECRET"], "Idempotency-Key": "ha-upgrade-1", "Content-Type": "application/json"}
        path = f"/api/v1/hooks/gitlab/{seed['connection']}"
        first = http("POST", old.url + path, body, headers)
        old.stop()
        ha_env = dict(single, HUSKY_HA_ENABLED="true", HUSKY_HA_MIGRATION_OWNER="true", HUSKY_HA_DRAIN_DELAY="0s")
        new = Replica("api-new", new_bin, evidence, ha_env, timeline)
        new.start()
        ready = http("GET", new.url + "/readyz")
        replay = http("POST", new.url + path, body, headers)
        new.stop()
        back = Replica("api-rollback", old_bin, evidence, single, timeline)
        back.start()
        sync = http("GET", back.url + f"/api/v1/boards/{seed['board']}/sync", headers={"Authorization": "Bearer " + single["HUSKY_DEV_ADMIN_TOKEN"]})
        again = http("POST", back.url + path, body, headers)
        back.stop()
        rows = int(run_hadb("count", schema, "gitlab_event_inbox").strip())
        jobs = int(run_hadb("count", schema, "plugin_jobs").strip())
        ok = first == 204 and ready == 200 and replay == 204 and sync == 200 and again == 204 and rows == 1 and jobs == 0
        report.add(Result("upgrade-ha-rollback", "HA-AC10", "PASS" if ok else "FAIL", "process",
                          f"old={first} new readyz={ready} replay={replay} rollback sync={sync} resend={again} inbox={rows} plugin_jobs={jobs}"))
    finally:
        run_hadb("drop", schema)


def scenario_login_limit(report: Report, a: Replica, b: Replica) -> None:
    codes = []
    for i in range(6):
        target = a if i % 2 == 0 else b
        body = json.dumps({"username": "ha-user", "password": "wrong"}).encode()
        codes.append(http("POST", target.url + "/auth/login", body, {"Content-Type": "application/json", "Origin": "https://husky.example", "X-Forwarded-For": f"198.51.100.{i + 1}"}))
    status = "PASS" if 429 in codes else "GAP"
    report.add(Result("login-limit-alternating", "HA-AC07", status, "process", f"codes={codes}", "" if status == "PASS" else "HA04"))


def ldap_env(workdir: Path) -> dict[str, str]:
    secret = workdir / "bind-password"
    secret.write_text("unused\n")
    secret.chmod(0o400)
    ca = workdir / "ldap-ca.pem"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "ed25519", "-nodes", "-subj", "/CN=ha-ldap", "-days", "1", "-keyout", str(workdir / "ldap-ca.key"), "-out", str(ca)], check=True, capture_output=True)
    return {
        "HUSKY_AUTH_MODE": "ldap", "HUSKY_PUBLIC_BASE_URL": "https://husky.example/husky",
        "HUSKY_LDAP_URL": f"ldaps://127.0.0.1:{free_port()}", "HUSKY_LDAP_CA_FILE": str(ca),
        "HUSKY_LDAP_BIND_DN": "cn=reader,dc=example", "HUSKY_LDAP_BIND_PASSWORD_FILE": str(secret),
        "HUSKY_LDAP_BASE_DN": "dc=example", "HUSKY_LDAP_REQUIRED_GROUP_DN": "cn=staff,dc=example", "HUSKY_LDAP_TIMEOUT": "1s",
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--evidence", required=True, type=Path, help="證據目錄，須位於 ~/workspace 下")
    parser.add_argument("--strict", action="store_true", help="GAP 也視為失敗（HA10）")
    parser.add_argument("--skip-go", action="store_true", help="只跑程序層情境")
    parser.add_argument("--keep", action="store_true", help="保留 schema 供追查")
    parser.add_argument("--old-revision", help="單機舊版提交；提供時驗證升級、HA 啟動與回退")
    parser.add_argument("--db-container", help="拋棄式 PostgreSQL 容器名稱；提供時以 docker pause 模擬資料庫中斷")
    args = parser.parse_args(argv)
    evidence = args.evidence.resolve()
    workspace = (Path.home() / "workspace").resolve()
    if workspace not in evidence.parents:
        print("錯誤：--evidence 必須位於 ~/workspace 下", file=sys.stderr)
        return 2
    if not os.environ.get("HUSKY_TEST_DATABASE_URL"):
        print("錯誤：需要 HUSKY_TEST_DATABASE_URL（拋棄式資料庫）", file=sys.stderr)
        return 2
    evidence.mkdir(parents=True, exist_ok=True)
    revision = run(["git", "rev-parse", "HEAD"], dict(os.environ)).strip()
    report = Report(revision, args.strict)
    timeline_file = open(evidence / "timeline.jsonl", "a")

    def timeline(event: str, who: str, **extra) -> None:
        timeline_file.write(json.dumps({"at": time.time(), "event": event, "who": who, **extra}) + "\n")
        timeline_file.flush()

    env = dict(os.environ, HUSKY_GITLAB_ALLOWED_HOSTS="gitlab.example", HUSKY_ALLOWED_SECRET_REFS="HUSKY_HA_GITLAB_TOKEN,HUSKY_HA_WEBHOOK_SECRET")
    schema = "ha_" + secrets.token_hex(6)
    bin_dir = evidence / "bin"
    run(["go", "build", "-o", str(bin_dir / "api"), "./cmd/api"], env)
    run(["go", "build", "-o", str(bin_dir / "hadb"), "./scripts/qa/hadb"], env)

    def hadb(*cmd: str) -> str:
        return run([str(bin_dir / "hadb"), cmd[0], schema, *cmd[1:]], env)

    hadb("create")
    timeline("schema", "hadb", schema=schema)
    replicas: list[Replica] = []
    try:
        url = env["HUSKY_TEST_DATABASE_URL"]
        sep = "&" if "?" in url else "?"
        base = {k: v for k, v in env.items() if not k.startswith("HUSKY_") or k in ("HUSKY_GITLAB_ALLOWED_HOSTS", "HUSKY_ALLOWED_SECRET_REFS")}
        base.update({"HUSKY_DATABASE_URL": f"{url}{sep}search_path={schema}", "HUSKY_EMBEDDED_WORKER": "false", "HUSKY_HA_ENABLED": "true",
                     "HUSKY_HA_WEBHOOK_SECRET": secrets.token_hex(16), "HUSKY_HA_GITLAB_TOKEN": "unused"})
        dev = dict(base, HUSKY_DEV_ADMIN_ENABLED="true", HUSKY_DEV_ADMIN_TOKEN=secrets.token_hex(16), HUSKY_HA_DRAIN_DELAY="3s")
        seed = json.loads(hadb("seed"))
        a, b = Replica("api-a", bin_dir / "api", evidence, dev, timeline), Replica("api-b", bin_dir / "api", evidence, dev, timeline)
        replicas += [a, b]
        a.start()
        b.start()
        scenario_readiness(report, [a, b])
        scenario_webhook(report, a, b, seed, hadb)
        scenario_drain(report, a, b)
        if args.db_container:
            scenario_database_outage(report, a, b, seed, hadb, args.db_container)
        else:
            report.add(Result("database-pause-resume", "HA-AC09", "NOT_RUN", "process", "需要 --db-container"))
        report.add(Result("machine-channel-two-hosts", "HA-AC03~05", "NOT_RUN", "process", "雙程序外掛 Worker 與兩台 Linux Runner 實機需 Infrastructure 環境；同程序雙副本案例見 Go 結果"))
        ldap = dict(base, **ldap_env(evidence))
        c, d = Replica("api-ldap-a", bin_dir / "api", evidence, ldap, timeline), Replica("api-ldap-b", bin_dir / "api", evidence, ldap, timeline)
        replicas += [c, d]
        c.start()
        d.start()
        scenario_login_limit(report, c, d)
        if args.old_revision:
            old_bin = build_revision(args.old_revision, bin_dir, env)
            scenario_upgrade_rollback(report, old_bin, bin_dir / "api", evidence, base,
                                      lambda *cmd: run([str(bin_dir / "hadb"), *cmd], env), timeline)
        else:
            report.add(Result("upgrade-ha-rollback", "HA-AC10", "NOT_RUN", "process", "需要 --old-revision"))
    except Exception as err:  # noqa: BLE001 - record and continue to cleanup
        report.add(Result("process-harness", "", "FAIL", "process", str(err)))
    finally:
        for r in replicas:
            r.stop()
        if not args.keep:
            hadb("drop")
    if not args.skip_go:
        go_env = dict(env, HUSKY_HA_STRICT="1" if args.strict else "0")
        proc = subprocess.run(["go", "test", "-p", "1", "-count=1", "-json", "-run", "TestHA", *GO_PACKAGES], env=go_env, cwd=ROOT, capture_output=True, text=True)
        (evidence / "go-test.jsonl").write_text(proc.stdout)
        for r in parse_go_events(proc.stdout.splitlines()):
            report.add(r)
        if proc.returncode != 0 and not any(r.status == "FAIL" for r in report.results):
            report.add(Result("go-test", "", "FAIL", "in-process", proc.stderr[-2000:]))
    (evidence / "report.json").write_text(json.dumps({"revision": report.revision, "strict": report.strict, "results": [asdict(r) for r in report.results]}, ensure_ascii=False, indent=2))
    shutil.rmtree(bin_dir, ignore_errors=True)
    print(f"證據：{evidence}")
    return 1 if report.failed() else 0


if __name__ == "__main__":
    sys.exit(main())
