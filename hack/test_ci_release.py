import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import yaml


SPEC = importlib.util.spec_from_file_location("ci_release", Path(__file__).with_name("ci-release.py"))
release = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(release)
SOURCE = "a" * 40


class CatalogInstallTests(unittest.TestCase):
    def test_registers_catalog_without_installing_operator(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            oc = root / "oc"
            oc.write_text("""#!/usr/bin/env bash
printf '%s\\n' "$*" >> "$OC_CALLS"
case "$1 $2" in
  "whoami " | "get --raw") exit 0 ;;
  "apply -f") cat > "$OC_MANIFEST"; [[ "${OC_FAIL_APPLY:-}" != 1 ]] ;;
  "get catalogsource") printf 'READY' ;;
  *) echo "unexpected oc command: $*" >&2; exit 1 ;;
esac
""")
            oc.chmod(0o755)
            env = dict(os.environ, PATH=f"{root}:{os.environ['PATH']}",
                       OC_CALLS=str(root / "calls"), OC_MANIFEST=str(root / "manifest"))
            script = Path(__file__).with_name("install-catalog.sh")
            for _ in range(2):
                result = subprocess.run(["bash", str(script)], env=env, text=True, capture_output=True)
                self.assertEqual(result.returncode, 0, result.stderr)
            manifest = yaml.safe_load((root / "manifest").read_text())
            self.assertEqual(manifest["kind"], "CatalogSource")
            self.assertEqual(manifest["metadata"]["name"], "shiftwise-operator-catalog")
            self.assertEqual(manifest["metadata"]["namespace"], "openshift-marketplace")
            calls = (root / "calls").read_text().splitlines()
            self.assertEqual(sum(call.startswith("apply ") for call in calls), 2)
            self.assertFalse(any("subscription" in call or "csv" in call or call.startswith("create ")
                                 for call in calls))
            result = subprocess.run(["bash", str(script)], env=dict(env, OC_FAIL_APPLY="1"),
                                    text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("failed to apply CatalogSource", result.stderr)


class ReleaseTests(unittest.TestCase):
    def test_initial_version(self):
        self.assertEqual(release.next_version([]), "1.1.0")

    def test_next_release_is_1_1_and_later_patch_versions_use_numeric_order(self):
        self.assertEqual(release.next_version(["v1.0.9", "v1.0.28"]), "1.1.0")
        self.assertEqual(release.next_version(["v1.1.9", "v1.1.10"]), "1.1.11")

    def test_ignores_non_release_tags(self):
        self.assertEqual(release.next_version(["v1.1.5", "v2.0.0-rc1", "v01.0.9", "latest"]), "1.1.6")

    def test_increments_highest_major_and_minor(self):
        self.assertEqual(release.next_version(["v1.99.9", "v2.1.3"]), "2.1.4")

    def test_rejects_invalid_source_before_running_commands(self):
        with patch.object(release, "run") as run:
            with self.assertRaises(ValueError):
                release.verify_source("main")
            run.assert_not_called()

    def test_verifies_same_repository_merge(self):
        pr = {"merged_at": "2026-10-22", "merge_commit_sha": SOURCE,
              "base": {"ref": "main", "repo": {"full_name": release.REPOSITORY}},
              "head": {"ref": "develop", "repo": {"full_name": release.REPOSITORY}}}
        with patch.object(release, "run", side_effect=["", json.dumps([pr])]):
            release.verify_source(SOURCE)
        pr["head"]["repo"]["full_name"] = "fork/operator"
        with patch.object(release, "run", side_effect=["", json.dumps([pr])]):
            with self.assertRaises(ValueError):
                release.verify_source(SOURCE)

    def test_rejects_commit_without_merged_pr(self):
        with patch.object(release, "run", side_effect=["", "[]"]):
            with self.assertRaises(ValueError):
                release.verify_source(SOURCE)

    def reserve(self, tags, annotations, commit=SOURCE):
        def command(*args):
            if args[1:3] == ("tag", "--list"):
                return "\n".join(tags)
            if args[1] == "for-each-ref":
                return annotations.get(args[-1].split("/")[-1], "")
            if args[1] == "rev-parse":
                return commit
            return ""

        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "output"
            with patch.dict(os.environ, GITHUB_OUTPUT=str(output)), \
                    patch.object(release, "verify_source"), \
                    patch.object(release, "run", side_effect=command) as run:
                release.reserve(SOURCE)
            return run, output.read_text()

    def test_reserves_next_tag(self):
        run, output = self.reserve(["v1.0.5"], {})
        run.assert_any_call("git", "tag", "-a", "v1.1.0", SOURCE, "-m", f"Release-Source: {SOURCE}")
        run.assert_any_call("git", "push", "origin", "refs/tags/v1.1.0")
        self.assertIn("version=1.1.0\n", output)

    def test_retry_reuses_reservation_without_pushing(self):
        run, output = self.reserve(["v1.0.6", "v1.0.7"], {"v1.0.6": f"Release-Source: {SOURCE}"})
        self.assertIn("version=1.0.6\n", output)
        self.assertFalse(any(call.args[1] == "push" for call in run.call_args_list))

    def test_rejects_multiple_reservations(self):
        with self.assertRaisesRegex(ValueError, "Multiple releases"):
            self.reserve(["v1.0.6", "v1.0.7"], dict.fromkeys(["v1.0.6", "v1.0.7"], f"Release-Source: {SOURCE}"))

    def test_rejects_reservation_pointing_to_another_commit(self):
        with self.assertRaisesRegex(ValueError, "unexpected source"):
            self.reserve(["v1.0.6"], {"v1.0.6": f"Release-Source: {SOURCE}"}, commit="b" * 40)

    def test_reservation_round_trip_with_local_remote(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            remote = root / "remote.git"
            checkout = root / "checkout"
            subprocess.check_call(["git", "init", "--bare", "--quiet", str(remote)])
            subprocess.check_call(["git", "init", "--quiet", "--initial-branch=main", str(checkout)])

            def command(*args):
                return subprocess.check_output(args, cwd=checkout, text=True).strip()

            command("git", "config", "user.name", "Release test")
            command("git", "config", "user.email", "release@example.test")
            command("git", "commit", "--quiet", "--allow-empty", "-m", "Initial source")
            source = command("git", "rev-parse", "HEAD")
            command("git", "tag", "v1.0.5")
            command("git", "remote", "add", "origin", str(remote))
            command("git", "push", "--quiet", "origin", "main", "--tags")
            output = root / "output"
            with patch.dict(os.environ, GITHUB_OUTPUT=str(output)), \
                    patch.object(release, "verify_source"), \
                    patch.object(release, "run", side_effect=command):
                release.reserve(source)
                release.reserve(source)
            self.assertEqual(command("git", "tag", "--list"), "v1.0.5\nv1.1.0")
            self.assertEqual(command("git", "rev-parse", "v1.1.0^{commit}"), source)
            self.assertIn("refs/tags/v1.1.0", command("git", "ls-remote", "--tags", "origin"))
            self.assertEqual(output.read_text().count("version=1.1.0\n"), 2)


class WorkflowTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        workflows = Path(__file__).resolve().parents[1] / ".github/workflows"
        cls.workflow = yaml.load((workflows / "publish-quay.yml").read_text(), Loader=yaml.BaseLoader)
        cls.branch_flow = yaml.load((workflows / "branch-limits.yml").read_text(), Loader=yaml.BaseLoader)
        cls.publish = cls.workflow["jobs"]["publish"]

    def step(self, name):
        return next(step for step in self.publish["steps"] if step.get("name") == name)

    def test_only_main_push_and_manual_resume_trigger_releases(self):
        triggers = self.workflow["on"]
        self.assertEqual(triggers["push"], {"branches": ["main"]})
        self.assertIn("source", triggers["workflow_dispatch"]["inputs"])
        self.assertIn("github.ref == 'refs/heads/main'", self.publish["if"])

    def test_releases_use_one_lossless_queue_and_scoped_permissions(self):
        self.assertNotIn("concurrency", self.workflow)
        self.assertEqual(self.publish["concurrency"], {
            "group": "operator-production-release", "cancel-in-progress": "false", "queue": "max"})
        self.assertEqual(self.publish["environment"], "quay-release")
        self.assertEqual(self.publish["permissions"]["contents"], "write")
        self.assertEqual(self.workflow["permissions"]["contents"], "read")

    def test_reservation_runs_trusted_main_code_after_credential_check(self):
        self.assertEqual(self.step("Check out source")["with"]["ref"], "main")
        names = [step.get("name") for step in self.publish["steps"]]
        self.assertLess(names.index("Check credentials before reserving a release"),
                        names.index("Reserve or resume version"))
        self.assertEqual(self.step("Reserve or resume version")["env"]["SOURCE"],
                         "${{ inputs.source || github.sha }}")

    def test_pr_tests_are_mandatory(self):
        self.assertNotIn("if", self.workflow["jobs"]["test"])
        gate = self.workflow["jobs"]["ci-required"]["steps"][0]["run"]
        self.assertNotIn('.test.result == "skipped"', gate)
        self.assertIn('.test.result == "success"', gate)

    def test_allowed_pr_branches(self):
        script = self.branch_flow["jobs"]["check-flow"]["steps"][0]["run"]
        repository = "ShiftWise-AI/kubeoptix-operator"
        for base, head, head_repository, allowed in (
            ("develop", "feature/storage", repository, True),
            ("develop", "fix/pvc", repository, True),
            ("develop", "feature/components", repository, True),
            ("develop", "hotfix/pvc", repository, False),
            ("main", "feature/storage", repository, False),
            ("main", "fix/pvc", repository, False),
            ("main", "fix/harvester-1.0.2", repository, True),
            ("main", "feature/components", repository, False),
            ("main", "fix/components", repository, False),
            ("main", "fix/harvester-1.0.2", "fork/kubeoptix-operator", False),
            ("main", "develop", repository, True),
            ("main", "develop", "fork/kubeoptix-operator", False),
        ):
            with self.subTest(base=base, head=head, repository=head_repository):
                environment = dict(os.environ, BASE_REF=base, HEAD_REF=head,
                                   HEAD_REPOSITORY=head_repository, GITHUB_REPOSITORY=repository)
                result = subprocess.run(["bash", "-e", "-o", "pipefail", "-s"], env=environment,
                                        input=script, capture_output=True, text=True)
                self.assertEqual(result.returncode, 0 if allowed else 1, result.stdout + result.stderr)

    def test_governance_has_one_trigger_path_and_required_tests_remain(self):
        self.assertNotIn("branch-flow", self.workflow["jobs"])
        self.assertEqual(self.publish["needs"], ["test", "security"])
        self.assertEqual(
            self.workflow["jobs"]["ci-required"]["needs"], ["test", "security", "publish"],
        )
        self.assertIn("pull_request", self.branch_flow["on"])

    def test_component_version_is_independent_from_operator_release(self):
        build = self.step("Build Operator image without publishing")["with"]
        self.assertIn("COMPONENT_IMAGE_TAG=${{ env.COMPONENT_IMAGE_TAG }}", build["build-args"])
        self.assertNotIn("COMPONENT_IMAGE_TAG=${{ steps.release.outputs.version }}", build["build-args"])
        self.assertEqual(self.publish["env"]["COMPONENT_IMAGE_TAG"], "1.0.5")

    def test_all_release_images_support_reuse_and_provenance(self):
        for kind, name in (("operator", "Operator"), ("bundle", "OLM bundle")):
            build = self.step(f"Build {name} image without publishing")
            self.assertEqual(build["if"], f"steps.existing.outputs.{kind} != 'true'")
            self.assertIn("org.opencontainers.image.revision=${{ steps.release.outputs.source }}",
                          build["with"]["labels"])
            self.assertNotIn("github.sha", build["with"]["tags"])

    def test_mutable_aliases_require_current_source_and_highest_version(self):
        script = self.step("Update current release aliases without rolling back")["run"]
        self.assertIn('"$(git rev-parse origin/main)" != "$SOURCE"', script)
        self.assertIn('"$highest" != "v$VERSION"', script)

    def test_every_workflow_shell_step_has_valid_bash_syntax(self):
        for job in self.workflow["jobs"].values():
            for step in job.get("steps", []):
                if "run" in step:
                    with self.subTest(step=step.get("name", "unnamed")):
                        subprocess.run(["bash", "-n"], input=step["run"], text=True, check=True)

    def run_alias_update(self, current, highest):
        helpers = (
            'git() { case "$1" in '
            'fetch) return 0 ;; '
            'tag) printf "%s\\n" "$HIGHEST" ;; '
            'rev-parse) printf "%s\\n" "$CURRENT" ;; '
            '*) return 1 ;; esac; }\n'
            'docker() { if [[ "$1 $2" == "buildx imagetools" ]]; then '
            'case "$*" in '
            '*-catalog:stable*) printf "%s\\n" "$CATALOG_DIGEST" ;; '
            '*) printf "%s\\n" "$OPERATOR_DIGEST" ;; esac; '
            'else printf "%s\\n" "$*" >> "$DOCKER_LOG"; fi; }\n'
        )
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "docker.log"
            environment = dict(os.environ, SOURCE=SOURCE, CURRENT=current, HIGHEST=highest,
                               VERSION="1.0.6", OPERATOR_DIGEST="sha256:" + "b" * 64,
                               CATALOG_DIGEST="sha256:" + "c" * 64, DOCKER_LOG=str(log))
            script = self.step("Update current release aliases without rolling back")["run"]
            subprocess.run(["bash", "-e", "-o", "pipefail", "-c", helpers + script],
                           env=environment, capture_output=True, text=True, check=True)
            return log.read_text() if log.exists() else ""

    def test_current_release_updates_operator_alias_only(self):
        commands = self.run_alias_update(SOURCE, "v1.0.6")
        self.assertIn("push quay.io/parraes/shiftwise-operator:latest\n", commands)
        self.assertNotIn("shiftwise-operator-catalog", commands)

    def test_catalog_and_community_are_manual_only(self):
        workflows = Path(__file__).resolve().parents[1] / ".github/workflows"
        for name in ("publish-catalog.yml", "prepare-community.yml"):
            workflow = yaml.load((workflows / name).read_text(), Loader=yaml.BaseLoader)
            self.assertEqual(list(workflow["on"]), ["workflow_dispatch"])
            job = next(iter(workflow["jobs"].values()))
            self.assertIn("github.ref == 'refs/heads/main'", job["if"])
            self.assertIn("version", workflow["on"]["workflow_dispatch"]["inputs"])
            for step in job["steps"]:
                if "run" in step:
                    subprocess.run(["bash", "-n"], input=step["run"], text=True, check=True)
        scripts = "\n".join(step.get("run", "") for step in self.publish["steps"])
        self.assertNotIn("docker push quay.io/parraes/shiftwise-operator-catalog", scripts)
        self.assertNotIn("Build OLM catalog image without publishing",
                         [step.get("name") for step in self.publish["steps"]])

    def test_community_pr_is_explicitly_opted_in(self):
        path = Path(__file__).resolve().parents[1] / ".github/workflows/prepare-community.yml"
        workflow = yaml.load(path.read_text(), Loader=yaml.BaseLoader)
        option = workflow["on"]["workflow_dispatch"]["inputs"]["open_pull_request"]
        self.assertEqual(option["type"], "boolean")
        self.assertEqual(option["default"], "false")
        steps = workflow["jobs"]["prepare"]["steps"]
        step = next(step for step in steps if step.get("name") == "Open community pull request")
        self.assertEqual(step["if"], "inputs.open_pull_request")
        self.assertEqual(step["env"]["GH_TOKEN"], "${{ secrets.COMMUNITY_PR_TOKEN }}")

    def test_historical_source_does_not_update_aliases(self):
        self.assertEqual(self.run_alias_update("d" * 40, "v1.0.6"), "")

    def test_older_version_does_not_update_aliases(self):
        self.assertEqual(self.run_alias_update(SOURCE, "v1.0.7"), "")


if __name__ == "__main__":
    unittest.main()