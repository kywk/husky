"""Exercise target settings, real Runner receipts, conditional events and rollback."""

from hashlib import sha256
import json
from urllib.parse import urlencode
from uuid import UUID, uuid4

from cc10_lab import AUDIENCE, RECEIVER
from lines_scenario import DeploymentLinesScenario
from support import API, require, segment, wait_for


TARGET = "cc10-qa"
ENVIRONMENT = "cc10/qa"
SUCCESS_BRANCH = "deploy/cc10-qa"
CI = {"triggerMode": "after_merge", "deploymentJob": "deploy_fake", "artifactPaths": ["artifact.txt"]}
EVENTS = ("merge_failed", "deploy_failed", "deploy_succeeded")


class ControlScenario(DeploymentLinesScenario):
    suite = "CC10"

    def configure(self, board):
        path = board.api_path + "/lines"
        before = self.husky.call("GET", path)
        target = {"id": TARGET, "name": "CC10 QA", "environment": ENVIRONMENT,
                  "successBranch": SUCCESS_BRANCH, "ci": CI}
        line = {"id": "cc10", "name": "CC10", "stages": [
            {"id": "qa", "name": "QA", "kind": "deploy", "targetId": TARGET},
        ]}
        request = {"expectedRevision": before["revision"], "targets": [*before["targets"], target],
                   "lines": [*before["lines"], line]}
        saved = self.husky.call("PUT", path, request)
        read = self.husky.call("GET", path)
        stale = self.husky.call("PUT", path, request, 409)
        require(saved == read and target in read["targets"] and line in read["lines"] and
                read["configRevision"] > before["configRevision"] and stale["code"] == "revision_conflict"
                and stale["currentRevision"] == saved["revision"], "目標 CI 設定或修訂衝突與契約不符")
        self.evidence.record("CC07 已保存實體目標 CI 設定並核對舊修訂 409", ac=["CC-AC07"], board_id=board.id,
                             target=target, config_revision=read["configRevision"], revision=read["revision"])
        return read["configRevision"]

    def assign(self, board, card):
        path = board.api_path + "/lines"
        revision = self.husky.call("GET", path)["revision"]
        result = self.husky.call("PATCH", path + "/assignments", {
            "expectedRevision": revision, "operation": "add", "cardId": card["id"],
            "destinations": [{"lineId": "cc10", "stageId": "qa"}],
        })
        require(any(item["cardId"] == card["id"] and item["lineId"] == "cc10" and item["stageId"] == "qa"
                    for item in result["assignments"]), "來源卡尚未指派到 CC10 QA")

    def card_run(self, board, card, status):
        path = self.runtime_path(board) + "/runs?" + urlencode({"targetId": TARGET, "cardId": card["id"]})

        def observe():
            matches = [run for run in self.husky.call("GET", path)
                       if any(item["cardId"] == card["id"] and item["sha"] == card["sha"]
                              for item in (run["snapshot"]["cards"] or [])) and run["status"] != "superseded"]
            require(len(matches) <= 1, "同一組版快照出現多筆 CC10 run")
            return matches[0]["id"] if matches else None

        ident = wait_for(f"{TARGET} 組版", observe, self.timeout)
        return self.terminal_run(board, ident, status)

    def pipeline_config(self, board, run, config_revision):
        fixed = run["targetConfig"]
        expected = {"targetId": TARGET, "environment": ENVIRONMENT, "configurationRevision": config_revision,
                    "successRef": "refs/heads/" + SUCCESS_BRANCH, "ci": CI}
        require(fixed == expected and len(run["deployments"]) == 1, "run 未固定 CC07 目標設定或派送次數不符")
        attempt = run["deployments"][0]
        path = board.project.api_path + f"/pipelines/{segment(attempt['pipeline']['id'])}"
        variables = {row["key"]: row["value"] for row in self.gitlab.call("GET", path + "/variables")}
        require(json.loads(variables["HUSKY_TARGET_CONFIG"]) == fixed and variables["HUSKY_DEPLOYMENT_JOB"] == "deploy_fake"
                and variables["HUSKY_OPERATION_ID"] == attempt["operationId"], "GitLab pipeline 未收到原派送快照")
        return attempt

    def verify_receipt(self, board, run, attempt):
        require(attempt["status"] == "succeeded", "CC10 部署嘗試未成功")
        proof = attempt["evidence"]
        operation = attempt["operationId"]
        job, digest, _ = self.verify_runner(board.project, run["id"], run["previewRef"], proof, operation)
        require(proof["sha"] == run["candidateSha"] and proof["environment"] == ENVIRONMENT
                and self.branch_sha(board.project, SUCCESS_BRANCH) == proof["sha"], "部署證據與 CC07 固定 ref 不一致")
        job_path = board.project.api_path + f"/jobs/{segment(job)}"
        require(self.gitlab.call("GET", job_path)["name"] == CI["deploymentJob"], "收件 job 名稱與 CC07 設定不符")
        gitlab_bytes = self.gitlab.call("GET", job_path + "/artifacts/artifact.txt", raw=True)
        require(str(UUID(operation)) == operation, "部署 operation ID 格式不符")
        receipt_file = self.receipts / f"{operation}.json"
        require(json.loads(receipt_file.read_text(encoding="utf-8")) ==
                self.gitlab.call("GET", job_path + "/artifacts/husky-deployment.json"), "假部署收據與 GitLab 證據不一致")
        path = f"{board.api_path}/runs/{segment(run['id'])}/artifacts"
        page = self.husky.call("GET", path + "?targetId=" + TARGET)
        require(page["boardId"] == board.id and page["runId"] == run["id"] and len(page["items"]) == 1,
                "Runner 收件及重送應只保留一筆附件")
        receipt = page["items"][0]
        expected = {"runId": run["id"], "candidateId": run["candidateId"], "boardId": board.id, "targetId": TARGET,
                    "operationId": operation, "pipelineId": proof["pipeline"]["id"], "jobId": str(job),
                    "candidateSha": proof["sha"], "path": "artifact.txt", "sha256": digest, "state": "available",
                    "sizeBytes": len(gitlab_bytes)}
        require(all(receipt.get(key) == value for key, value in expected.items()), "附件收件歸屬、狀態或摘要不符")
        download = path + f"/{segment(receipt['id'])}/download"
        downloaded = self.husky.call("GET", download, raw=True)
        require(downloaded == gitlab_bytes and sha256(downloaded).hexdigest() == digest,
                "Husky 附件下載 bytes 或 SHA-256 與同一 GitLab job 不符")
        require(self.husky.call("GET", path + "?targetId=dev")["items"] == [], "附件顯示在其他實體目標")
        API("匿名 Husky", self.lab.api_url, "/api/v1").call("GET", download, status=401)
        require(self.lab.upload_statuses(operation) == ["201", "200"], "預期 HTTPS 收件 201、同 job 重送 200")
        self.evidence.record("CC08 以 GitLab CI ID token 收件並比對下載", ac=["CC-AC08"], **expected,
                             runner_id=board.project.runner_id, artifact_id=receipt["id"], http_statuses=[201, 200])
        return download, downloaded

    def verify_failed_job(self, board, run, attempt):
        operation = attempt["operationId"]
        pipeline = attempt["pipeline"]["id"]
        project_path = board.project.api_path
        result = self.gitlab.call("GET", project_path + f"/pipelines/{segment(pipeline)}")
        deploy = self.gitlab.call("GET", project_path + f"/deployments/{segment(attempt['deploymentId'])}")
        job = self.gitlab.call("GET", project_path + f"/jobs/{segment(deploy['deployable']['id'])}")
        require(attempt["status"] == "deployment_failed" and result["status"] == "failed"
                and result["sha"] == run["candidateSha"] and deploy["status"] == "failed"
                and job["name"] == CI["deploymentJob"] and job["status"] == "failed"
                and str(job["pipeline"]["id"]) == str(pipeline) and job["runner"]["id"] == board.project.runner_id,
                "失敗情境沒有經指定 Runner job 記錄為已確認的部署失敗")
        trace = self.gitlab.call("GET", project_path + f"/jobs/{segment(job['id'])}/trace", raw=True)
        require(b"CC10 fixture: deployment failed after validation" in trace, "部署未走到 guard 後的預期失敗試件")
        path = f"{board.api_path}/runs/{segment(run['id'])}/artifacts"
        require(not self.husky.call("GET", path)["items"], "失敗試件留下非預期附件")
        self.evidence.record("GitLab Runner 已產生可對應的部署失敗", run_id=run["id"], operation_id=operation,
                             pipeline_id=pipeline, job_id=job["id"], deployment_id=attempt["deploymentId"])

    def endpoint_path(self, board):
        return self.runtime_path(board) + f"/targets/{TARGET}/webhooks"

    def endpoints(self, board):
        path = self.endpoint_path(board)
        filters = {name: (name, True) for name in EVENTS}
        filters["disabled"] = ("deploy_succeeded", False)
        ids = {}
        if self.lab.webhook_base:
            filters["retry"] = ("deploy_succeeded", True)
            for name, (event, enabled) in filters.items():
                item = self.husky.call("POST", path, {"name": name, "events": [event], "enabled": enabled,
                                       "url": f"{self.lab.webhook_base}/{self.lab.run_id}/{name}",
                                       "signingKeyRef": "ref:cc10"}, 201)
                ids[name] = item["id"]
        else:
            # Seed subscriptions only. GitLab and Husky produce every event and delivery.
            # Outbound remains paused and the isolated worker has no receiver allowlist.
            scope = str(UUID(board.id))
            schema = self.lab.schema
            ids = {name: str(uuid4()) for name in filters}
            rows = ", ".join(f"('{ids[name]}'::uuid, '{name}', '{event}', {str(enabled).lower()})"
                             for name, (event, enabled) in filters.items())
            self.lab.sql(f"""
WITH subscriptions(id, name, event, enabled) AS (VALUES {rows}), endpoints AS (
  INSERT INTO {schema}.deployment_webhook_endpoints (id, board_id, target_id)
  SELECT id, '{scope}', '{TARGET}' FROM subscriptions RETURNING id
)
INSERT INTO {schema}.deployment_webhook_endpoint_versions
  (endpoint_id, revision, routing_revision, name, url, events, enabled, signing_key_ref)
SELECT id, 1, 1, name, 'https://cc10-receiver.invalid/' || name, ARRAY[event], enabled, 'ref:cc10'
FROM subscriptions JOIN endpoints USING (id)
""")
        items = self.husky.call("GET", path)["items"]
        require({item["name"]: (item["id"], item["events"], item["enabled"]) for item in items} ==
                {name: (ids[name], [event], enabled) for name, (event, enabled) in filters.items()},
                "CC09 端點及條件讀取不符")
        return ids

    def histories(self, board, endpoints):
        return {name: self.husky.call("GET", self.endpoint_path(board) + f"/{segment(ident)}/deliveries")["items"]
                for name, ident in endpoints.items()}

    def verify_events(self, board, histories, success, failure, blocked):
        schema = self.lab.schema
        scope = str(UUID(board.id))
        rows = json.loads(self.lab.sql(f"""
SELECT COALESCE(json_agg(payload), '[]'::json) FROM {schema}.deployment_webhook_events
WHERE board_id = '{scope}'
"""))
        by_type = {row["type"]: row for row in rows}
        require(len(rows) == 3 and set(by_type) == set(EVENTS) and
                all(row["targetId"] == TARGET and row["targetEnvironment"] == ENVIRONMENT for row in rows),
                "CC09 必須只為同一實體目標保留三類終態各一筆")
        require(by_type["merge_failed"]["runId"] == blocked["id"]
                and by_type["deploy_failed"]["runId"] == failure["id"]
                and by_type["deploy_failed"]["operationId"] == failure["deployments"][0]["operationId"]
                and by_type["deploy_succeeded"]["runId"] == success["id"]
                and by_type["deploy_succeeded"]["operationId"] == success["deployments"][0]["operationId"]
                and by_type["deploy_succeeded"]["pipelineId"] == success["deployments"][0]["pipeline"]["id"],
                "事件未連到實際組版或 GitLab operation")
        for name, items in histories.items():
            if name == "disabled":
                require(not items, "停用端點仍收到投遞")
                continue
            event = "deploy_succeeded" if name == "retry" else name
            require(len(items) == 1 and items[0]["eventId"] == by_type[event]["eventId"]
                    and items[0]["type"] == event and items[0]["state"] == "pending" and items[0]["attemptCount"] == 0,
                    f"端點 {name} 未依條件只取得一筆待領取投遞")
        self.evidence.record("CC09 已核對合併失敗、部署失敗與成功的條件投遞", ac=["CC-AC09"],
                             events=rows, deliveries=histories)

    def set_webhook_pause(self, image, paused, *, snapshot=None):
        self.lab.stop_service("worker")
        stopped = snapshot() if snapshot is not None else None
        self.lab.app_env["HUSKY_WEBHOOK_PAUSED"] = str(paused).lower()
        self.lab.launch(image, "worker", ["--network", self.lab.network])
        return stopped

    def rollback(self, image, board, success, endpoints, pending, download, downloaded):
        operation = success["deployments"][0]["operationId"]
        probe = (f"{RECEIVER}/api/v1/internal/deployments/{segment(operation)}/artifacts/{uuid4()}?"
                 + urlencode({"path": "artifact.txt"}))
        for paused, expected in ((True, 503), (False, 401)):
            self.lab.stop_service("api")
            self.lab.app_env["HUSKY_ARTIFACT_AUDIENCE"] = "" if paused else AUDIENCE
            self.husky = self.lab.start_api(image)
            status, _ = self.lab.https("PUT", probe)
            require(status == expected, f"收件切換後 HTTPS 回應應為 {expected}，實際為 {status}")
            require(self.husky.call("GET", download, raw=True) == downloaded, "收件切換後原附件下載內容改變")
            if paused:
                self.set_webhook_pause(image, True)
            require(self.histories(board, endpoints) == pending, "回切後 pending 事件、投遞 ID 或嘗試次數改變")
        runs = self.husky.call("GET", self.runtime_path(board) + f"/runs/{segment(success['id'])}")
        require(runs["deployments"] == success["deployments"], "回切後原部署 operation 或證據改變")
        self.evidence.record("同版 API 與 worker 回切保留原附件、部署及待投遞資料", ac=["CC-AC10"],
                             operation_id=operation, upload_paused_status=503, upload_reopened_status=401,
                             sha256=sha256(downloaded).hexdigest())

    def verify_external_delivery(self, image, board, endpoints, pending):
        self.set_webhook_pause(image, False)
        schema = self.lab.schema
        delivery = str(UUID(pending["retry"][0]["id"]))

        def retry_statuses():
            return json.loads(self.lab.sql(f"""
SELECT COALESCE(json_agg(http_status ORDER BY attempt_number), '[]'::json)
FROM {schema}.deployment_webhook_attempts
WHERE delivery_id = '{delivery}'
"""))

        def observe():
            histories = self.histories(board, endpoints)
            for name, items in histories.items():
                require([item["id"] for item in items] == [item["id"] for item in pending[name]]
                        and [item["eventId"] for item in items] == [item["eventId"] for item in pending[name]],
                        "外送恢復產生了新的事件或投遞 ID")
            require(all(items[0]["state"] not in {"failed", "cancelled"} for items in histories.values() if items),
                    "核准的 CC09 接收端出現終止投遞，請核對接收端與外送設定")
            return histories

        def isolated_failure():
            histories = observe()
            retry = histories["retry"][0]
            others_delivered = all(histories[name][0]["state"] == "delivered" for name in EVENTS)
            if others_delivered and retry["state"] in {"retrying", "delivered"}:
                require(retry_statuses()[:1] == [503], "CC09 原投遞的首筆嘗試應回 503")
                return retry
            return None

        retry = wait_for("CC09 單一端點 503，其他端點已送達", isolated_failure, self.timeout)
        stopped = self.set_webhook_pause(image, True, snapshot=observe)
        stopped_retry = stopped["retry"][0]
        # The retry may finish while Docker stops the active worker.
        require(stopped_retry == retry or (retry["state"] == "retrying" and stopped_retry["state"] == "delivered"),
                "停止 worker 時原投遞狀態出現非預期變化")
        require(observe() == stopped, "暫停外送後已排定的重試被改寫")
        self.set_webhook_pause(image, False)

        def delivered():
            histories = observe()
            if all(histories[name][0]["state"] == "delivered" for name in (*EVENTS, "retry")):
                return histories
            return None

        histories = wait_for("CC09 核准接收端已收到各條件事件", delivered, self.timeout)
        attempts = retry_statuses()
        require(len(attempts) == 2 and attempts[0] == 503 and attempts[1] is not None and 200 <= attempts[1] < 300
                and histories["retry"][0]["attemptCount"] == 2
                and all(histories[name][0]["attemptCount"] == 1 for name in EVENTS),
                "CC09 未重試原投遞或其他端點受故障影響")
        self.evidence.record("CC09 接收端先回 503 再收到同一投遞", delivery_id=delivery,
                             http_statuses=attempts, state_at_pause=stopped_retry["state"], deliveries=histories)

    def exercise(self, board, image):
        config_revision = self.configure(board)
        endpoints = self.endpoints(board)
        ticket = int(self.lab.run_id, 16)
        branch = f"ticket/CCQA-{ticket}"
        sha, event = self.push(board, branch, "cc10-conflict.txt", "first\n")
        card = self.wait_card(board, branch, "local", sha)
        replay = self.gitlab.call("POST", event + "/resend", status=(200, 201))
        require(str(replay["response_status"]) == "204"
                and self.wait_card(board, branch, "local", sha)["id"] == card["id"], "GitLab 入站重送改變來源卡")
        self.no_pipeline(board.project)
        self.assign(board, card)
        success = self.card_run(board, card, "succeeded")
        download, downloaded = self.verify_receipt(board, success, self.pipeline_config(board, success, config_revision))

        sha, _ = self.push(board, branch, "cc10-failure.txt", "controlled deployment failure\n", new=False)
        failed_card = self.wait_card(board, branch, "local", sha)
        failure = self.card_run(board, failed_card, "failed")
        self.verify_failed_job(board, failure, self.pipeline_config(board, failure, config_revision))

        conflict = f"ticket/CCQB-{ticket}"
        sha, _ = self.push(board, conflict, "cc10-conflict.txt", "second\n")
        conflict_card = self.wait_card(board, conflict, "local", sha)
        self.assign(board, conflict_card)
        blocked = self.card_run(board, conflict_card, "blocked")
        require([step["status"] for step in blocked["steps"]] == ["merged", "conflict"] and not blocked["deployments"],
                "條件事件的衝突來源必須是已阻塞組版")
        pipelines = self.gitlab.call("GET", board.project.api_path + "/pipelines")
        require({str(row["id"]) for row in pipelines} ==
                {str(run["deployments"][0]["pipeline"]["id"]) for run in (success, failure)},
                "合併衝突或重送產生非預期 pipeline")
        pending = self.histories(board, endpoints)
        self.verify_events(board, pending, success, failure, blocked)
        self.rollback(image, board, success, endpoints, pending, download, downloaded)
        if self.lab.webhook_base:
            self.verify_external_delivery(image, board, endpoints, pending)
