#!/usr/bin/env python3
"""Prepare an existing published bundle for the OpenShift community repository."""
import argparse
import re
import shutil
from pathlib import Path

import yaml


PACKAGE = "shiftwise-operator"
SEMVER = re.compile(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)")


def version_tuple(value):
    if not SEMVER.fullmatch(value):
        raise ValueError(f"Expected a complete semantic version, got {value!r}")
    return tuple(map(int, value.split(".")))


def prepare(bundle, community, destination, version):
    target_version = version_tuple(version)
    package = community / "operators" / PACKAGE
    settings = yaml.safe_load((package / "ci.yaml").read_text())
    mappings = settings["fbc"]["catalog_mapping"]
    matching = [item for item in mappings if set(item["catalog_names"]) ==
                {"v4.18", "v4.19", "v4.20", "v4.21", "v4.22"}]
    if not settings["fbc"]["enabled"] or len(matching) != 1 or matching[0]["type"] != "olm.template.basic":
        raise ValueError("Community catalog mapping changed; review it before publishing")
    template = matching[0]["template_name"]
    if Path(template).name != template:
        raise ValueError("Invalid community catalog template")
    catalog = yaml.safe_load((package / "catalog-templates" / template).read_text())
    channels = [entry for entry in catalog["entries"]
                if entry.get("schema") == "olm.channel" and entry.get("name") == "stable"
                and entry.get("package") == PACKAGE]
    if len(channels) != 1:
        raise ValueError("Expected one community stable channel")
    entries = channels[0]["entries"]
    names = {entry["name"] for entry in entries}
    heads = names - {entry["replaces"] for entry in entries if entry.get("replaces") in names}
    if len(heads) != 1:
        raise ValueError("Community stable channel must have exactly one head")
    head = heads.pop()
    prefix = PACKAGE + ".v"
    if not head.startswith(prefix) or version_tuple(head[len(prefix):]) >= target_version:
        raise ValueError("New version must be newer than the community stable head")
    if (package / version).exists():
        raise ValueError("Version already exists in the community repository")

    manifests = bundle / "manifests"
    csvs = list(manifests.glob("*.clusterserviceversion.yaml"))
    if len(csvs) != 1:
        raise ValueError("Bundle must contain exactly one CSV")
    csv = yaml.safe_load(csvs[0].read_text())
    if csv["metadata"]["name"] != f"{PACKAGE}.v{version}" or str(csv["spec"]["version"]) != version:
        raise ValueError("Bundle CSV version does not match the requested version")
    annotations = yaml.safe_load((bundle / "metadata" / "annotations.yaml").read_text())
    if annotations["annotations"]["operators.operatorframework.io.bundle.package.v1"] != PACKAGE:
        raise ValueError("Bundle package does not match")
    annotations["annotations"]["com.redhat.openshift.versions"] = "v4.18-v4.22"
    annotations["annotations"]["operators.operatorframework.io.test.mediatype.v1"] = "scorecard+v1"
    annotations["annotations"]["operators.operatorframework.io.test.config.v1"] = "tests/scorecard/"
    csv["spec"]["replaces"] = head

    output = destination / "operators" / PACKAGE / version
    if output.exists():
        raise ValueError("Output directory already exists")
    shutil.copytree(bundle, output)
    (output / "manifests" / csvs[0].name).write_text(yaml.safe_dump(csv, sort_keys=False))
    (output / "metadata" / "annotations.yaml").write_text(yaml.safe_dump(annotations, sort_keys=False))
    shutil.copytree(package / head[len(prefix):] / "tests", output / "tests")
    config = {"catalog_templates": [{"template_name": template, "channels": ["stable"], "replaces": head}]}
    (output / "release-config.yaml").write_text(yaml.safe_dump(config, sort_keys=False))
    return head


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--bundle", type=Path, required=True)
    parser.add_argument("--community", type=Path, required=True)
    parser.add_argument("--destination", type=Path, required=True)
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    print(f"Prepared community bundle replacing {prepare(args.bundle, args.community, args.destination, args.version)}")
