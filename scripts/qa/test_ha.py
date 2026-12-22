import json
import unittest

import ha


def event(action, test, output=""):
    return json.dumps({"Action": action, "Test": test, "Output": output})


class ParseGoEventsTest(unittest.TestCase):
    def test_gap_pass_fail_and_missing_database(self):
        lines = [
            event("output", "TestHAOne", "    ha_test.go:1: known gap [HA07 HA-AC04] lost ack\n"),
            event("skip", "TestHAOne"),
            event("pass", "TestHATwo"),
            event("output", "TestHAThree", "    ha_test.go:2: known gap [HA06 HA-AC05] status 409\n"),
            event("fail", "TestHAThree"),
            event("skip", "TestHAFour"),
            event("pass", "TestOther"),
            "not json",
        ]
        got = {r.case: r for r in ha.parse_go_events(lines)}
        self.assertEqual(set(got), {"TestHAOne", "TestHATwo", "TestHAThree", "TestHAFour"})
        self.assertEqual((got["TestHAOne"].status, got["TestHAOne"].owner, got["TestHAOne"].ac), ("GAP", "HA07", "HA-AC04"))
        self.assertEqual(got["TestHATwo"].status, "PASS")
        self.assertEqual((got["TestHAThree"].status, got["TestHAThree"].owner), ("FAIL", "HA06"))
        self.assertEqual(got["TestHAFour"].status, "NOT_RUN")

    def test_strict_report_fails_on_gap(self):
        report = ha.Report("x", strict=False)
        report.results.append(ha.Result("c", "HA-AC01", "GAP", "process"))
        self.assertFalse(report.failed())
        report.strict = True
        self.assertTrue(report.failed())


if __name__ == "__main__":
    unittest.main()
