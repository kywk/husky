"""Targeted checks for the CC10 external delivery walkthrough."""

from copy import deepcopy
import unittest
from unittest.mock import Mock
from uuid import UUID

from cc10_scenario import ControlScenario, EVENTS
from support import CheckFailed


class ExternalDeliveryTests(unittest.TestCase):
    def setUp(self):
        self.lab = Mock(schema="cc10_test", app_env={})
        self.scenario = ControlScenario(self.lab, None, Mock(), None, timeout=0)
        self.scenario.histories = Mock()
        self.pending = {
            name: [{"id": str(UUID(int=index)), "eventId": f"event-{name}",
                    "state": "pending", "attemptCount": 0}]
            for index, name in enumerate((*EVENTS, "retry"), start=1)
        }
        self.pending["retry"][0]["eventId"] = self.pending["deploy_succeeded"][0]["eventId"]
        self.pending["disabled"] = []
        self.worker_modes = []
        self.lab.launch.side_effect = lambda *_: self.worker_modes.append(self.lab.app_env["HUSKY_WEBHOOK_PAUSED"])

    def histories(self, retry_state, retry_count, retry_status):
        histories = deepcopy(self.pending)
        for name in EVENTS:
            histories[name][0].update(state="delivered", attemptCount=1, lastHttpStatus=204)
        histories["retry"][0].update(state=retry_state, attemptCount=retry_count, lastHttpStatus=retry_status)
        return histories

    def walk(self):
        self.scenario.verify_external_delivery("test-image", object(), {}, self.pending)

    def test_retry_can_already_be_delivered_at_first_observation(self):
        self.scenario.histories.return_value = self.histories("delivered", 2, 204)
        self.lab.sql.return_value = "[503, 204]"

        self.walk()

        self.assertEqual(self.worker_modes, ["false", "true", "false"])
        evidence = self.scenario.evidence.record.call_args.kwargs
        self.assertEqual(evidence["http_statuses"], [503, 204])
        self.assertEqual(evidence["delivery_id"], self.pending["retry"][0]["id"])

    def test_scheduled_retry_continues_after_resume(self):
        retrying = self.histories("retrying", 1, 503)
        delivered = self.histories("delivered", 2, 204)
        self.scenario.histories.side_effect = lambda *_: delivered if len(self.worker_modes) == 3 else retrying
        self.lab.sql.side_effect = lambda _: "[503, 204]" if len(self.worker_modes) == 3 else "[503]"

        self.walk()

        self.assertEqual(self.worker_modes, ["false", "true", "false"])
        self.assertEqual(self.scenario.evidence.record.call_args.kwargs["state_at_pause"], "retrying")

    def test_retry_can_finish_while_active_worker_stops(self):
        self.scenario.histories.return_value = self.histories("retrying", 1, 503)
        self.lab.sql.return_value = "[503]"

        def stop_worker(_):
            if self.worker_modes == ["false"]:
                self.scenario.histories.return_value = self.histories("delivered", 2, 204)
                self.lab.sql.return_value = "[503, 204]"

        self.lab.stop_service.side_effect = stop_worker

        self.walk()

        self.assertEqual(self.worker_modes, ["false", "true", "false"])
        self.assertEqual(self.scenario.evidence.record.call_args.kwargs["state_at_pause"], "delivered")

    def test_paused_worker_cannot_advance_scheduled_retry(self):
        retrying = self.histories("retrying", 1, 503)
        delivered = self.histories("delivered", 2, 204)
        self.scenario.histories.side_effect = lambda *_: delivered if self.worker_modes[-1] == "true" else retrying
        self.lab.sql.return_value = "[503]"

        with self.assertRaisesRegex(CheckFailed, "暫停外送後已排定的重試被改寫"):
            self.walk()

    def test_delivered_retry_requires_persisted_503(self):
        self.scenario.histories.return_value = self.histories("delivered", 2, 204)
        for statuses in ("[]", "[500, 204]"):
            with self.subTest(statuses=statuses):
                self.lab.sql.return_value = statuses
                with self.assertRaisesRegex(CheckFailed, "首筆.*503"):
                    self.walk()

    def test_abnormal_terminal_states_still_fail(self):
        for state in ("failed", "cancelled"):
            with self.subTest(state=state):
                self.scenario.histories.return_value = self.histories(state, 2, 500)
                with self.assertRaisesRegex(CheckFailed, "出現終止投遞"):
                    self.walk()
