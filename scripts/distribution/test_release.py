import os
import unittest
from unittest.mock import patch

from release import archive, audit, manifest


class ReleaseTests(unittest.TestCase):
    def test_nested_private_files_and_credentials(self):
        for name, content in [
            ("profile/.env", b"test"),
            ("certs/controller.key", b"test"),
            ("README.md", b"Bearer " + b"f" * 64),
            ("test.txt", b"-----BEGIN CERTIFICATE-----\n" + b"x" * 40),
            ("notes.txt", b"demo@example.org"),
            ("../escape.dat", b"x"),
        ]:
            with self.subTest(name=name), self.assertRaises(ValueError):
                audit("assets.zip", archive({"sample.zip": archive({name: content})}))

    def test_account_boundaries(self):
        with patch.dict(os.environ, USERNAME="testuser"):
            audit("binary.exe", b"symbolTestUserSuffix")
            with self.assertRaises(ValueError):
                audit("binary.exe", b"profile/testuser/config")

    def test_checksums_and_zip_are_stable(self):
        payload = {"a": b"one", "z": b"two"}
        reverse = dict(reversed(payload.items()))
        self.assertEqual(manifest(payload), manifest(reverse))
        self.assertEqual(archive(payload), archive(reverse))
