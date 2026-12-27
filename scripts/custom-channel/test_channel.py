import io
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import auto_merge as merge
import channel
import pull


def review(state="APPROVED", sha="head", login=merge.OWNER):
    return {"user": {"login": login}, "state": state, "commit_id": sha}


class MergePolicy(unittest.TestCase):
    def test_external_needs_owner_on_exact_head(self):
        self.assertTrue(merge.permitted("head", False, [review(), review("COMMENTED")]))
        for reviews in [[], [review(sha="old")], [review(login="another")],
                        [review(), review("DISMISSED")], [review(), review("CHANGES_REQUESTED")]]:
            self.assertFalse(merge.permitted("head", False, reviews))

    def test_writer_still_respects_blocking_review(self):
        self.assertTrue(merge.permitted("head", True, []))
        self.assertFalse(merge.permitted("head", True, [review("CHANGES_REQUESTED")]))

    def test_only_current_permissions_count(self):
        pr = {"number": 1, "user": {"login": "user"}, "author_association": "COLLABORATOR",
              "head": {"sha": "head", "repo": {"owner": {"login": merge.OWNER}}}}
        for level in ("read", "triage", "write", "admin"):
            with patch.object(merge, "api", side_effect=[[], {"permission": level}]):
                self.assertEqual(merge.authorized(pr), level in ("write", "admin"))

    def test_missing_or_skipped_job_blocks_merge(self):
        pr = {"number": 2, "head": {"repo": {"id": 2}, "ref": "topic", "sha": "head"}}
        run = {"id": 3, "head_repository": {"id": 2}, "head_branch": "topic",
               "head_sha": "head", "event": "pull_request", "pull_requests": [{"number": 2}],
               "conclusion": "success"}
        jobs = [{"name": name, "conclusion": "success"} for name in merge.CHECKS]
        for group in (jobs, jobs[1:], jobs[1:] + [dict(jobs[0], conclusion="skipped")]):
            with patch.object(merge, "api", side_effect=[{"workflow_runs": [run]}, {"jobs": group}]):
                self.assertEqual(merge.checked(pr), group == jobs)


class ChannelPolicy(unittest.TestCase):
    def test_rotate_only_unused_uninstalled_verified_downloads(self):
        old = "v1.6.2+custom.13"
        new = "v1.6.2+custom.14"
        image = "sha256:" + "a" * 64
        for current, found, used, remove in [(12, image, b"", True), (13, image, b"", False),
                                             (12, "changed", b"", False), (12, image, b"container", False)]:
            with self.subTest(current=current, found=found, used=used), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                (root / "latest.json").write_text('{"version":"v1.6.2+custom.14"}')
                (root / "last-download").write_text(old)
                with patch.multiple(channel, ROOT=root, PUBLIC=root), \
                        patch.object(channel, "running_version", return_value=f"v1.6.2+custom.{current}"), \
                        patch.object(channel, "verify", return_value={"version": old, "image_id": image}), \
                        patch.object(subprocess, "check_output", side_effect=[found.encode(), used]), \
                        patch.object(subprocess, "run") as run:
                    pull.rotate(new)
                    if remove:
                        run.assert_called_once_with(["docker", "image", "rm", channel.tag(old)], check=True, timeout=30)
                    else:
                        run.assert_not_called()
                    self.assertEqual((root / "last-download").read_text(), new)

    def test_only_stable_custom_tags_in_numeric_order(self):
        def entry(tag, draft=False, preview=False):
            return {"tag_name": tag, "draft": draft, "prerelease": preview}
        self.assertEqual(pull.newest([entry("v2.0.0"), entry("custom-1.6.2-14", True),
                                     entry("custom-1.6.2-15", False, True), entry("custom-1.6.2-12"),
                                     entry("custom-1.6.2-9")]), ("custom-1.6.2-12", "v1.6.2+custom.12"))

    @patch.object(channel, "running_version", return_value="v1.6.2+custom.12")
    @patch.object(pull, "download")
    def test_staged_candidate_skips_download(self, download, _running):
        with tempfile.TemporaryDirectory() as tmp, patch.object(channel, "PUBLIC", Path(tmp)):
            (Path(tmp) / "latest.json").write_text('{"version":"v1.6.2+custom.13"}')
            download.return_value = io.BytesIO(b'[{"tag_name":"custom-1.6.2-13","draft":false,"prerelease":false}]')
            pull.main()
            download.assert_called_once_with(pull.RELEASES)

    @patch.object(channel, "running_version", return_value="v1.6.2+custom.12")
    @patch.object(pull, "download")
    def test_bad_signature_blocks_image_before_download(self, download, _running):
        with tempfile.TemporaryDirectory() as tmp, patch.object(channel, "PUBLIC", Path(tmp)):
            download.side_effect = [io.BytesIO(b'[{"tag_name":"custom-1.6.2-13","draft":false,"prerelease":false}]'),
                                    io.BytesIO(b'{}'), io.BytesIO(b'invalid')]
            with self.assertRaises(subprocess.CalledProcessError):
                pull.main()
            self.assertEqual(download.call_count, 3)
