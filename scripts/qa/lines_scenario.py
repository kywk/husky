"""DL5 的產品 API 操作與 GitLab Runner 證據核對。"""

from dataclasses import dataclass
from datetime import datetime
from hashlib import sha256
import json
import re
from urllib.parse import urlencode

from scenarios import Scenario
from support import CheckFailed, require, segment, wait_for


SHARED = "dev-shared"
PUBLIC = "uat-public"
INTERNAL = "uat-internal"
UAT_TARGETS = (PUBLIC, INTERNAL)
SUCCESS_BRANCH = "deploy/qa-canary"
LINE_TARGETS = {"formal": PUBLIC, "internal": INTERNAL}
TERMINAL = {"succeeded", "failed", "blocked", "superseded"}


def target_environment(target):
    return f"dl5/{target}"


@dataclass
class Delivery:
    operation_id: str
    pipeline_id: str
    deployment_id: str
    job_id: int
    artifact: bytes
    dispatched_at: datetime
    finished_at: datetime


class DeploymentLinesScenario(Scenario):
    suite = "DL5"

    def __init__(self, lab, husky, evidence, receipts, timeout):
        super().__init__(husky, lab.gitlab, evidence, lab.run_id, timeout)
        self.lab = lab
        self.receipts = receipts

    def configure(self, board):
        path = board.api_path + "/lines"
        before = self.husky.call("GET", path)
        lines = [{"id": line, "name": name, "stages": [
            {"id": "dev", "name": "DEV", "kind": "deploy", "targetId": SHARED},
            {"id": "uat", "name": "UAT", "kind": "deploy", "targetId": LINE_TARGETS[line]},
        ]} for line, name in (("formal", "正式"), ("internal", "內測"))]
        targets = [
            {"id": SHARED, "name": "共用 DEV", "environment": target_environment(SHARED)},
            {"id": PUBLIC, "name": "正式 UAT", "environment": target_environment(PUBLIC)},
            {"id": INTERNAL, "name": "內測 UAT", "environment": target_environment(INTERNAL), "successBranch": SUCCESS_BRANCH},
        ]
        updated = self.husky.call("PUT", path, {"expectedRevision": before["revision"],
                                  "lines": before["lines"] + lines, "targets": before["targets"] + targets})
        require(updated["revision"] > before["revision"] and updated["configRevision"] > before["configRevision"],
                "部署線設定修訂未遞增")
        require(updated["localListId"] == before["localListId"] and updated["lines"][-2:] == lines
                and updated["targets"][-len(targets):] == targets,
                "兩條部署線的階段或共用 local 收件區不符設定")
        self.evidence.record("正式與內測部署線設定完成", ac=["DL-02"], board_id=board.id,
                             config_revision=updated["configRevision"], targets=targets)

    def assign(self, board, card):
        path = board.api_path + "/lines"
        config = self.husky.call("GET", path)
        destinations = [{"lineId": line, "stageId": "dev"} for line in LINE_TARGETS]
        updated = self.husky.call("PATCH", path + "/assignments", {
            "expectedRevision": config["revision"], "operation": "add",
            "cardId": card["id"], "destinations": destinations,
        })
        assignments = [item for item in updated["assignments"] if item["cardId"] == card["id"]]
        require(len({item["id"] for item in assignments}) == len(assignments) == 2
                and {(item["lineId"], item["stageId"]) for item in assignments} == {(line, "dev") for line in LINE_TARGETS},
                "同一來源卡未同時取得兩條部署線的 DEV 指派")
        self.evidence.record("同一來源卡已指派到正式與內測 DEV", ac=["DL-03"], card_id=card["id"],
                             card_sha=card["sha"], assignments=[item["id"] for item in assignments])
        return updated["configRevision"]

    @staticmethod
    def runtime_path(board):
        return board.api_path + "/deployment-lines"

    def target(self, board, target):
        result = self.husky.call("GET", self.runtime_path(board) + f"/targets/{segment(target)}/runtime")
        require(result["targetId"] == target and result["targetEnvironment"] == target_environment(target),
                "目標觀測回傳了不同的實體部署目標")
        return result

    def check_current(self, board, run, delivery):
        current = self.target(board, run["targetId"]).get("current")
        require(current and current["runId"] == run["id"] and current["candidateId"] == run["candidateId"]
                and current["sha"] == run["candidateSha"] and current["artifactId"] == run["artifactId"]
                and str(current["pipeline"]["id"]) == delivery.pipeline_id
                and str(current["deploymentId"]) == delivery.deployment_id,
                f"目標 {run['targetId']} 的現行版本與部署證據不一致")
        return current

    def terminal_run(self, board, ident, desired_status):
        path = self.runtime_path(board) + "/runs/" + segment(ident)

        def observe():
            run = self.husky.call("GET", path)
            if run["status"] not in TERMINAL:
                return None
            require(run["id"] == ident and run["status"] == desired_status,
                    f"run {ident} 終止狀態為 {run['status']}，預期 {desired_status}")
            return run

        return wait_for(f"run {ident} 進入 {desired_status}", observe, self.timeout)

    def prove_delivery(self, project, run, *, source_artifact=None, failed=False):
        attempt = run["deployments"][-1]
        status = "failed" if failed else "success"
        expected_attempt = "deployment_failed" if failed else "succeeded"
        require(attempt["status"] == expected_attempt, "Husky 部署嘗試狀態錯誤")
        operation = attempt["operationId"]
        require(re.fullmatch(r"[A-Za-z0-9_-]{1,128}", operation), "部署操作 ID 不符 lab 格式")
        pipeline_id = str(attempt["pipeline"]["id"])
        path = project.api_path
        pipeline_path = f"{path}/pipelines/{segment(pipeline_id)}"
        pipeline = self.gitlab.call("GET", pipeline_path)
        sha = run["candidateSha"]
        environment = target_environment(run["targetId"])
        require(run["targetEnvironment"] == environment and str(pipeline["id"]) == pipeline_id
                and pipeline["name"] == f"husky:{operation}" and pipeline["source"] == "api"
                and pipeline["sha"] == sha and pipeline["status"] == status
                and pipeline["ref"] == run["previewRef"].removeprefix("refs/heads/"),
                f"GitLab pipeline {pipeline_id} 未使用該次操作的候選 SHA 與 ref")
        variables = {entry["key"]: entry["value"] for entry in self.gitlab.call("GET", pipeline_path + "/variables")}
        digest = sha256(source_artifact).hexdigest() if source_artifact is not None else None
        require(variables["HUSKY_RUN_ID"] == run["id"] and variables["HUSKY_OPERATION_ID"] == operation
                and variables["HUSKY_CANDIDATE_SHA"] == sha and variables["HUSKY_ENVIRONMENT"] == environment
                and (variables.get("HUSKY_ARTIFACT_ID") or None) == (f"sha256:{digest}" if digest else None),
                f"GitLab pipeline {pipeline_id} 的派送變數與候選或目標不符")
        deployment_id = str(attempt["deploymentId"])
        deployment = self.gitlab.call("GET", f"{path}/deployments/{segment(deployment_id)}")
        require(deployment["status"] == status and deployment["sha"] == sha
                and deployment["environment"]["name"] == environment,
                f"GitLab deployment {deployment_id} 的目標、版本或結果錯誤")
        job_id = deployment["deployable"]["id"]
        job_path = f"{path}/jobs/{segment(job_id)}"
        job = self.gitlab.call("GET", job_path)
        require(job["name"] == "deploy_fake" and job["status"] == status
                and str(job["pipeline"]["id"]) == pipeline_id and job["runner"]["id"] == project.runner_id,
                f"部署 job {job_id} 未由該專案的 DL5 Runner 以預期結果完成")
        artifacts = job_path + "/artifacts"
        artifact = self.gitlab.call("GET", artifacts + "/artifact.txt", raw=True)
        expected_bytes = source_artifact if source_artifact is not None else f"{sha}\n{job_id}\n".encode()
        require(artifact == expected_bytes, f"Runner job {job_id} 的產物內容與原始產物不符")
        digest = sha256(artifact).hexdigest()
        marker = self.gitlab.call("GET", artifacts + "/husky-dl5-result.txt", raw=True)
        receipt = self.receipts / f"{operation}.json"
        if not failed:
            artifact_id = f"sha256:{digest}"
            expected = {"operation_id": operation, "run_id": run["id"], "candidate_sha": sha, "environment": environment,
                        "artifact_id": artifact_id, "artifact_sha256": digest}
            result = self.gitlab.call("GET", artifacts + "/husky-deployment.json")
            proof = attempt["evidence"]
            require(marker == b"deployed\n" and result == expected and receipt.is_file()
                    and json.loads(receipt.read_text()) == expected
                    and proof["sha"] == sha and proof["artifactId"] == run["artifactId"] == artifact_id
                    and str(proof["deploymentId"]) == deployment_id and str(proof["pipeline"]["id"]) == pipeline_id,
                    f"Runner job {job_id} 的 GitLab artifact、假部署收據或 Husky 證據不一致")
        else:
            require(marker == b"fixture_target_failure\n" and not receipt.exists() and not attempt.get("evidence"),
                    f"Runner job {job_id} 的失敗與 fixture 預期不符")
        self.evidence.record("已核對 GitLab pipeline、Runner job 與部署結果", ac=["DL-04", "DL-05"],
                             project_id=project.id, line_id=run.get("lineId"), target_id=run["targetId"],
                             environment=environment, status=status, candidate_id=run["candidateId"],
                             run_id=run["id"], operation_id=operation, sha=sha, artifact_sha256=digest,
                             pipeline_id=pipeline_id, deployment_id=deployment_id, job_id=job_id, runner_id=project.runner_id,
                             dispatched_at=pipeline["created_at"], finished_at=job["finished_at"])
        return Delivery(operation, pipeline_id, deployment_id, job_id, artifact,
                        datetime.fromisoformat(pipeline["created_at"]), datetime.fromisoformat(job["finished_at"]))

    def shared_source(self, board, card, config_revision):
        query = urlencode({"stageId": "dev", "cardId": card["id"]})

        def enqueued():
            runs = self.husky.call("GET", self.runtime_path(board) + "/runs?" + query)
            matches = [run for run in runs if run["lineId"] in LINE_TARGETS]
            require(len(matches) == len({run["lineId"] for run in matches}), "同一 DEV 階段建立了重複 run")
            return matches if len(matches) == len(LINE_TARGETS) else None

        runs = wait_for("兩條線的共用 DEV run", enqueued, self.timeout)
        candidates = []
        for item in runs:
            run = self.terminal_run(board, item["id"], "succeeded")
            snapshot = run["snapshot"]
            require(run["targetId"] == SHARED and run["candidateId"] == run["id"]
                    and run["configurationRevision"] == config_revision and snapshot["baseSha"] == board.project.base_sha
                    and [(item["cardId"], item["sha"]) for item in snapshot["cards"]] == [(card["id"], card["sha"])]
                    and [step["status"] for step in run["steps"]] == ["merged"] and len(run["deployments"]) == 1,
                    "共用 DEV run 未固定部署線設定、基底或工單 SHA")
            candidates.append((run, self.prove_delivery(board.project, run)))
        first, last = sorted(candidates, key=lambda item: item[1].dispatched_at)
        run, delivery = last
        require(first[1].finished_at <= delivery.dispatched_at, "同一實體目標在前一筆 job 完成前再次派送 pipeline")
        current = self.check_current(board, run, delivery)
        require(current["lineId"] == run["lineId"] and current["stageId"] == "dev", "共用目標未回報現行版本所屬部署線")
        self.evidence.record("共用 DEV 依序派送，現行版本來自最後完成的部署線", ac=["DL-04"],
                             target_id=SHARED, pipeline_order=[first[1].pipeline_id, delivery.pipeline_id],
                             current_run_id=run["id"], current_line_id=run["lineId"])
        return run, delivery, {first[1].pipeline_id, delivery.pipeline_id}

    def fanout(self, board, candidate):
        config = self.husky.call("GET", board.api_path + "/lines")
        route = self.runtime_path(board) + f"/candidates/{segment(candidate['candidateId'])}/deployments"
        result = self.husky.call("POST", route, {"expectedRevision": config["revision"], "targetIds": UAT_TARGETS}, 202)
        by_target = {run["targetId"]: run["id"] for run in result["runs"]}
        require(by_target.keys() == set(UAT_TARGETS) and len(result["runs"]) == len(set(by_target.values())) == 2,
                "候選派送未針對兩個目標各建立一筆 run")
        return by_target

    def exercise(self, board):
        self.configure(board)
        branch = f"ticket/DLQA-{int(self.run_id, 16)}"
        sha, hook_event = self.push(board, branch, "dl5-ticket.txt", "DL5 fixture\n")
        card = self.wait_card(board, branch, "local", sha)
        self.no_pipeline(board.project)
        self.evidence.record("GitLab push webhook 建立共用 local 來源卡", ac=["DL-03"], hook_event=hook_event,
                             project_id=board.project.id, card_id=card["id"], card_sha=sha)
        config_revision = self.assign(board, card)
        candidate, origin, pipeline_ids = self.shared_source(board, card, config_revision)

        self.lab.variable(board.project.api_path, "HUSKY_DL5_ARTIFACT_JOB_ID", str(origin.job_id))
        fail_variable = "HUSKY_DL5_FAIL_TARGET"
        self.lab.variable(board.project.api_path, fail_variable, target_environment(INTERNAL))
        targets = self.fanout(board, candidate)

        public_run = self.terminal_run(board, targets[PUBLIC], "succeeded")
        failed_run = self.terminal_run(board, targets[INTERNAL], "failed")
        public = self.prove_delivery(board.project, public_run, source_artifact=origin.artifact)
        failed = self.prove_delivery(board.project, failed_run, source_artifact=origin.artifact, failed=True)
        self.check_current(board, public_run, public)
        require(not self.target(board, INTERNAL).get("current"), "失敗的內測部署意外成為現行版本")
        branch_path = board.project.api_path + f"/repository/branches/{segment(SUCCESS_BRANCH)}"
        self.gitlab.call("GET", branch_path, status=404)
        require(len(public_run["deployments"]) == len(failed_run["deployments"]) == 1,
                "重試前每個 fanout 目標應有一筆部署嘗試")

        self.gitlab.call("DELETE", board.project.api_path + "/variables/" + fail_variable, status=204)
        retry_path = self.runtime_path(board) + f"/runs/{segment(failed_run['id'])}/retry"
        self.husky.call("POST", retry_path, status=202)
        retry_run = self.terminal_run(board, failed_run["id"], "succeeded")
        retry = self.prove_delivery(board.project, retry_run, source_artifact=origin.artifact)
        require(len(retry_run["deployments"]) == 2 and retry_run["deployments"][0]["operationId"] == failed.operation_id
                and retry_run["deployments"][0]["status"] == "deployment_failed" and retry.operation_id != failed.operation_id,
                "內測重試未保留第一次失敗及新的操作 ID")
        for run in (public_run, failed_run, retry_run):
            require(run["candidateId"] == candidate["candidateId"] and run["candidateSha"] == candidate["candidateSha"],
                    "fanout 或重試使用了不同的候選或 SHA")
        self.check_current(board, retry_run, retry)
        self.check_current(board, public_run, public)
        require(self.branch_sha(board.project, SUCCESS_BRANCH) == candidate["candidateSha"],
                "自訂成功分支與內測重試確認的 SHA 不一致")
        require(self.fanout(board, candidate) == targets, "重送 fanout 建立了不同的 run")
        actual = self.gitlab.call("GET", board.project.api_path + "/pipelines?per_page=100")
        pipeline_ids.update([public.pipeline_id, failed.pipeline_id, retry.pipeline_id])
        require(len(pipeline_ids) == 5 and {str(item["id"]) for item in actual} == pipeline_ids,
                "GitLab pipeline 數量不符兩次共用目標、兩次 fanout 與一次單目標重試")
        self.evidence.record("兩個 UAT 共用原始產物，內測重試保留正式 UAT 現行版本", ac=["DL-05"],
                             candidate_id=candidate["candidateId"], candidate_sha=candidate["candidateSha"],
                             artifact_id=candidate["artifactId"], artifact_source_job_id=origin.job_id,
                             success_branch=SUCCESS_BRANCH,
                             public_pipeline_id=public.pipeline_id, failed_pipeline_id=failed.pipeline_id,
                             retry_pipeline_id=retry.pipeline_id, pipelines=sorted(pipeline_ids, key=int))

        return {"ticket": branch.split("/", 1)[1], "artifactId": candidate["artifactId"]}

    def exercise_template_pair(self, workspace, boards):
        line = {"id": "internal", "name": "內測", "stages": [
            {"id": "staging", "name": "Staging", "kind": "deploy", "targetId": "staging"}]}
        target = {"id": "staging", "name": "Staging", "environment": "dl5/staging", "successBranch": "deploy/staging"}
        template = self.husky.call("POST", f"/workspaces/{workspace}/deployment-templates", {
            "name": "共用 Staging", "baseBranch": "main", "ticketBranchPattern": "ticket/*",
            "lines": [line], "targets": [target]}, 201)
        records = []
        for index, board in enumerate(boards):
            path = board.api_path + "/lines"
            before = self.husky.call("GET", path)
            self.husky.call("POST", board.api_path + "/deployment-template", {
                "templateId": template["templateId"], "version": 1, "expectedRevision": before["revision"]})
            config = self.husky.call("GET", path)
            require(config["targets"] == [target], "repo 初始部署設定與共用樣板不符")
            selected = target
            if index:
                selected = {**target, "environment": "dl5/canary", "successBranch": "deploy/canary"}
                self.husky.call("PUT", path, {"expectedRevision": config["revision"], "lines": [line], "targets": [selected]})
            branch = "ticket/DLQA-901"
            sha, _ = self.push(board, branch, "staging.txt", board.project.path + "\n")
            card = self.wait_card(board, branch, "local", sha)
            config = self.husky.call("GET", path)
            self.husky.call("PATCH", path + "/assignments", {"expectedRevision": config["revision"],
                            "cardId": card["id"], "operation": "add", "destinations": [{"lineId": "internal", "stageId": "staging"}]})
            runs_path = self.runtime_path(board) + "/runs?" + urlencode({"cardId": card["id"], "stageId": "staging"})
            runs = wait_for("樣板 staging run", lambda: self.husky.call("GET", runs_path) or None, self.timeout)
            run = self.terminal_run(board, runs[0]["id"], "succeeded")
            attempt = run["deployments"][-1]
            deployment = self.gitlab.call("GET", board.project.api_path + "/deployments/" + segment(attempt["deploymentId"]))
            require(deployment["status"] == "success" and deployment["environment"]["name"] == selected["environment"]
                    and deployment["sha"] == run["candidateSha"] == self.branch_sha(board.project, selected["successBranch"]),
                    "GitLab 成功部署與 repo 環境或分支不符")
            records.append((board, selected, run["candidateSha"]))
            self.evidence.record("已核對同一樣板的 repo 部署", ac=["DL-09"], project_id=board.project.id,
                                 target=selected, sha=run["candidateSha"], deployment_id=deployment["id"],
                                 pipeline_id=attempt["pipeline"]["id"], template_id=template["templateId"])
        for board, selected, sha in records:
            require(self.husky.call("GET", board.api_path + "/lines")["targets"] == [selected]
                    and self.branch_sha(board.project, selected["successBranch"]) == sha, "另一個 repo 的覆寫改變了本 repo")
