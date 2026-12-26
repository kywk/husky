"""使用真實 Compose 解析合成設定，攔截所有執行期命令。"""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

DEPLOY = Path(__file__).resolve().parents[2] / "deploy"
sys.path.insert(0, str(DEPLOY))
import release


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.root = root
        shutil.copyfile(DEPLOY / "compose.yaml", root / "compose.yaml")
        (root / "secrets").mkdir()
        (root / "secrets/ldap-bind-password").touch()
        for name in (".env", "husky.env"):
            data = (DEPLOY / (name + ".example")).read_text()
            path = root / name
            path.write_text(data.replace(".example", ".invalid").replace("change-me", "SyntheticOnly1234"))
            path.chmod(0o600)
        self.calls = []

    def run_action(self, *args, fail=None):
        run = subprocess.run

        def intercept(cmd, **kwargs):
            action = cmd[6:]
            self.calls.append(action)
            if action[0] == fail:
                raise subprocess.CalledProcessError(1, cmd)
            if action == ["config", "--format", "json"]:
                kwargs["env"]["DOCKER_HOST"] = "unix://" + str(self.root / "absent.sock")
                kwargs["env"].pop("DOCKER_CONTEXT", None)
                return run(cmd, **kwargs)
            return subprocess.CompletedProcess(cmd, 0, b"")

        with patch.object(release, "ROOT", self.root), patch.object(sys, "argv", ["release.py", *args]), \
                patch.object(subprocess, "run", intercept), patch.dict(os.environ, HUSKY_IMAGE="bad:latest"):
            release.main()

    def test_default_offline(self):
        self.run_action()
        self.assertEqual(self.calls, [["config", "--format", "json"]])

    def test_placeholder_stops_apply(self):
        shutil.copyfile(DEPLOY / ".env.example", self.root / ".env")
        with self.assertRaisesRegex(SystemExit, "HUSKY_IMAGE"):
            self.run_action("apply")
        self.assertEqual(len(self.calls), 1)

    def test_missing_file(self):
        (self.root / "secrets/ldap-bind-password").unlink()
        with self.assertRaisesRegex(SystemExit, "Bind"):
            self.run_action("apply")
        self.assertEqual(len(self.calls), 1)

    def test_world_readable_env(self):
        (self.root / ".env").chmod(0o644)
        with self.assertRaisesRegex(SystemExit, "0600"):
            self.run_action("apply")
        self.assertFalse(self.calls)

    def test_plugin_profile(self):
        with (self.root / ".env").open("a") as env:
            env.write("\nCOMPOSE_PROFILES=plugins\n")
        with self.assertRaisesRegex(SystemExit, "三服務"):
            self.run_action("apply")
        self.assertEqual(len(self.calls), 1)

    def test_apply_order(self):
        self.run_action("apply")
        self.assertEqual([c[0] for c in self.calls], ["config", "pull", "up", "exec", "exec"])
        self.assertIn("--wait", self.calls[2])
        self.assertEqual([c[2] for c in self.calls[3:]], ["api", "worker"])
        self.assertTrue(all(c[-1].endswith("/readyz") for c in self.calls[3:]))

    def test_failed_pull(self):
        with self.assertRaises(subprocess.CalledProcessError):
            self.run_action("apply", fail="pull")
        self.assertEqual(self.calls[-1][0], "pull")

    def test_failed_health(self):
        with self.assertRaises(subprocess.CalledProcessError):
            self.run_action("health", fail="exec")
        self.assertEqual([c[0] for c in self.calls], ["config", "exec"])


if __name__ == "__main__":
    unittest.main()
