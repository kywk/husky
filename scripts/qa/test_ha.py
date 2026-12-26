import json
import unittest

import ha


def event(action, test):
    return json.dumps({"Action": action, "Test": test})


class ParseGoEventsTest(unittest.TestCase):
    def test_pass_fail_and_missing_database(self):
        lines = [
            event("run", "TestHAPass"),
            event("pass", "TestHAPass"),
            event("fail", "TestHAFail"),
            event("skip", "TestHASkip"),
            event("pass", "TestOther"),
            "not json",
        ]
        got = {r.case: r.status for r in ha.parse_go_events(lines)}
        self.assertEqual(got, {"TestHAPass": "PASS", "TestHAFail": "FAIL", "TestHASkip": "NOT_RUN"})

    def test_strict_report_fails_on_gap(self):
        report = ha.Report("x", strict=False)
        report.results.append(ha.Result("c", "HA-AC01", "GAP", "process"))
        self.assertFalse(report.failed())
        report.strict = True
        self.assertTrue(report.failed())


if __name__ == "__main__":
    unittest.main()
