"""Tests for fixture generation and trial evidence validation."""
import hashlib
from io import BytesIO
import json
import tempfile
from pathlib import Path
import unittest

from datasets import corpus
from compare import concurrency
from run_trial import check_artifact, reference


class Response(BytesIO):
    def __init__(self, data, checksum=None, length=None):
        super().__init__(data)
        self.headers = {"Content-Length": str(len(data) if length is None else length),
                        "X-Checksum-SHA256": checksum or hashlib.sha256(data).hexdigest()}

    def getheader(self, name):
        return self.headers.get(name)


class TrialTests(unittest.TestCase):
    def test_corpus_is_deterministic_with_partial_shard(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for name in ("first", "again"):
                corpus(root / name, 1025, 768)
            self.assertEqual((root / "first/dataset.json").read_bytes(), (root / "again/dataset.json").read_bytes())
            manifest = json.loads((root / "first/dataset.json").read_bytes())
            self.assertEqual([768, 256], [part["bytes"] for part in manifest["shards"]])
            for part in manifest["shards"]:
                stats, sha = reference(root / "first" / part["name"])
                self.assertEqual(part["sha256"], sha)
                self.assertEqual(part["bytes"], stats["bytes"])
                self.assertEqual(4 * stats["lines"], stats["words"])

    def test_artifact_requires_exact_reference_and_headers(self):
        with tempfile.TemporaryDirectory() as temp:
            output = Path(temp) / "result"
            expected = {"lines": 1, "words": 4, "runes": 128, "bytes": 128}
            good = b'{"lines":1,"words":4,"runes":128,"bytes":128}\n'
            self.assertEqual(check_artifact(Response(good), expected, output), hashlib.sha256(good).hexdigest())
            for response in (Response(good, checksum="bad"), Response(good, length=1),
                             Response(good.replace(b"128", b"127")), Response(good.rstrip())):
                with self.assertRaises(ValueError):
                    check_artifact(response, expected, output)
            self.assertEqual(good, output.read_bytes())

    def test_peak_ignores_retries_and_breaks_timestamp_ties(self):
        def attempt(start, end, outcome="success"):
            return {"outcome": outcome, "started_at": f"2026-12-15T10:00:0{start}Z",
                    "ended_at": f"2026-12-15T10:00:0{end}Z"}

        self.assertEqual(1, concurrency([attempt(0, 2), attempt(2, 4), attempt(1, 3, "expired")]))
        self.assertEqual(2, concurrency([attempt(0, 2), attempt(1, 4)]))
