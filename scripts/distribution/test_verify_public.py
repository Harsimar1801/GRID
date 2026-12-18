import hashlib
import json
import unittest
from unittest.mock import patch

import verify_public as verifier


class PublicVerificationTest(unittest.TestCase):
    def test_valid_release_and_substituted_download(self):
        name = "test.zip"
        data = b"reviewed"
        version = "0.2.5"
        tag = f"v{version}"
        url = f"https://github.com/{verifier.REPOSITORY}/releases/download/{tag}/{name}"
        release = json.dumps({
            "tag_name": tag,
            "draft": False,
            "prerelease": True,
            "assets": [{"name": name, "browser_download_url": url}],
        }).encode()
        expected = {name: {"bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()}}
        with patch.object(verifier, "fetch", side_effect=[release, data]) as fetch:
            verifier.verify_published(expected, version)
            fetch.assert_called_with(url, len(data))
        with patch.object(verifier, "fetch", side_effect=[release, b"switched"]):
            with self.assertRaisesRegex(ValueError, "SHA-256 mismatch"):
                verifier.verify_published(expected, version)
