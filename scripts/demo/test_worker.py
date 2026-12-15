"""Tests for non-destructive worker kit image activation."""
import unittest
from unittest.mock import call, patch

from worker import activate_image


class ImageActivationTests(unittest.TestCase):
    def setUp(self):
        self.old = "sha256:" + "a" * 64
        self.new = "sha256:" + "b" * 64

    @patch("worker.image_pin")
    @patch("worker.local_docker")
    def test_conflicting_tag_requires_explicit_replacement(self, docker, pin):
        docker.return_value = "grid-lines:v1\n"
        pin.return_value = self.old

        with self.assertRaises(ValueError):
            activate_image(self.new, replace=False)

        self.assertEqual(docker.call_count, 1)

    @patch("worker.image_pin")
    @patch("worker.local_docker")
    def test_replacement_keeps_old_image_addressable(self, docker, pin):
        docker.return_value = "grid-lines:v1\n"
        pin.side_effect = (self.old, self.new)

        activate_image(self.new, replace=True)

        self.assertEqual(docker.call_args_list[1:], [
            call("image", "tag", self.old, "grid-lines:previous-" + "a" * 64),
            call("image", "tag", self.new, "grid-lines:v1"),
        ])
