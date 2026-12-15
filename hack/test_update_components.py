import importlib.util
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch


SPEC = importlib.util.spec_from_file_location(
    "update_components", Path(__file__).with_name("update-components.py"),
)
updater = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(updater)


def settings():
    return "package operands\n\nvar defaults = Settings{\n" + "".join(
        f"\t{field}Image: registryImage(constants.{field}Name),\n"
        for field in updater.FIELDS.values()
    ) + "}\n"


def pin(component, release="1.0.1", digest="a"):
    return f'"quay.io/parraes/kubeoptix-{component}:{release}@sha256:{digest * 64}"'


class UpdateTests(unittest.TestCase):
    def test_merge_preserves_other_images_and_refuses_rollbacks_or_digest_changes(self):
        main = settings()
        shared = updater.replace_image(main, "analyzer", pin("analyzer"))
        result = updater.merge_settings(main, shared, "reporter", pin("reporter"))
        self.assertEqual(updater.image(result, "analyzer"), pin("analyzer"))
        self.assertEqual(updater.image(result, "reporter"), pin("reporter"))
        self.assertEqual(updater.image(result, "dashboard"), updater.image(main, "dashboard"))
        self.assertEqual(
            updater.merge_settings(result, shared, "analyzer", pin("analyzer", "1.0.0")),
            result,
        )
        with self.assertRaisesRegex(ValueError, "conflicting digests"):
            updater.merge_settings(main, shared, "analyzer", pin("analyzer", digest="b"))

    def test_invalid_input_never_runs_commands(self):
        with patch.object(updater, "run") as run:
            for component, release, digest in (
                ("unknown", "1.0.1", "sha256:" + "a" * 64),
                ("analyzer", "01.0.1", "sha256:" + "a" * 64),
                ("analyzer", "1.0.1", "latest"),
            ):
                with self.assertRaises(ValueError):
                    updater.update(component, release, digest)
            run.assert_not_called()

    def test_dirty_checkout_is_rejected(self):
        with patch.object(updater, "run", return_value=" M README.md"):
            with self.assertRaisesRegex(ValueError, "must be clean"):
                updater.update("analyzer", "1.0.1", "sha256:" + "a" * 64)

    def test_generated_probe_asserts_all_pins_and_is_removed_on_failure(self):
        with tempfile.TemporaryDirectory() as directory:
            previous = Path.cwd()
            os.chdir(directory)
            try:
                Path("internal/operands").mkdir(parents=True)
                text = updater.replace_image(settings(), "analyzer", pin("analyzer"))
                text = updater.replace_image(text, "reporter", pin("reporter"))

                def command(*args):
                    if args[0] == "go":
                        probe = Path("internal/operands/ci_components_release_test.go")
                        self.assertIn("AnalyzerImage", probe.read_text())
                        self.assertIn("ReporterImage", probe.read_text())
                        raise subprocess.CalledProcessError(1, list(args))

                with patch.object(updater, "run", side_effect=command):
                    with self.assertRaises(subprocess.CalledProcessError):
                        updater.validate_settings(text)
                self.assertFalse(Path("internal/operands/ci_components_release_test.go").exists())
            finally:
                os.chdir(previous)

    def test_pr_creation_race_is_recovered_but_permission_errors_are_not_hidden(self):
        failure = subprocess.CalledProcessError(1, ["gh", "api"])
        with patch.object(updater, "api", side_effect=[[], failure, [{"number": 1}]]) as api_mock:
            updater.ensure_pr()
        self.assertIn("base=develop", api_mock.call_args_list[0].args[0])
        self.assertEqual(api_mock.call_args_list[1].args[2]["base"], "develop")
        with patch.object(updater, "api", side_effect=[[], failure, []]):
            with self.assertRaises(subprocess.CalledProcessError):
                updater.ensure_pr()


class GitUpdateTests(unittest.TestCase):
    def setUp(self):
        self.previous = Path.cwd()
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        root = Path(self.directory.name)
        self.remote = root / "remote.git"
        self.first = root / "first"
        self.second = root / "second"
        subprocess.run(["git", "init", "--bare", "--quiet", str(self.remote)], check=True)
        subprocess.run(["git", "init", "--quiet", "-b", "develop", str(self.first)], check=True)
        os.chdir(self.first)
        self.addCleanup(os.chdir, self.previous)
        self.command = updater.run
        self.command("git", "config", "user.name", "Pipeline test")
        self.command("git", "config", "user.email", "pipeline@example.invalid")
        path = Path(updater.SETTINGS)
        path.parent.mkdir(parents=True)
        path.write_text(settings(), encoding="utf-8")
        Path("README.md").write_text("initial\n", encoding="utf-8")
        self.command("git", "add", ".")
        self.command("git", "commit", "-qm", "Initial develop")
        self.command("git", "remote", "add", "origin", str(self.remote))
        self.command("git", "push", "--quiet", "origin", "develop")
        subprocess.run(
            ["git", "clone", "--quiet", "--branch", "develop", str(self.remote), str(self.second)],
            check=True,
        )
        self.prs = []
        self.api_patch = patch.object(updater, "api", side_effect=self.api)
        self.api_patch.start()
        self.addCleanup(self.api_patch.stop)
        self.validation = patch.object(updater, "validate_settings")
        self.validator = self.validation.start()
        self.addCleanup(self.validation.stop)

    def api(self, path, method="GET", payload=None):
        if "/git/ref/heads/develop" in path:
            return {"object": {"sha": self.command("git", "ls-remote", "origin", "develop").split()[0]}}
        if method == "POST":
            self.prs.append(payload)
            return {"number": 1}
        return self.prs

    def update(self, component, release="1.0.1", digest="a"):
        updater.update(component, release, "sha256:" + digest * 64)

    def remote_settings(self):
        self.command("git", "fetch", "origin", updater.BRANCH)
        return self.command("git", "show", f"FETCH_HEAD:{updater.SETTINGS}") + "\n"

    def test_two_services_share_one_pr_and_rerun_is_idempotent(self):
        self.command("git", "config", "--unset", "user.name")
        self.command("git", "config", "--unset", "user.email")
        self.update("analyzer")
        self.update("reporter")
        before = updater.remote_head()
        self.update("reporter")
        self.assertEqual(updater.remote_head(), before)
        self.assertEqual(len(self.prs), 1)
        self.assertEqual(self.prs[0]["head"], "feature/components")
        self.assertEqual(self.prs[0]["base"], "develop")
        self.assertEqual(updater.image(self.remote_settings(), "analyzer"), pin("analyzer"))
        self.assertEqual(updater.image(self.remote_settings(), "reporter"), pin("reporter"))
        self.assertEqual(
            self.command("git", "diff", "--name-only", "origin/develop...FETCH_HEAD"),
            updater.SETTINGS,
        )

    def test_develop_advance_keeps_base_changes_and_pending_pins(self):
        self.update("analyzer")
        os.chdir(self.second)
        self.command("git", "config", "user.name", "Pipeline test")
        self.command("git", "config", "user.email", "pipeline@example.invalid")
        Path("README.md").write_text("new develop\n", encoding="utf-8")
        path = Path(updater.SETTINGS)
        path.write_text(path.read_text() + "// develop update\n", encoding="utf-8")
        self.command("git", "add", ".")
        self.command("git", "commit", "-qm", "Advance develop")
        self.command("git", "push", "--quiet", "origin", "develop")
        os.chdir(self.first)
        self.update("reporter")
        shared = self.remote_settings()
        self.assertIn("// develop update", shared)
        self.assertEqual(updater.image(shared, "analyzer"), pin("analyzer"))
        self.assertEqual(self.command("git", "show", "FETCH_HEAD:README.md"), "new develop")
        self.command("git", "merge-base", "--is-ancestor", "origin/develop", "FETCH_HEAD")

    def test_concurrent_writers_retry_without_losing_either_pin(self):
        interrupted = False

        def interleaved(*args):
            nonlocal interrupted
            if args[:3] == ("git", "push", "origin") and not interrupted:
                interrupted = True
                os.chdir(self.second)
                try:
                    self.command("git", "config", "user.name", "Pipeline test")
                    self.command("git", "config", "user.email", "pipeline@example.invalid")
                    self.update("reporter")
                finally:
                    os.chdir(self.first)
            return self.command(*args)

        with patch.object(updater, "run", side_effect=interleaved), patch.object(updater.time, "sleep"):
            self.update("analyzer")
        self.assertTrue(interrupted)
        shared = self.remote_settings()
        self.assertEqual(updater.image(shared, "analyzer"), pin("analyzer"))
        self.assertEqual(updater.image(shared, "reporter"), pin("reporter"))
        self.assertEqual(len(self.prs), 1)

    def test_genuine_push_failure_is_not_retried_or_reported_as_success(self):
        pushes = 0

        def denied(*args):
            nonlocal pushes
            if args[:3] == ("git", "push", "origin"):
                pushes += 1
                raise subprocess.CalledProcessError(1, list(args))
            return self.command(*args)

        with patch.object(updater, "run", side_effect=denied):
            with self.assertRaises(subprocess.CalledProcessError):
                self.update("analyzer")
        self.assertEqual(pushes, 1)
        self.assertEqual(self.prs, [])
        self.assertIsNone(updater.remote_head())

    def test_moving_develop_exhausts_six_attempts_without_publishing(self):
        with patch.object(updater, "api", return_value={"object": {"sha": "b" * 40}}):
            with self.assertRaisesRegex(RuntimeError, "retry limit"):
                self.update("analyzer")
        self.assertEqual(self.validator.call_count, 6)
        self.assertEqual(self.prs, [])
        self.assertIsNone(updater.remote_head())

    def test_merged_branch_is_reused_without_reverting_develop(self):
        self.update("analyzer")
        self.command("git", "push", "--quiet", "origin", "HEAD:develop")
        self.prs.clear()
        self.update("analyzer")
        self.assertEqual(self.prs, [])
        self.update("reporter")
        self.assertEqual(len(self.prs), 1)
        shared = self.remote_settings()
        self.assertEqual(updater.image(shared, "analyzer"), pin("analyzer"))

    def test_test_failures_are_not_published(self):
        self.update("analyzer")
        before = updater.remote_head()
        self.validator.side_effect = subprocess.CalledProcessError(1, ["go", "test"])
        with self.assertRaises(subprocess.CalledProcessError):
            self.update("reporter")
        self.assertEqual(updater.remote_head(), before)

    def test_unexpected_shared_edits_are_rejected(self):
        self.update("analyzer")
        Path("README.md").write_text("unexpected\n", encoding="utf-8")
        self.command("git", "add", "README.md")
        self.command("git", "commit", "-qm", "Unexpected shared edit")
        self.command("git", "push", "--quiet", "origin", f"HEAD:{updater.BRANCH}")
        with self.assertRaisesRegex(ValueError, "Unexpected files"):
            self.update("reporter")


if __name__ == "__main__":
    unittest.main()
