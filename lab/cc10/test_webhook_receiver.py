import hashlib
import hmac
import importlib.util
import json
import unittest
from contextlib import redirect_stdout
from io import BytesIO, StringIO
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch


SPEC = importlib.util.spec_from_file_location("cc10_receiver", Path(__file__).with_name("webhook-receiver.py"))
receiver = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(receiver)

KEY = bytes(32)
NOW = 1_800_000_000
RUN = "123456abcdef"
EVENT = "00000000-0000-4000-8000-000000000001"
DELIVERY = "00000000-0000-4000-8000-000000000002"
OTHER_DELIVERY = "00000000-0000-4000-8000-000000000003"
BODY = json.dumps({"eventId": EVENT, "type": "deploy_succeeded"}).encode()


class ReceiverTest(unittest.TestCase):
    def setUp(self):
        self.server = SimpleNamespace(key=KEY, deliveries={})
        self.log = StringIO()

    def post(self, path=f"/{RUN}/retry", *, delivery=DELIVERY, body=BODY, timestamp=NOW, key=KEY, length=None):
        signature = hmac.new(key, f"{timestamp}.".encode() + body, hashlib.sha256).hexdigest()
        request = (
            f"POST {path} HTTP/1.0\r\n"
            f"Content-Length: {len(body) if length is None else length}\r\n"
            f"X-Husky-Event-Id: {EVENT}\r\n"
            f"X-Husky-Delivery-Id: {delivery}\r\n"
            f"X-Husky-Timestamp: {timestamp}\r\n"
            f"X-Husky-Signature: v1={signature}\r\n\r\n"
        ).encode() + body
        response = bytearray()
        # Exercise HTTP parsing and responses without opening a socket.
        connection = SimpleNamespace(makefile=lambda *_: BytesIO(request), sendall=response.extend)
        with patch.object(receiver, "time", SimpleNamespace(time=lambda: NOW)), redirect_stdout(self.log):
            receiver.Receiver(connection, ("127.0.0.1", 0), self.server)
        return int(response.split(maxsplit=2)[1])

    def evidence(self):
        return [json.loads(line) for line in self.log.getvalue().splitlines()]

    def test_retry_evidence_tracks_the_same_delivery(self):
        self.assertEqual(self.post(timestamp=NOW - 60), 503)
        self.assertEqual(self.post(f"/{RUN}/deploy_succeeded", delivery=OTHER_DELIVERY), 204)
        self.assertEqual(self.post(), 204)
        self.assertEqual(self.post(), 204)

        evidence = self.evidence()
        body_sha256 = hashlib.sha256(BODY).hexdigest()
        for row in evidence:
            self.assertEqual(row["run_id"], RUN)
            self.assertEqual(row["event_id"], EVENT)
            self.assertEqual(row["body_sha256"], body_sha256)
        self.assertEqual(
            [(row["delivery_id"], row["endpoint"], row["attempt"], row["status"]) for row in evidence],
            [
                (DELIVERY, "retry", 1, 503),
                (OTHER_DELIVERY, "deploy_succeeded", 1, 204),
                (DELIVERY, "retry", 2, 204),
                (DELIVERY, "retry", 3, 204),
            ],
        )

    def test_delivery_conflicts_leave_the_attempt_unchanged(self):
        self.assertEqual(self.post(), 503)
        with self.subTest("different raw body"):
            self.assertEqual(self.post(body=BODY + b" "), 409)
        with self.subTest("different endpoint"):
            self.assertEqual(self.post(f"/{RUN}/deploy_succeeded"), 409)
        with self.subTest("different CC10 run"):
            self.assertEqual(self.post("/abcdef123456/retry"), 409)
        self.assertEqual(self.post(), 204)
        self.assertEqual([(row["attempt"], row["status"]) for row in self.evidence()], [(1, 503), (2, 204)])

    def test_rejected_requests_do_not_consume_the_first_attempt(self):
        self.assertEqual(self.post(key=bytes([1]) * len(KEY)), 401)
        self.assertEqual(self.post(timestamp=NOW - 301), 400)
        self.assertEqual(self.post(f"/{RUN}/disabled"), 404)
        self.assertEqual(self.post(length=len(BODY) + 1), 400)
        self.assertEqual(self.evidence(), [])
        self.assertEqual(self.post(), 503)
        self.assertEqual(self.evidence()[0]["attempt"], 1)


if __name__ == "__main__":
    unittest.main()
