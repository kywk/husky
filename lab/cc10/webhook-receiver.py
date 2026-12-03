"""CC10 controlled receiver for a platform-approved HTTPS reverse proxy."""

import argparse
import hashlib
import hmac
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import re
import time
from uuid import UUID


ROUTE = re.compile(r"/([a-f0-9]{12})/(merge_failed|deploy_failed|deploy_succeeded|retry|disabled)")


class Receiver(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def respond(self, status):
        self.send_response(status)
        if status != 204:
            self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        self.respond(204 if self.path == "/healthz" else 404)

    def do_POST(self):
        route = ROUTE.fullmatch(self.path)
        if not route or route[2] == "disabled":
            self.respond(404)
            return
        try:
            length = int(self.headers["Content-Length"])
            timestamp = self.headers["X-Husky-Timestamp"]
            event = str(UUID(self.headers["X-Husky-Event-Id"] or ""))
            delivery = str(UUID(self.headers["X-Husky-Delivery-Id"] or ""))
            if not 0 < length <= 32768 or not timestamp or abs(time.time() - int(timestamp)) > 300:
                raise ValueError
            body = self.rfile.read(length)
            if len(body) != length:
                raise ValueError
        except (TypeError, ValueError, OSError):
            self.respond(400)
            return

        signature = "v1=" + hmac.new(self.server.key, timestamp.encode() + b"." + body, hashlib.sha256).hexdigest()
        given = (self.headers["X-Husky-Signature"] or "").encode()
        if not hmac.compare_digest(signature.encode(), given):
            self.respond(401)
            return
        event_type = "deploy_succeeded" if route[2] == "retry" else route[2]
        try:
            payload = json.loads(body)
            if payload["eventId"] != event or payload["type"] != event_type:
                raise ValueError
        except (KeyError, TypeError, ValueError):
            self.respond(400)
            return

        body_sha256 = hashlib.sha256(body).hexdigest()
        # The sender re-signs retries with the same destination and raw body.
        identity = (self.path, body_sha256)
        previous_identity, previous_attempt = self.server.deliveries.get(delivery, (identity, 0))
        if previous_identity != identity:
            self.respond(409)
            return

        attempt = previous_attempt + 1
        status = 503 if route[2] == "retry" and attempt == 1 else 204
        print(json.dumps({
            "run_id": route[1],
            "endpoint": route[2],
            "event_id": event,
            "delivery_id": delivery,
            "body_sha256": body_sha256,
            "attempt": attempt,
            "status": status,
        }), flush=True)
        self.server.deliveries[delivery] = (identity, attempt)
        self.respond(status)


class ReceiverServer(HTTPServer):
    def get_request(self):
        client, address = super().get_request()
        client.settimeout(5)
        return client, address


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--key-file", type=Path, required=True, help="raw CC10 signing key")
    parser.add_argument("--port", type=int, default=18090)
    args = parser.parse_args()
    if not (args.key_file.is_file() and args.key_file.stat().st_mode & 0o077 == 0
            and 32 <= args.key_file.stat().st_size <= 4096 and 1024 <= args.port <= 65535):
        parser.error("需要僅擁有者可讀的 CC10 簽章金鑰（32–4096 bytes）及可用的連接埠")
    with ReceiverServer(("127.0.0.1", args.port), Receiver) as server:
        server.key = args.key_file.read_bytes()
        server.deliveries = {}
        server.serve_forever()


if __name__ == "__main__":
    main()
