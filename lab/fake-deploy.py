"""Record fake deployments on the lab network."""

import hmac
import json
import os
import re
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path


TOKEN = Path("/run/secrets/fake-deploy-token").read_text().strip()
DATA = Path("/data")
DEPLOYMENT_PATH = re.compile(r"/deployments/([A-Za-z0-9_-]{1,128})")


class Deployments(BaseHTTPRequestHandler):
    def respond(self, status, body):
        encoded = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)

    def operation(self):
        match = DEPLOYMENT_PATH.fullmatch(self.path)
        if not match:
            self.respond(404, {"error": "unknown path"})
            return None
        auth = self.headers.get("Authorization", "").encode()
        if not hmac.compare_digest(auth, f"Bearer {TOKEN}".encode()):
            self.respond(401, {"error": "invalid lab token"})
            return None
        return match[1]

    def do_GET(self):
        if self.path == "/healthz":
            self.respond(200, {"status": "ok"})
            return
        operation = self.operation()
        if operation is None:
            return
        try:
            record = json.loads((DATA / f"{operation}.json").read_text())
        except FileNotFoundError:
            self.respond(404, {"error": "deployment not found"})
            return
        self.respond(200, record)

    def do_PUT(self):
        operation = self.operation()
        if operation is None:
            return
        try:
            size = int(self.headers.get("Content-Length", 0))
            if not 0 < size <= 4096:
                raise ValueError
            payload = json.loads(self.rfile.read(size))
            run = payload["run_id"]
            environment = payload["environment"]
            candidate = payload["candidate_sha"]
            digest = payload["artifact_sha256"]
            if not re.fullmatch(r"[A-Za-z0-9_-]{1,128}", run):
                raise ValueError
            # Pipelines from older lab commits still use their original targets.
            if environment not in {"DEV", "SIT", "UAT", "PROD", "QAS", "REG"}:
                raise ValueError
            if not re.fullmatch(r"[0-9a-f]{40}(?:[0-9a-f]{24})?", candidate):
                raise ValueError
            if not re.fullmatch(r"[0-9a-f]{64}", digest):
                raise ValueError
        except (KeyError, TypeError, ValueError):
            self.respond(400, {"error": "invalid fake deployment"})
            return

        record = {
            "operation_id": operation,
            "run_id": run,
            "environment": environment,
            "candidate_sha": candidate,
            "artifact_id": f"sha256:{digest}",
            "artifact_sha256": digest,
        }
        path = DATA / f"{operation}.json"
        if path.exists():
            if json.loads(path.read_text()) != record:
                self.respond(409, {"error": "operation already recorded with different evidence"})
                return
            self.respond(200, record)
            return
        temp = path.with_suffix(".tmp")
        temp.write_text(json.dumps(record) + "\n")
        temp.replace(path)
        self.respond(201, record)


class LabHTTPServer(HTTPServer):
    def get_request(self):
        client, address = super().get_request()
        client.settimeout(5)
        return client, address


if __name__ == "__main__":
    os.umask(0o077)
    LabHTTPServer(("0.0.0.0", 8090), Deployments).serve_forever()
