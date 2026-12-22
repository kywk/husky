import unittest
from unittest.mock import patch

from support import API, CheckFailed, segment, wait_for


class LocalAPITests(unittest.TestCase):
    def test_only_explicit_loopback_port(self):
        self.assertEqual(API("lab", "http://127.0.0.1:9080/", "/api").port, 9080)
        for url in (
            "http://127.0.0.1",
            "https://127.0.0.1:9080",
            "http://example.invalid:9080",
            "http://user@127.0.0.1:9080",
            "http://127.0.0.1:9080/path",
            "http://127.0.0.1:9080/?q=x",
            "http://127.0.0.1:9080/#x",
        ):
            with self.subTest(url=url), self.assertRaises(CheckFailed):
                API("lab", url, "/api")

    def test_segment_is_one_component(self):
        self.assertEqual(segment("group/a b#1"), "group%2Fa%20b%231")

    @patch("support.time.sleep")
    @patch("support.time.monotonic", side_effect=[0, 0.75, 1, 2])
    def test_polling_preserves_false_and_stops_at_deadline(self, clock, sleep):
        values = iter([None, False])
        self.assertIs(wait_for("ready", lambda: next(values), 1), False)
        sleep.assert_called_once_with(0.25)
        with self.assertRaisesRegex(CheckFailed, "ready"):
            wait_for("ready", lambda: None, 1)
        self.assertEqual(sleep.call_count, 1)
