#!/usr/bin/env python3
"""在既有 qa lab 驗證 GitLab 明確拒絕與同批發版續作。"""

import argparse
import fcntl
from pathlib import Path
import secrets
import sys
import tempfile
from urllib.parse import urlencode
from uuid import UUID

from scenarios import Scenario
from support import CheckFailed, Evidence, require, wait_for
from t11 import Lab, source_at


REJECT_PRODUCTION = "HUSKY_FR1_REJECT_PRODUCTION"


class RecoveryLab(Lab):
    suite = "FR1"


class RecoveryScenario(Scenario):
    suite = "FR1"

    def prepare_candidate(self, board, suffix):
        key = f"fr1-{self.run_id}-{suffix}"
        branch = f"ticket/FR-{int(self.run_id, 16)}-{suffix}"
        sha, _ = self.push(board, branch, f"{suffix}.txt", key)
        self.wait_card(board, branch, "local", sha)
        self.husky.call("POST", board.api_path + "/releases", {"releaseKey": key}, 201)
        data = self.move(board, branch, "local", "release")
        return self.deployment(board, "UAT", data, "release", [sha])


def use_rejection_fixture(source):
    workflow = source / "lab/smoke.gitlab-ci.yml"
    yaml = workflow.read_text(encoding="utf-8")
    require(yaml.count("  rules:\n") == 1, "找不到 QA workflow 規則")
    rule = f"""  rules:
    - if: '$HUSKY_ENVIRONMENT == "PROD" && ${REJECT_PRODUCTION} == "yes"'
      when: never
"""
    workflow.write_text(yaml.replace("  rules:\n", rule, 1), encoding="utf-8")


def verify_recovery(lab, image, scenario, board):
    project = board.project
    uat = scenario.prepare_candidate(board, "first")
    proof = uat["deployments"][0]["evidence"]
    path = f"/releases/{uat['listId']}"
    payload = {"runId": uat["id"], "artifactId": proof["artifactId"]}
    approval = scenario.husky.call("POST", path + "/approvals", payload, 201)
    payload["approvalId"] = approval["id"]
    publish_id = str(UUID(scenario.husky.call("POST", path + "/publish", payload, 202)["id"]))
    publish_path = f"/publishes/{publish_id}"
    rejected_operation, resumed_operation = f"publish-{publish_id}-1", f"publish-{publish_id}-2"

    def pipelines(operation):
        query = urlencode({"name": "husky:" + operation, "source": "api"})
        return lab.gitlab.call("GET", f"{project.api_path}/pipelines?{query}")

    def rejected():
        job = scenario.husky.call("GET", publish_path)
        require(job["status"] not in {"succeeded", "revalidation_required"}, "正式派送結果與預期拒絕不符")
        return job if job["status"] == "retryable" else None

    job = wait_for("GitLab 明確拒絕正式 pipeline", rejected, scenario.timeout)
    require(job.get("code") == "production_dispatch_rejected" and "workflow" in job.get("reason", ""),
            "拒絕狀態或前端處置原因不符")
    require(job["mainSha"] == approval["sha"] == scenario.branch_sha(project, "main"),
            "拒絕後的 main SHA 與核准不符")
    require(pipelines(rejected_operation) == [], "已拒絕的操作出現 GitLab pipeline")
    rejection_code = lab.sql(
        f"SELECT rejection_code FROM {lab.schema}.orchestration_dispatches "
        f"WHERE operation_id='{rejected_operation}' AND closed_at IS NOT NULL"
    )
    require(rejection_code == "workflow_filtered", "拒絕原因碼或關閉狀態不符")
    reservations = lab.sql(
        f"SELECT count(*) FROM {lab.schema}.orchestration_target_reservations WHERE operation_id='{rejected_operation}'"
    )
    require(reservations == "0", "已拒絕的操作仍占用正式目標")
    lab.evidence.record("GitLab 拒絕建立正式 pipeline，Husky 已快轉 main 並顯示可續作", ac=["RR-01", "AC-09"],
                        project_id=project.id, operation_id=rejected_operation, sha=approval["sha"],
                        rejection_code=rejection_code)

    lab.stop_service("worker")
    lab.gitlab.call("PUT", f"{project.api_path}/variables/{REJECT_PRODUCTION}", {"value": "no"})
    lab.launch(image, "worker", ["--network", lab.network])
    for _ in range(2):
        replay = scenario.husky.call("POST", path + "/publish", payload, 202)
        require(replay["id"] == publish_id and replay["approvalId"] == approval["id"], "續作工作或核准不符")

    def completed():
        job = scenario.husky.call("GET", publish_path)
        require(job["status"] not in {"retryable", "revalidation_required"}, "同批續作進入異常狀態")
        return job if job["status"] == "succeeded" else None

    result = wait_for("同批正式發版與封存", completed, scenario.timeout)
    archive = scenario.archive(board, result["archiveId"], approval, uat)
    production = archive["productionDeployment"]
    require(production["environment"] == "PROD" and production["sha"] == approval["sha"]
            and production["artifactId"] == approval["artifactId"], "正式部署證據與核准不符")
    pin = f"refs/heads/preview/production/{publish_id}"
    job_id, digest, operation = scenario.verify_runner(project, uat["id"], pin, production)
    require(operation == resumed_operation and len(pipelines(resumed_operation)) == 1 and pipelines(rejected_operation) == [],
            "正式 pipeline 筆數或操作識別不符")
    require(lab.sql(f"SELECT count(*) FROM {lab.schema}.release_archives WHERE id='{publish_id}'") == "1",
            "同一發版工作的封存筆數不符")
    lab.evidence.record("重啟後續作沿用核准 SHA 與產物，專案 Runner 完成部署並封存一次", ac=["RR-01", "AC-09"],
                        publish_id=publish_id, pipeline_id=production["pipeline"]["id"], deployment_id=production["deploymentId"],
                        runner_id=project.runner_id, job_id=job_id, operation_id=operation, sha=production["sha"],
                        artifact_sha256=digest)

    project.base_sha = approval["sha"]
    next_uat = scenario.prepare_candidate(board, "next")
    next_release, _ = scenario.publish(board, next_uat)
    require(len(scenario.husky.call("GET", board.api_path + "/archives")) == 2, "兩個發版工作的封存筆數不符")
    lab.evidence.record("下一批正式發版完成", ac=["RR-01"], publish_id=next_release["id"], sha=next_release["mainSha"])


def execute(args, evidence, directory, run_id, source):
    commit = source_at(args.revision, source)
    evidence.record("已固定 FR1 驗收提交", commit=commit, run_id=run_id)
    use_rejection_fixture(source)
    lab = RecoveryLab(evidence, run_id)
    try:
        evidence.record("已連上共用 qa lab", postgres_version=lab.check_connections(), network=lab.network)
        image = lab.build(source, commit, directory, dockerfile=source / "scripts/qa/Dockerfile")
        project = lab.create_project("release", source)
        lab.variable(project.api_path, REJECT_PRODUCTION, "yes")
        lab.sql(f"CREATE SCHEMA {lab.schema}")
        scenario = RecoveryScenario(lab.start_api(image), lab.gitlab, evidence, run_id, args.timeout)
        board = scenario.board(scenario.workspace(), project, lab.config["gitlab_internal_url"],
                               lab.config["husky_api_internal_url"], lab.app_env[project.env_key("HOOK_SECRET")])
        scenario.husky = lab.start_worker(image, {"release": board})
        verify_recovery(lab, image, scenario, board)
    finally:
        cleaned = lab.stop(source)
    require(cleaned, "FR1 容器或專案 Runner 回收未確認")
    evidence.record("FR1 GitLab 實機驗收完成", status="scenario_passed", commit=commit, project_id=project.id, schema=lab.schema)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--revision", default="HEAD", help="最終整合提交或 Git ref")
    parser.add_argument("--timeout", type=int, default=240, help="各非同步驗收點的逾時秒數")
    args = parser.parse_args()
    if args.timeout <= 0:
        parser.error("--timeout 必須大於零")
    run_id = secrets.token_hex(6)
    directory = Path(tempfile.mkdtemp(prefix=f"husky-fr1-{run_id}-"))
    evidence = Evidence(directory)
    print(f"證據位置 {directory}", flush=True)
    try:
        with (Path(tempfile.gettempdir()) / "husky-t11-qa-run.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            with tempfile.TemporaryDirectory(prefix="husky-fr1-source-") as source:
                execute(args, evidence, directory, run_id, Path(source))
        return 0
    except CheckFailed as error:
        reason = str(error)
    except BlockingIOError:
        reason = "共用 qa lab 的 Husky API 別名目前由其他驗收使用"
    except (KeyError, TypeError, ValueError, OSError) as error:
        reason = f"FR1 QA 設定、資料契約或執行環境錯誤（{type(error).__name__}）"
    evidence.record("FR1 實機驗收中止", status="failed", reason=reason)
    print(reason, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
