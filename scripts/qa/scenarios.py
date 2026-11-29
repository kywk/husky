"""T11 的產品 API 情境與 GitLab 證據核對。"""

from dataclasses import dataclass
from hashlib import sha256

from support import CheckFailed, require, segment, wait_for


@dataclass
class Project:
    role: str
    id: str
    path: str
    base_sha: str
    runner_id: int
    suite: str = "T11"

    @property
    def api_path(self):
        return f"/projects/{segment(self.id)}"

    def env_key(self, name):
        return f"HUSKY_{self.suite}_{self.role.upper()}_{name}"


@dataclass
class Board:
    id: str
    project: Project
    hook_id: str
    instance: str

    @property
    def api_path(self):
        return f"/boards/{segment(self.id)}"


def column(board, kind):
    matches = [item for item in board["lists"] if item["kind"] == kind]
    require(len(matches) == 1, f"看板 {board['id']} 應有一個 {kind} 列表")
    return matches[0]


def card_in(board, branch, kind):
    matches = [card for card in column(board, kind)["cards"] if card["branchRef"] == f"refs/heads/{branch}"]
    require(len(matches) <= 1, f"看板 {board['id']} 的 {branch} 重複建卡")
    return next(iter(matches), None)


class Scenario:
    suite = "T11"

    def __init__(self, husky, gitlab, evidence, run_id, timeout):
        self.husky = husky
        self.gitlab = gitlab
        self.evidence = evidence
        self.run_id = run_id
        self.timeout = timeout

    def workspace(self, suffix=""):
        name = f"{self.suite.lower()}-{self.run_id}{suffix}"
        return self.husky.call("POST", "/workspaces", {"name": name}, 201)["id"]

    def board(self, workspace_id, project, gitlab_internal, hook_base, hook_secret):
        payload = {
            "name": f"{self.suite} {project.role}",
            "gitlab": {
                "baseUrl": gitlab_internal,
                "projectId": project.id,
                "projectPath": project.path,
                "credentialRef": "env:" + project.env_key("GITLAB_TOKEN"),
                "webhookSecretRef": "env:" + project.env_key("HOOK_SECRET"),
            },
            "settings": {"scanIntervalSeconds": 3600},
        }
        if project.role == "dev":
            payload["settings"]["ticketBranchPattern"] = "work/*"
        if project.role == "release":
            payload["settings"]["productionEnvironment"] = "PROD"
        board = self.husky.call("POST", f"/workspaces/{segment(workspace_id)}/boards", payload, 201)
        path = f"/boards/{segment(board['id'])}"
        board = self.husky.call("GET", path)
        require(board["workspaceId"] == workspace_id, "看板 workspace 錯誤")
        require(board["repository"]["projectId"] == project.id, "看板 GitLab project ID 錯誤")
        require([item["kind"] for item in board["lists"]] == ["local", "dev", "sit"], "初始列表順序錯誤")
        connection = self.husky.call("GET", path + "/settings")["connection"]["id"]
        hook = self.gitlab.call("POST", project.api_path + "/hooks", {
            "url": hook_base + f"/api/v1/hooks/gitlab/{segment(connection)}",
            "token": hook_secret,
            "push_events": True,
            "pipeline_events": True,
        }, 201)
        self.evidence.record("看板與 GitLab webhook 已建立", workspace_id=workspace_id,
                             board_id=board["id"], project_id=project.id, hook_id=hook["id"])
        return Board(board["id"], project, str(hook["id"]), board["repository"]["instance"])

    def push(self, board, branch, file, content, *, new=True):
        path = board.project.api_path
        payload = {"branch": branch, "commit_message": f"{self.suite} {self.run_id}: {branch}", "actions": [
            {"action": "create", "file_path": file, "content": content},
        ]}
        if new:
            payload["start_sha"] = board.project.base_sha
        commit = self.gitlab.call("POST", path + "/repository/commits", payload, 201)
        sha = commit["id"]
        event_path = f"{path}/hooks/{segment(board.hook_id)}/events"

        def delivery():
            events = self.gitlab.call("GET", event_path)
            for event in events:
                request = event.get("request_data") or {}
                if request.get("ref") == f"refs/heads/{branch}" and request.get("after") == sha:
                    require(str(event.get("response_status")) == "204", "GitLab push webhook 未收到 HTTP 204")
                    return event["id"]
            return None

        event_id = wait_for(f"GitLab push webhook {branch}", delivery, self.timeout)
        return sha, f"{event_path}/{segment(event_id)}"

    def wait_card(self, board, branch, kind, sha):
        def observe():
            data = self.husky.call("GET", board.api_path)
            card = card_in(data, branch, kind)
            if card and card["sha"] == sha and card["branchPresent"]:
                return card
            return None

        return wait_for(f"{board.project.role} {kind} 卡片 {branch}", observe, self.timeout)

    def move(self, board, branch, source, destination, *, before=None, check_stale=False):
        old = self.husky.call("GET", board.api_path)
        card = card_in(old, branch, source)
        require(card is not None, f"{source} 找不到 {branch}")
        payload = {"expectedRevision": old["revision"], "destinationListId": column(old, destination)["id"]}
        if before:
            payload["beforeCardId"] = before
        path = f"{board.api_path}/cards/{segment(card['id'])}"
        data = self.husky.call("PATCH", path, payload)
        require(data["revision"] > old["revision"], "移卡後看板 revision 未遞增")
        updated = card_in(data, branch, destination)
        require(updated and updated["id"] == card["id"], "移卡後卡片位置錯誤")
        for kind in {source, destination}:
            require(column(data, kind)["revision"] > column(old, kind)["revision"], f"{kind} revision 未遞增")
        if check_stale:
            conflict = self.husky.call("PATCH", path, payload, 409)
            require(conflict["code"] == "revision_conflict" and conflict["currentRevision"] >= data["revision"],
                    "舊 revision 未回傳正確的衝突提示")
            self.evidence.record("舊 revision 移卡遭拒", board_id=board.id, ac=["AC-03"], http_status=409)
        return data

    def no_pipeline(self, project):
        pipelines = self.gitlab.call("GET", project.api_path + "/pipelines")
        require(pipelines == [], f"{project.role} 應無 pipeline")

    def deployment(self, board, env, data, kind, shas, *, upstream=None):
        expected_list = column(data, kind)

        def matches(run):
            snapshot = run["snapshot"]
            return (run["listId"] == expected_list["id"] and snapshot["listRevision"] == expected_list["revision"]
                    and (snapshot.get("upstream") or {}).get("sha") == upstream)

        def observe():
            current = self.husky.call("GET", board.api_path)["environments"][env].get("current")
            if current:
                run = self.husky.call("GET", f"/runs/{segment(current['runId'])}")
                if matches(run) and run["status"] == "succeeded":
                    return current, run
            runs = self.husky.call("GET", board.api_path + "/runs")
            for run in runs:
                if matches(run) and run["status"] in {"blocked", "failed"}:
                    raise CheckFailed(f"{board.project.role} {env} run {run['id']} 狀態為 {run['status']}")
            return None

        current, run = wait_for(f"{board.project.role} {env} 組版與固定 ref", observe, self.timeout)
        snapshot = run["snapshot"]
        require(snapshot["baseSha"] == board.project.base_sha, f"{env} snapshot main SHA 錯誤")
        require([card["sha"] for card in snapshot["cards"]] == shas, f"{env} snapshot 卡片 SHA／順序錯誤")
        require(all(step["status"] == "merged" for step in run["steps"]), f"{env} 合併步驟未全部完成")
        require(len(run["deployments"]) == 1 and run["deployments"][0]["status"] == "succeeded",
                f"{env} 預期恰有一筆成功部署")
        attempt = run["deployments"][0]
        proof = attempt["evidence"]
        sha, pipeline_id = run["candidateSha"], proof["pipeline"]["id"]
        for key in ("environment", "sha", "artifactId", "deploymentId", "pipeline"):
            require(proof[key] == current[key], f"{env} run 與看板的 {key} 不一致")
        require(proof["sha"] == sha and proof["environment"] == env, f"{env} 部署內容與候選不一致")
        job_id, digest, operation = self.verify_runner(board.project, run["id"], run["previewRef"], proof, attempt["operationId"])
        ref = f"husky/release/{run['releaseKey']}" if env == "UAT" else f"husky/{env.lower()}"
        require(self.branch_sha(board.project, ref) == sha, f"{env} 固定 ref 與候選 SHA 不一致")
        self.evidence.record("候選已由 GitLab Runner 部署並更新固定 ref", board_id=board.id,
                             ac=["AC-04", "AC-06", "AC-07", "AC-08"], project_id=board.project.id,
                             environment=env, upstream_sha=upstream, run_id=run["id"], ref=ref, sha=sha,
                             pipeline_id=pipeline_id, pipeline_url=proof["pipeline"]["url"],
                             deployment_id=proof["deploymentId"], job_id=job_id, runner_id=board.project.runner_id,
                             operation_id=operation, artifact_id=proof["artifactId"], artifact_sha256=digest)
        return run

    def verify_runner(self, project, run_id, ref, proof, operation=None):
        path = project.api_path
        pipeline_id = proof["pipeline"]["id"]
        sha = proof["sha"]
        pipeline_path = f"{path}/pipelines/{segment(pipeline_id)}"
        pipeline = self.gitlab.call("GET", pipeline_path)
        require(pipeline["status"] == "success" and pipeline["sha"] == sha and pipeline["source"] == "api"
                and pipeline["ref"] == ref.removeprefix("refs/heads/"),
                "GitLab pipeline 未證實由 API 成功部署候選 SHA")
        if operation is None:
            variables = self.gitlab.call("GET", pipeline_path + "/variables")
            operation = next((var["value"] for var in variables if var["key"] == "HUSKY_OPERATION_ID"), None)
            require(operation, "正式 pipeline 缺少 Husky operation ID")
        deployed = self.gitlab.call("GET", f"{path}/deployments/{segment(proof['deploymentId'])}")
        require(deployed["status"] == "success" and deployed["sha"] == sha
                and deployed["environment"]["name"] == proof["environment"], "GitLab deployment 與 Husky 證據不一致")
        job_id = deployed["deployable"]["id"]
        job_path = f"{path}/jobs/{segment(job_id)}"
        job = self.gitlab.call("GET", job_path)
        require(job["status"] == "success" and str(job["pipeline"]["id"]) == str(pipeline_id)
                and job["runner"]["id"] == project.runner_id, "部署 job 未由專用 Runner 完成")
        artifact = self.gitlab.call("GET", job_path + "/artifacts/husky-deployment.json")
        expected = {"operation_id": operation, "run_id": run_id, "candidate_sha": sha,
                    "environment": proof["environment"], "artifact_id": proof["artifactId"]}
        require(all(artifact.get(key) == value for key, value in expected.items()), "Runner 產物證據與 run 不一致")
        digest = artifact["artifact_sha256"]
        data = self.gitlab.call("GET", job_path + "/artifacts/artifact.txt", raw=True)
        require(proof["artifactId"] == "sha256:" + digest and sha256(data).hexdigest() == digest
                and data == f"{sha}\n".encode(), "實際產物 digest 或內容與 lab 證據不一致")
        return job_id, digest, operation

    def branch_sha(self, project, ref):
        branch = self.gitlab.call("GET", project.api_path + f"/repository/branches/{segment(ref)}")
        return branch["commit"]["id"]

    def blocked_sit(self, board, data, blocked_card):
        revision = column(data, "sit")["revision"]

        def observe():
            runs = self.husky.call("GET", board.api_path + "/runs")
            return next((run for run in runs if run["environment"] == "SIT" and
                         run["status"] == "blocked" and run["snapshot"]["listRevision"] == revision), None)

        run = wait_for("SIT 衝突 fixture", observe, self.timeout)
        require([step["status"] for step in run["steps"]] == ["merged", "conflict"], "SIT 衝突步驟不符預期")
        require(run["steps"][1]["cardId"] == blocked_card["id"]
                and run["steps"][1]["conflictFiles"] == ["t11-conflict.txt"], "SIT 未定位阻塞卡／衝突檔案")
        require(run["deployments"] == [], "SIT 有衝突卻建立了部署紀錄")
        self.no_pipeline(board.project)
        self.evidence.record("SIT fixture 擋住組版", ac=["AC-05", "AC-11"], board_id=board.id, run_id=run["id"])
        return run

    def summary(self, workspace, ticket, expected):
        path = f"/workspaces/{segment(workspace)}/tickets/{segment(ticket)}"
        actual = self.husky.call("GET", path)
        by_board = {row["boardId"]: row for row in actual}
        require(len(actual) == len(expected) and by_board.keys() == expected.keys(), "跨 repo 工單摘要筆數／看板不符")
        for board_id, (branch, kind, status) in expected.items():
            row = by_board[board_id]
            require(row["branchRef"] == f"refs/heads/{branch}" and row["listKind"] == kind
                    and row["runStatus"] == status and row["runId"], "跨 repo 工單摘要位置或組版進度不符")
            run = self.husky.call("GET", f"/runs/{segment(row['runId'])}")
            require(run["boardId"] == board_id, "工單摘要的組版連結指到其他看板")
        self.evidence.record("跨 repo 摘要可回查各自組版", ac=["AC-11"], workspace_id=workspace, ticket=ticket,
                             boards=[{"board_id": row["boardId"], "run_id": row["runId"],
                                      "status": row["runStatus"]} for row in actual])

    def publish(self, board, uat):
        proof = uat["deployments"][0]["evidence"]
        path = f"/releases/{segment(uat['listId'])}"
        payload = {"runId": uat["id"], "artifactId": proof["artifactId"]}
        approval = self.husky.call("POST", path + "/approvals", payload, 201)
        require(approval["runId"] == uat["id"] and approval["sha"] == uat["candidateSha"]
                and approval["artifactId"] == proof["artifactId"] and approval["actorId"] and approval["approvedAt"],
                "UAT 核准未綁定候選、產物、操作者與時間")
        payload["approvalId"] = approval["id"]
        publish = self.husky.call("POST", path + "/publish", payload, 202)
        publish_path = f"/publishes/{segment(publish['id'])}"

        def observe():
            result = self.husky.call("GET", publish_path)
            require(result["status"] not in {"failed", "revalidation_required", "retryable"},
                    f"發版工作 {publish['id']} 進入 {result['status']}")
            return result if result["status"] == "succeeded" else None

        result = wait_for("正式發版與封存", observe, self.timeout)
        require(result["mainSha"] == uat["candidateSha"] and result["artifactId"] == proof["artifactId"]
                and self.branch_sha(board.project, "main") == uat["candidateSha"], "發版結果未沿用 UAT 的 SHA 與產物")
        replay = self.husky.call("POST", path + "/publish", payload, 202)
        require(replay["id"] == publish["id"] and replay["archiveId"] == result["archiveId"], "發版重送產生不同工作或封存")
        self.evidence.record("UAT 候選已快轉 main 並封存", ac=["AC-09", "AC-10"], board_id=board.id, run_id=uat["id"],
                             approval_id=approval["id"], publication_id=publish["id"], archive_id=result["archiveId"],
                             main_sha=result["mainSha"], artifact_id=proof["artifactId"])
        return result, approval

    def archive(self, board, archive_id, approval, uat):
        archives = self.husky.call("GET", board.api_path + "/archives")
        archive = next((item for item in archives if item["id"] == archive_id), None)
        require(archive is not None, "看板查不到發版封存")
        require(archive["baseSha"] == board.project.base_sha and archive["candidateSha"] == uat["candidateSha"]
                and archive["mainSha"] == uat["candidateSha"] and archive["artifactId"] == approval["artifactId"]
                and archive["approval"]["id"] == approval["id"], "封存的 SHA、產物或 UAT 與發版不一致")
        require(archive["uatDeployment"] == uat["deployments"][0]["evidence"], "封存的 UAT 部署證據不符")
        expected = [(card["branchRef"], card["sha"]) for card in uat["snapshot"]["cards"]]
        require([(card["branchRef"], card["sha"]) for card in archive["cards"]] == expected, "封存的卡片順序或 SHA 不一致")
        return archive

    def exercise(self, boards, workspace, other_workspace, ticket):
        release, dev, sit = (boards[role] for role in ("release", "dev", "sit"))
        release_branch, dev_branch, sit_branch = f"ticket/{ticket}-release", f"work/{ticket}-dev", f"ticket/{ticket}-sit"
        companion = f"ticket/{ticket.replace('QA-', 'ORDER-', 1)}-release"
        first = f"ticket/{ticket.replace('QA-', 'BLOCK-', 1)}-sit"

        release_sha, replay = self.push(release, release_branch, "t11-ticket.txt", ticket)
        companion_sha, _ = self.push(release, companion, "t11-order.txt", "release snapshot order")
        dev_sha, _ = self.push(dev, dev_branch, "t11-ticket.txt", ticket)
        first_sha, _ = self.push(sit, first, "t11-conflict.txt", "first card\n")
        sit_sha, _ = self.push(sit, sit_branch, "t11-conflict.txt", "second card\n")
        local = self.wait_card(release, release_branch, "local", release_sha)
        companion_card = self.wait_card(release, companion, "local", companion_sha)
        self.wait_card(dev, dev_branch, "local", dev_sha)
        self.wait_card(sit, first, "local", first_sha)
        blocked_card = self.wait_card(sit, sit_branch, "local", sit_sha)
        require(local["ticketKey"] == ticket, "工單擷取規則沒有保留預期編號")
        response = self.gitlab.call("POST", replay + "/resend", status=(200, 201))
        require(str(response["response_status"]) == "204", "Webhook 重送未收到 HTTP 204")
        require(self.wait_card(release, release_branch, "local", release_sha)["id"] == local["id"], "重送後卡片 ID 改變")
        for board in boards.values():
            require(self.husky.call("GET", board.api_path + "/runs") == [], "local push 產生了組版")
            self.no_pipeline(board.project)
        self.evidence.record("真實 push 與重送保留 local 單卡且沒有 pipeline", ac=["AC-02"], ticket=ticket,
                             board_id=release.id, card_id=local["id"], sha=release_sha, hook_event=replay.rsplit("/", 1)[1])

        dev_board = self.move(dev, dev_branch, "local", "dev")
        self.move(sit, first, "local", "sit")
        sit_board = self.move(sit, sit_branch, "local", "sit")
        release_dev = self.move(release, release_branch, "local", "dev")
        self.deployment(release, "DEV", release_dev, "dev", [release_sha])
        release_sha, _ = self.push(release, release_branch, "t11-ticket-update.txt", ticket, new=False)
        self.wait_card(release, release_branch, "dev", release_sha)
        release_dev = self.husky.call("GET", release.api_path)
        self.deployment(release, "DEV", release_dev, "dev", [release_sha])

        release_sit = self.move(release, release_branch, "dev", "sit", check_stale=True)
        sit_run = self.deployment(release, "SIT", release_sit, "sit", [release_sha])
        self.deployment(release, "DEV", release_sit, "dev", [], upstream=sit_run["candidateSha"])

        release_key = f"t11-{self.run_id}"
        data = self.husky.call("POST", release.api_path + "/releases", {"releaseKey": release_key}, 201)
        require(column(data, "release")["releaseKey"] == release_key, "release key 不一致")
        require([item["kind"] for item in data["lists"]] == ["local", "dev", "sit", "release"], "release 列表順序不一致")
        self.move(release, companion, "local", "release")
        self.move(release, release_branch, "sit", "release")
        release_board = self.move(release, release_branch, "release", "release", before=companion_card["id"])
        require([card["id"] for card in column(release_board, "release")["cards"]] == [local["id"], companion_card["id"]],
                "同欄排序未立即保存")
        uat = self.deployment(release, "UAT", release_board, "release", [release_sha, companion_sha])
        sit_run = self.deployment(release, "SIT", release_board, "sit", [], upstream=uat["candidateSha"])
        self.deployment(release, "DEV", release_board, "dev", [], upstream=sit_run["candidateSha"])

        self.deployment(dev, "DEV", dev_board, "dev", [dev_sha])
        self.blocked_sit(sit, sit_board, blocked_card)
        self.summary(workspace, ticket, {dev.id: (dev_branch, "dev", "succeeded"), sit.id: (sit_branch, "sit", "blocked"),
                                         release.id: (release_branch, "release", "succeeded")})
        other = f"/workspaces/{segment(other_workspace)}"
        require(self.husky.call("GET", other + "/boards") == []
                and self.husky.call("GET", other + f"/tickets/{segment(ticket)}") == [], "測試資料出現在另一個 workspace")
        self.evidence.record("另一 workspace 查無本次看板與工單", ac=["AC-01"], workspace_id=other_workspace, ticket=ticket)

        publication, approval = self.publish(release, uat)
        archive_id = publication["archiveId"]
        archived = self.archive(release, archive_id, approval, uat)
        production = archived["productionDeployment"]
        require(production["environment"] == "PROD" and production["artifactId"] == approval["artifactId"]
                and production["sha"] == approval["sha"] and production["pipeline"] == archived["pipeline"]
                and production["deploymentId"] == archived["deploymentId"], "正式部署證據與核准或封存不一致")
        pin = f"refs/heads/preview/production/{publication['id']}"
        job_id, digest, operation = self.verify_runner(release.project, uat["id"], pin, production)
        self.evidence.record("專用 Runner 以 UAT 相同產物部署 PROD", ac=["AC-09"], board_id=release.id,
                             project_id=release.project.id, run_id=uat["id"], archive_id=archive_id,
                             pipeline_id=production["pipeline"]["id"], pipeline_url=production["pipeline"]["url"],
                             deployment_id=production["deploymentId"], job_id=job_id, runner_id=release.project.runner_id,
                             operation_id=operation, artifact_id=production["artifactId"], artifact_sha256=digest)
        path = release.project.api_path + f"/repository/branches/{segment(release_branch)}"
        self.gitlab.call("DELETE", path, status=204)
        self.gitlab.call("GET", path, status=404)
        fixed = f"husky/release/{release_key}"
        changed = self.gitlab.call("POST", release.project.api_path + "/repository/commits", {
            "branch": fixed, "commit_message": f"T11 {self.run_id}: advance archived fixed ref",
            "actions": [{"action": "create", "file_path": "t11-archived-ref.txt", "content": "after publication\n"}],
        }, 201)["id"]
        require(changed != uat["candidateSha"] and self.branch_sha(release.project, fixed) == changed,
                "封存後的固定 ref 變更未生效")
        require(self.archive(release, archive_id, approval, uat) == archived, "分支刪除或固定 ref 變更後封存內容改變")
        rows = self.husky.call("GET", f"/workspaces/{segment(workspace)}/tickets/{segment(ticket)}")
        row = next((item for item in rows if item["boardId"] == release.id), None)
        require(row and any(item["id"] == archive_id for item in row["archives"]), "跨 repo 摘要無法追溯正式封存")
        self.evidence.record("分支刪除與固定 ref 改寫後仍可查原始封存與摘要", ac=["AC-10", "AC-11"], board_id=release.id,
                             archive_id=archive_id, branch=release_branch, fixed_ref=fixed, new_ref_sha=changed)
        return {
            "workspaceId": workspace, "otherWorkspaceId": other_workspace, "ticket": ticket,
            "releaseBoardId": release.id, "releaseProjectPath": release.project.path, "sitProjectPath": sit.project.path,
            "releaseKey": release_key, "runId": uat["id"], "archiveId": archive_id,
            "mainSha": uat["candidateSha"], "artifactId": approval["artifactId"],
        }
