import unittest

from cc10_receipts import verify


class ReceiptComparison(unittest.TestCase):
    def setUp(self):
        histories = {"disabled": []}
        self.receipts = []
        for route in ("merge_failed", "deploy_failed", "deploy_succeeded", "retry"):
            event = "deploy_succeeded" if route == "retry" else route
            statuses = [503, 204] if route == "retry" else [204]
            histories[route] = [{"id": route, "eventId": event, "attemptCount": len(statuses),
                                 "lastHttpStatus": 204, "state": "delivered"}]
            self.receipts.extend({"run_id": "sample", "endpoint": route, "delivery_id": route,
                                  "event_id": event, "body_sha256": "a" * 64, "status": status}
                                 for status in statuses)
        self.sender = [{"http_statuses": [503, 204], "deliveries": histories},
                       {"status": "scenario_passed", "webhook_delivered": True, "run_id": "sample"}]

    def test_complete(self):
        self.assertEqual(verify(self.sender, self.receipts), "sample")

    def test_missing_retry(self):
        with self.assertRaises(ValueError):
            verify(self.sender, self.receipts[:-1])

    def test_changed_payload(self):
        self.receipts[-1]["body_sha256"] = "b" * 64
        with self.assertRaises(ValueError):
            verify(self.sender, self.receipts)
