import importlib.util
import os
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("local_lab", Path(__file__).parents[1] / "lab.py")
lab = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lab)


class LabConfigTests(unittest.TestCase):
    def test_instance_boundaries_and_environment(self):
        for value in ("", "-a", "A", "../qa", "a" * 33):
            with self.subTest(value=value), self.assertRaises(ValueError):
                lab.Lab(value)
        with patch.dict(os.environ, {"COMPOSE_FILE": "foreign", "DOCKER_HOST": "foreign",
                                    "DOCKER_CONTEXT": "remote"}, clear=True):
            instance = lab.Lab("a" * 32)
            self.assertEqual(instance.env, {"COMPOSE_DISABLE_ENV_FILE": "1"})

    def test_private_replace(self):
        with TemporaryDirectory() as folder:
            target = Path(folder) / "settings"
            target.write_bytes(b"old")
            lab.write_private(target, b"new")
            self.assertEqual(target.read_bytes(), b"new")
            self.assertEqual(target.stat().st_mode & 0o777, 0o600)
            self.assertEqual(list(target.parent.iterdir()), [target])
