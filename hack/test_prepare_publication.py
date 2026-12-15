import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import yaml


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


community = load("prepare_community", "prepare-community.py")
olm = load("generate_olm", "generate-olm.py")


def write(path, obj):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(yaml.safe_dump(obj))


class CommunityPreparationTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        root = Path(self.directory.name)
        self.bundle = root / "bundle"
        self.community = root / "community"
        self.destination = root / "result"
        package = self.community / "operators/shiftwise-operator"
        write(package / "ci.yaml", {"fbc": {"enabled": True, "catalog_mapping": [{
            "catalog_names": ["v4.18", "v4.19", "v4.20", "v4.21", "v4.22"],
            "template_name": "v4.22.yaml", "type": "olm.template.basic"}]}})
        write(package / "catalog-templates/v4.22.yaml", {"entries": [{
            "schema": "olm.channel", "package": "shiftwise-operator", "name": "stable",
            "entries": [{"name": "shiftwise-operator.v1.0.14"}]}]})
        write(package / "1.0.14/tests/scorecard/config.yaml", {"kind": "Configuration"})
        write(self.bundle / "metadata/annotations.yaml", {"annotations": {
            "operators.operatorframework.io.bundle.package.v1": "shiftwise-operator"}})
        write(self.bundle / "manifests/shiftwise-operator.v1.1.0.clusterserviceversion.yaml", {
            "metadata": {"name": "shiftwise-operator.v1.1.0"}, "spec": {"version": "1.1.0"}})

    def test_prepare_uses_community_head_and_selected_compatibility(self):
        self.assertEqual(community.prepare(self.bundle, self.community, self.destination, "1.1.0"),
                         "shiftwise-operator.v1.0.14")
        output = self.destination / "operators/shiftwise-operator/1.1.0"
        csv = yaml.safe_load(next((output / "manifests").glob("*.clusterserviceversion.yaml")).read_text())
        self.assertEqual(csv["spec"]["replaces"], "shiftwise-operator.v1.0.14")
        annotations = yaml.safe_load((output / "metadata/annotations.yaml").read_text())
        self.assertEqual(annotations["annotations"]["com.redhat.openshift.versions"], "v4.18-v4.22")
        config = yaml.safe_load((output / "release-config.yaml").read_text())
        self.assertEqual(config["catalog_templates"][0]["replaces"], "shiftwise-operator.v1.0.14")
        self.assertTrue((output / "tests/scorecard/config.yaml").exists())

    def test_rejects_old_versions_and_mismatched_bundle(self):
        for version in ("1.0.14", "1.1", "1.2.0"):
            with self.subTest(version=version), self.assertRaises(ValueError):
                community.prepare(self.bundle, self.community, self.destination, version)

    def test_rejects_changed_catalog_mapping(self):
        path = self.community / "operators/shiftwise-operator/ci.yaml"
        write(path, {"fbc": {"enabled": True, "catalog_mapping": []}})
        with self.assertRaisesRegex(ValueError, "mapping changed"):
            community.prepare(self.bundle, self.community, self.destination, "1.1.0")


class CommunitySubmissionTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.repo = self.root / "community"
        self.repo.mkdir()
        self.fork = self.root / "fork.git"
        self.env = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull)
        subprocess.run(["git", "init", "-q", "--initial-branch=main", str(self.repo)],
                       env=self.env, check=True)
        subprocess.run(["git", "init", "-q", "--bare", str(self.fork)], env=self.env, check=True)
        package = self.repo / "operators/shiftwise-operator"
        package.mkdir(parents=True)
        (package / "ci.yaml").write_text("baseline\n")
        self.git("add", ".")
        self.git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
                 "commit", "-qm", "baseline\n\nCo-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>")

        source = self.root / "submission/operators/shiftwise-operator/1.1.9"
        source.mkdir(parents=True)
        (source / "bundle.yaml").write_text("bundle\n")
        bin_dir = self.root / "bin"
        bin_dir.mkdir()
        git_wrapper = bin_dir / "git"
        git_wrapper.write_text("""#!/usr/bin/env bash
args=()
for arg in "$@"; do
  if [[ "$arg" == "https://github.com/example/community-operators-prod.git" ]]; then
    args+=("$FORK_PATH")
  else
    args+=("$arg")
  fi
done
exec "$REAL_GIT" "${args[@]}"
""")
        git_wrapper.chmod(0o755)
        gh = bin_dir / "gh"
        gh.write_text("""#!/usr/bin/env bash
printf '%s\\n' "$*" >> "$GH_CALLS"
if [[ "$*" == *"repos/example/community-operators-prod"* ]]; then
  echo redhat-openshift-ecosystem/community-operators-prod
elif [[ "$*" == *"--method GET"* ]]; then
  printf '%s\\n' "${EXISTING_PR:-}"
elif [[ "$*" == *"--method POST"* ]]; then
  [[ "${FAIL_PR:-}" != "1" ]] || exit 1
  echo https://github.com/redhat-openshift-ecosystem/community-operators-prod/pull/42
else
  exit 1
fi
""")
        gh.chmod(0o755)
        self.env.update(PATH=f"{bin_dir}:{os.environ['PATH']}", REAL_GIT=shutil.which("git"),
                        FORK_PATH=str(self.fork), GH_CALLS=str(self.root / "gh-calls"),
                        RUNNER_TEMP=str(self.root), GITHUB_STEP_SUMMARY=str(self.root / "summary"),
                        GH_TOKEN="test-token", COMMUNITY_FORK_OWNER="example",
                        COMMUNITY_DCO_NAME="Example Contributor",
                        COMMUNITY_DCO_EMAIL="contributor@example.invalid", VERSION="1.1.9")

    def git(self, *args):
        return subprocess.run(["git", "-C", str(self.repo), *args], env=self.env,
                              text=True, capture_output=True, check=True).stdout

    def submit(self):
        return subprocess.run(["bash", str(Path(__file__).with_name("submit-community.sh"))],
                              cwd=self.root, env=self.env, text=True, capture_output=True)

    def test_creates_signed_off_pr_and_reuses_existing_pr(self):
        result = self.submit()
        self.assertEqual(result.returncode, 0, result.stderr)
        message = self.git("log", "-1", "--format=%B")
        self.assertIn("Signed-off-by: Example Contributor <contributor@example.invalid>", message)
        self.assertEqual(self.git("show", "--format=", "--name-only").strip(),
                         "operators/shiftwise-operator/1.1.9/bundle.yaml")
        self.assertIn("/pull/42", (self.root / "summary").read_text())
        self.env["EXISTING_PR"] = "https://github.com/example/pull/42"
        result = self.submit()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Existing pull request", result.stdout)
        self.assertEqual((self.root / "gh-calls").read_text().count("--method POST"), 1)

    def test_does_not_overwrite_branch_after_pr_creation_failure(self):
        self.env["FAIL_PR"] = "1"
        result = self.submit()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("PR creation failed", result.stderr)
        self.env.pop("FAIL_PR")
        result = self.submit()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("already exists without an open PR", result.stderr)


class ManualCatalogTests(unittest.TestCase):
    def test_generated_csv_exposes_shiftwise_for_creation(self):
        csv = olm.csv()
        owned = csv["spec"]["customresourcedefinitions"]["owned"]
        annotations = csv["metadata"]["annotations"]
        hidden = json.loads(annotations.get("operators.operatorframework.io/internal-objects", "[]"))
        self.assertNotIn("shiftwises.shiftwise.ai", hidden)
        self.assertTrue(any(crd["name"] == "shiftwises.shiftwise.ai" for crd in owned))
        examples = json.loads(annotations["alm-examples"])
        self.assertTrue(any(example["apiVersion"] == "shiftwise.ai/v1alpha1"
                            and example["kind"] == "ShiftWise" for example in examples))
        crd = olm.load_yaml(olm.ROOT / "config/crd/bases/shiftwise.ai_shiftwises.yaml")
        self.assertNotEqual(crd["metadata"].get("annotations", {}).get("console.openshift.io/disable-creation"),
                            "true")
        current_bundle = next(
            doc for doc in olm.catalog(csv)
            if doc.get("schema") == "olm.bundle" and doc.get("name") == olm.CSV_NAME
        )
        metadata = next(prop["value"] for prop in current_bundle["properties"]
                        if prop["type"] == "olm.csv.metadata")
        self.assertEqual(metadata["annotations"], annotations)
        self.assertEqual(metadata["crdDescriptions"]["owned"], owned)

    def test_catalog_includes_maintainer_and_portal(self):
        csv = olm.csv()
        bundle = next(doc for doc in olm.catalog(csv)
                      if doc.get("schema") == "olm.bundle" and doc.get("name") == olm.CSV_NAME)
        metadata = next(prop["value"] for prop in bundle["properties"]
                        if prop["type"] == "olm.csv.metadata")
        self.assertIn({"name": "KubeOptix-AI", "email": "pedroarraes@gmail.com"}, csv["spec"]["maintainers"])
        self.assertIn({"name": "KubeOptix-AI", "url": "https://kuboptix.ai"}, csv["spec"]["links"])
        self.assertEqual(metadata["maintainers"], csv["spec"]["maintainers"])
        self.assertEqual(metadata["links"], csv["spec"]["links"])

    def test_catalog_retains_current_and_recovered_history(self):
        csv_obj = olm.csv()
        csv_obj["metadata"]["name"] = "shiftwise-operator.v1.1.5"
        csv_obj["spec"]["version"] = "1.1.5"
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / "catalog/shiftwise-operator/catalog.yaml"
            csv_path = root / "bundle.csv"
            history = root / "history.yaml"
            path.parent.mkdir(parents=True)

            def catalog_documents(version):
                name = f"shiftwise-operator.v{version}"
                return [
                    {"schema": "olm.channel", "package": "shiftwise-operator",
                     "name": "stable", "entries": [{"name": name}]},
                    {"schema": "olm.bundle", "package": "shiftwise-operator",
                     "name": name, "image": f"example.com/bundle:v{version}"},
                ]

            path.write_text(yaml.safe_dump_all(catalog_documents("1.1.3")))
            history.write_text(yaml.safe_dump_all(catalog_documents("1.0.14")))
            write(csv_path, csv_obj)
            with patch.object(olm, "ROOT", root), patch.object(olm, "VERSION", "1.1.5"), \
                    patch.object(olm, "CSV_NAME", "shiftwise-operator.v1.1.5"):
                olm.generate_catalog_only(csv_path)
                docs = list(yaml.safe_load_all(path.read_text()))
                channel = next(doc for doc in docs if doc["schema"] == "olm.channel")
                self.assertEqual([entry["name"] for entry in channel["entries"]],
                                 ["shiftwise-operator.v1.1.5", "shiftwise-operator.v1.1.3"])
                path.write_text(yaml.safe_dump_all(catalog_documents("1.1.3")))
                olm.generate_catalog_only(csv_path, history)
            docs = list(yaml.safe_load_all(path.read_text()))
            channel = next(doc for doc in docs if doc["schema"] == "olm.channel")
            self.assertEqual(channel["entries"], [
                {"name": "shiftwise-operator.v1.1.5", "replaces": "shiftwise-operator.v1.1.3"},
                {"name": "shiftwise-operator.v1.1.3", "replaces": "shiftwise-operator.v1.0.14"},
                {"name": "shiftwise-operator.v1.0.14"},
            ])
            self.assertEqual({doc["name"] for doc in docs if doc["schema"] == "olm.bundle"},
                             {"shiftwise-operator.v1.0.14", "shiftwise-operator.v1.1.3",
                              "shiftwise-operator.v1.1.5"})
            path.write_text(yaml.safe_dump_all(catalog_documents("1.1.3")))
            history.write_text(yaml.safe_dump_all(catalog_documents("1.0.14")[:1]))
            with patch.object(olm, "ROOT", root), patch.object(olm, "VERSION", "1.1.5"), \
                    patch.object(olm, "CSV_NAME", "shiftwise-operator.v1.1.5"):
                with self.assertRaisesRegex(ValueError, "complete stable channel"):
                    olm.generate_catalog_only(csv_path, history)
            self.assertEqual(len(list(yaml.safe_load_all(path.read_text()))), 2)

    def test_catalog_accepts_only_newer_matching_bundle(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            catalog = root / "catalog/shiftwise-operator/catalog.yaml"
            csv = root / "bundle.csv"
            write(catalog, {"schema": "olm.channel", "package": "shiftwise-operator",
                            "name": "stable", "entries": [{"name": "shiftwise-operator.v1.0.14"}]})
            write(csv, {"metadata": {"name": "shiftwise-operator.v1.1.0"}, "spec": {"version": "1.1.0"}})
            with patch.object(olm, "ROOT", root), patch.object(olm, "VERSION", "1.1.0"), \
                    patch.object(olm, "CSV_NAME", "shiftwise-operator.v1.1.0"), \
                    patch.object(olm, "catalog", return_value=[{"schema": "olm.package"}]) as generate:
                olm.generate_catalog_only(csv)
                generate.assert_called_once()
            write(catalog, {"schema": "olm.channel", "package": "shiftwise-operator",
                            "name": "stable", "entries": [{"name": "shiftwise-operator.v1.1.0"}]})
            with patch.object(olm, "ROOT", root), patch.object(olm, "VERSION", "1.1.0"), \
                    patch.object(olm, "CSV_NAME", "shiftwise-operator.v1.1.0"):
                with self.assertRaisesRegex(ValueError, "newer"):
                    olm.generate_catalog_only(csv)


if __name__ == "__main__":
    unittest.main()
