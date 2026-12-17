import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from windows import ROOT, check_content, verify


class PackageVerificationTest(unittest.TestCase):
    def test_rejects_build_paths_and_key_material(self):
        with tempfile.TemporaryDirectory() as scratch:
            file = Path(scratch) / "fixture.bin"
            for marker in (str(ROOT).encode(), ROOT.as_posix().encode("utf-16le"),
                           b"-----BEGIN PRIVATE KEY-----\nZmFrZS1maXh0dXJlLW9ubHk="):
                with self.subTest(encoding=len(marker)):
                    file.write_bytes(b"fixture:" + marker)
                    with self.assertRaises(RuntimeError):
                        check_content(file)
            file.write_bytes(b"PEM label without certificate data: -----BEGIN PRIVATE KEY-----")
            check_content(file)

    def test_extraction_rejects_extra_files(self):
        with tempfile.TemporaryDirectory() as scratch:
            tmp = Path(scratch)
            reference = tmp / "expected.txt"
            reference.write_text("fixture", encoding="ascii")
            extracted = tmp / "mock-installer"
            extracted.mkdir()
            (extracted / "expected.txt").write_bytes(reference.read_bytes())
            (extracted / "debug.log").write_text("fixture", encoding="ascii")
            with patch("windows.run"):
                with self.assertRaisesRegex(RuntimeError, "Unexpected installer payload inventory"):
                    verify(tmp / "mock-installer.exe", {"expected.txt": reference}, tmp)


if __name__ == "__main__":
    unittest.main()
