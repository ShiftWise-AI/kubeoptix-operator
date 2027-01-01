#!/usr/bin/env python3
"""Generate the OLM bundle CSV and file-based catalog for the current VERSION."""
from __future__ import annotations

import base64
import argparse
import json
import os
import shutil
from copy import deepcopy
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[1]
VERSION = os.environ.get("VERSION", "1.0.0")
PREVIOUS_VERSION = os.environ.get("PREVIOUS_VERSION", "")
QUAY_ORG = os.environ.get("QUAY_ORG", "parraes")
PACKAGE = "shiftwise-operator"
CSV_NAME = f"{PACKAGE}.v{VERSION}"
# OPERATOR_IMG/BUNDLE_IMG can be overridden with full image references (e.g.
# by hack/install-catalog.sh --build); otherwise they default to the public
# quay.io images already published for the current VERSION.
OPERATOR_IMG = os.environ.get("OPERATOR_IMG", f"quay.io/{QUAY_ORG}/shiftwise-operator:{VERSION}")
BUNDLE_IMG = os.environ.get("BUNDLE_IMG", f"quay.io/{QUAY_ORG}/shiftwise-operator-bundle:v{VERSION}")
SA = "shiftwise-operator-controller-manager"
RESOURCE_DEFAULTS = {
    "harvester": ("Harvester", "500m", "1Gi", "2000m", "4Gi"),
    "analyzer": ("Analyzer", "250m", "512Mi", "1000m", "2Gi"),
    "configurations": ("Configurations", "100m", "256Mi", "", "768Mi"),
    "coreAI": ("Core AI", "500m", "1Gi", "2000m", "4Gi"),
    "dashboard": ("Dashboard", "50m", "64Mi", "500m", "256Mi"),
    "oauthProxy": ("OAuth proxy", "50m", "64Mi", "200m", "128Mi"),
    "reporter": ("Reporter", "500m", "1Gi", "2000m", "4Gi"),
    "postgres": ("PostgreSQL", "100m", "256Mi", "", "512Mi"),
}


def load_yaml(path: Path):
    with path.open() as fh:
        return yaml.safe_load(fh)


def dump_yaml(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w") as fh:
        yaml.safe_dump(data, fh, sort_keys=False, width=10**9)


def icon() -> dict:
    png = (ROOT / "config/manifests/logo.png").read_bytes()
    return {"mediatype": "image/png", "base64data": base64.b64encode(png).decode("ascii")}


def version_tuple(version: str) -> tuple[int, int, int]:
    parts = tuple(int(part) for part in version.split("."))
    if len(parts) != 3:
        raise ValueError(f"invalid semantic version: {version}")
    return parts


def sample() -> dict:
    return load_yaml(ROOT / "config/samples/shiftwise.ai_v1alpha1_shiftwise.yaml")


def deployment_spec() -> dict:
    dep = load_yaml(ROOT / "config/manager/manager.yaml")
    spec = deepcopy(dep["spec"])
    spec.pop("paused", None)
    # config/manager/manager.yaml pins a static image reference used for
    # `oc apply -k config/default`-style deploys; the CSV must always ship
    # the image actually built/published for this VERSION (OPERATOR_IMG).
    for container in spec["template"]["spec"]["containers"]:
        if container.get("name") == "manager":
            container["image"] = OPERATOR_IMG
    return spec


def spec_descriptors() -> list:
    descriptors = [
        {
            "path": "timeZone",
            "displayName": "Time zone",
            "description": (
                "IANA time zone shared by all application containers and the Dashboard runtime. "
                "Invalid names are reported in status without replacing valid workloads. "
                "Defaults to America/Sao_Paulo."
            ),
            "x-descriptors": ["urn:alm:descriptor:com.tectonic.ui:text"],
        }
    ]
    for container, (display_name, request_cpu, request_memory, limit_cpu, limit_memory) in RESOURCE_DEFAULTS.items():
        defaults = (
            ("requests.cpu", request_cpu),
            ("requests.memory", request_memory),
            ("limits.cpu", limit_cpu),
            ("limits.memory", limit_memory),
        )
        for field, default in defaults:
            kind, dimension = field.split(".", 1)
            removal = ""
            if kind == "limits":
                removal = " Set an empty value to remove the default limit."
            if default:
                description = f"{display_name} {kind[:-1]} {dimension} default: {default}.{removal}"
            else:
                description = f"{display_name} has no default {dimension} limit.{removal}"
            descriptors.append({
                "path": f"resources.{container}.{field}",
                "displayName": f"{display_name} {kind[:-1]} {dimension}",
                "description": description,
                "x-descriptors": ["urn:alm:descriptor:com.tectonic.ui:text"],
            })
    return descriptors


def cluster_rules() -> list:
    return load_yaml(ROOT / "config/rbac/role.yaml")["rules"]


def leader_rules() -> list:
    return load_yaml(ROOT / "config/rbac/leader_election_role.yaml")["rules"]


def previous_version() -> str:
    if PREVIOUS_VERSION:
        return PREVIOUS_VERSION

    catalog_path = ROOT / "catalog/shiftwise-operator/catalog.yaml"
    if not catalog_path.exists():
        return ""
    for document in yaml.safe_load_all(catalog_path.open()):
        if (
            document
            and document.get("schema") == "olm.channel"
            and document.get("package") == PACKAGE
            and document.get("name") == "stable"
        ):
            entries = document.get("entries", [])
            if entries:
                prefix = f"{PACKAGE}.v"
                previous = [
                    entry["name"][len(prefix):]
                    for entry in entries
                    if entry.get("name", "").startswith(prefix)
                    and version_tuple(entry["name"][len(prefix):]) < version_tuple(VERSION)
                ]
                if previous:
                    return max(previous, key=version_tuple)
    return ""


def csv() -> dict:
    previous = previous_version()
    return {
        "apiVersion": "operators.coreos.com/v1alpha1",
        "kind": "ClusterServiceVersion",
        "metadata": {
            "name": CSV_NAME,
            "namespace": "placeholder",
            "annotations": {
                "alm-examples": json.dumps([sample()], indent=2),
                "capabilities": "Basic Install",
                "categories": "AI/Machine Learning,OpenShift Optional",
                "containerImage": OPERATOR_IMG,
                "createdAt": "2026-08-31T00:00:00Z",
                "description": "ShiftWise operator that reconciles the KubeOptix platform on OpenShift.",
                "operators.operatorframework.io/suggested-namespace": "shiftwise-ai",
                "repository": "https://github.com/ShiftWise-AI/kubeoptix-operator",
                "support": "ShiftWise AI",
            },
        },
        "spec": {
            "displayName": "ShiftWise Operator",
            **(
                {"replaces": f"{PACKAGE}.v{previous}"}
                if previous
                else {}
            ),
            "description": (
                "Operador Kubernetes/OpenShift que reconcilia o CR ShiftWise na plataforma "
                "KubeOptix (Harvester, Analyzer, Core AI, Configurations, Reporter, Dashboard "
                "e PostgreSQL)."
            ),
            "keywords": ["shiftwise", "kubeoptix", "openshift", "kubernetes", "aiops"],
            "maintainers": [{"name": "KubeOptix-AI"}],
            "provider": {"name": "ShiftWise AI"},
            "maturity": "alpha",
            "minKubeVersion": "1.26.0",
            "version": VERSION,
            "links": [
                {
                    "name": "ShiftWise Operator",
                    "url": "https://github.com/ShiftWise-AI/kubeoptix-operator",
                },
                {
                    "name": "KubeOptix-AI",
                    "url": "https://kuboptix.ai",
                },
            ],
            "icon": [icon()],
            "installModes": [
                {"type": "OwnNamespace", "supported": True},
                {"type": "SingleNamespace", "supported": True},
                {"type": "MultiNamespace", "supported": False},
                {"type": "AllNamespaces", "supported": True},
            ],
            "customresourcedefinitions": {
                "owned": [
                    {
                        "name": "shiftwises.shiftwise.ai",
                        "version": "v1alpha1",
                        "kind": "ShiftWise",
                        "displayName": "ShiftWise",
                        "description": "Instância da plataforma KubeOptix gerenciada pelo ShiftWise Operator.",
                        "specDescriptors": spec_descriptors(),
                    }
                ]
            },
            "relatedImages": [{"name": "manager", "image": OPERATOR_IMG}],
            "install": {
                "strategy": "deployment",
                "spec": {
                    "clusterPermissions": [
                        {"serviceAccountName": SA, "rules": cluster_rules()}
                    ],
                    "permissions": [{"serviceAccountName": SA, "rules": leader_rules()}],
                    "deployments": [
                        {
                            "name": "shiftwise-operator-controller-manager",
                            "spec": deployment_spec(),
                        }
                    ],
                },
            },
        },
    }


def catalog(csv_obj: dict, history_path: Path | None = None) -> list:
    spec = csv_obj["spec"]
    previous = previous_version()
    catalog_path = ROOT / "catalog/shiftwise-operator/catalog.yaml"
    previous_entries = {}
    previous_bundles = {}
    for path in (catalog_path, history_path):
        if path is None or not path.exists():
            continue
        with path.open() as stream:
            documents = list(yaml.safe_load_all(stream))
        if path == history_path:
            channels = [doc for doc in documents if doc and doc.get("schema") == "olm.channel"
                        and doc.get("package") == PACKAGE and doc.get("name") == "stable"]
            bundle_names = {doc.get("name") for doc in documents if doc
                            and doc.get("schema") == "olm.bundle" and doc.get("package") == PACKAGE}
            if (len(channels) != 1 or not channels[0].get("entries")
                    or any(entry.get("name") not in bundle_names for entry in channels[0]["entries"])):
                raise ValueError("Historical catalog must contain a complete stable channel")
            prefix = f"{PACKAGE}.v"
            for entry in channels[0]["entries"]:
                name = entry["name"]
                if not name.startswith(prefix) or version_tuple(name[len(prefix):]) >= version_tuple(VERSION):
                    raise ValueError("Historical catalog entries must be older than the selected version")
        for document in documents:
            if not document or document.get("package") != PACKAGE:
                continue
            if document.get("schema") == "olm.channel" and document.get("name") == "stable":
                for entry in document.get("entries", []):
                    if entry.get("name") != CSV_NAME:
                        previous_entries[entry["name"]] = dict(entry)
            elif document.get("schema") == "olm.bundle" and document.get("name") != CSV_NAME:
                name = document["name"]
                if name in previous_bundles and previous_bundles[name] != document:
                    raise ValueError(f"Conflicting catalog bundle: {name}")
                previous_bundles[name] = document

    current_entry = {"name": CSV_NAME}
    if previous:
        current_entry["replaces"] = f"{PACKAGE}.v{previous}"
    channel_entries = sorted(
        [*previous_entries.values(), current_entry],
        key=lambda entry: version_tuple(entry["name"].removeprefix(f"{PACKAGE}.v")),
        reverse=True,
    )
    for index, entry in enumerate(channel_entries):
        entry.pop("replaces", None)
        if index + 1 < len(channel_entries):
            entry["replaces"] = channel_entries[index + 1]["name"]

    current_bundle = {
        "schema": "olm.bundle",
        "package": PACKAGE,
        "name": CSV_NAME,
        "image": BUNDLE_IMG,
        "properties": [
            {
                "type": "olm.package",
                "value": {"packageName": PACKAGE, "version": VERSION},
            },
            {
                "type": "olm.gvk",
                "value": {
                    "group": "shiftwise.ai",
                    "kind": "ShiftWise",
                    "version": "v1alpha1",
                },
            },
            {
                "type": "olm.csv.metadata",
                "value": {
                    "annotations": csv_obj["metadata"]["annotations"],
                    "apiServiceDefinitions": {},
                    "crdDescriptions": spec["customresourcedefinitions"],
                    "description": spec["description"],
                    "displayName": spec["displayName"],
                    "icon": spec["icon"],
                    "installModes": spec["installModes"],
                    "keywords": spec["keywords"],
                    "links": spec["links"],
                    "maintainers": spec["maintainers"],
                    "maturity": spec["maturity"],
                    "provider": spec["provider"],
                    "version": spec["version"],
                },
            },
        ],
    }

    return [
        {
            "schema": "olm.package",
            "name": PACKAGE,
            "defaultChannel": "stable",
            # OperatorHub tiles use the package icon (object), not CSV spec.icon (list).
            "icon": spec["icon"][0],
        },
        {
            "schema": "olm.channel",
            "package": PACKAGE,
            "name": "stable",
            "entries": channel_entries,
        },
        *previous_bundles.values(),
        current_bundle,
    ]


def main() -> None:
    csv_obj = csv()
    dump_yaml(ROOT / "config/manifests/bases/shiftwise-operator.clusterserviceversion.yaml", csv_obj)

    bundle_manifests = ROOT / "bundle/manifests"
    bundle_manifests.mkdir(parents=True, exist_ok=True)
    current_csv_name = f"{CSV_NAME}.clusterserviceversion.yaml"
    for existing_csv in bundle_manifests.glob(f"{PACKAGE}.v*.clusterserviceversion.yaml"):
        if existing_csv.name != current_csv_name:
            existing_csv.unlink()

    dump_yaml(ROOT / f"bundle/manifests/{CSV_NAME}.clusterserviceversion.yaml", csv_obj)

    crd_src = ROOT / "config/crd/bases/shiftwise.ai_shiftwises.yaml"
    crd_dst = ROOT / "bundle/manifests/shiftwise.ai_shiftwises.yaml"
    crd_dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(crd_src, crd_dst)

    annotations = {
        "annotations": {
            "operators.operatorframework.io.bundle.mediatype.v1": "registry+v1",
            "operators.operatorframework.io.bundle.manifests.v1": "manifests/",
            "operators.operatorframework.io.bundle.metadata.v1": "metadata/",
            "operators.operatorframework.io.bundle.package.v1": PACKAGE,
            "operators.operatorframework.io.bundle.channels.v1": "stable",
            "operators.operatorframework.io.bundle.channel.default.v1": "stable",
        }
    }
    dump_yaml(ROOT / "bundle/metadata/annotations.yaml", annotations)

    catalog_docs = catalog(csv_obj)
    catalog_path = ROOT / "catalog/shiftwise-operator/catalog.yaml"
    catalog_path.parent.mkdir(parents=True, exist_ok=True)
    with catalog_path.open("w") as fh:
        yaml.safe_dump_all(catalog_docs, fh, sort_keys=False, width=10**9)

    print(f"generated bundle and catalog for {CSV_NAME}")


def generate_catalog_only(csv_path: Path, history_path: Path | None = None) -> None:
    csv_obj = load_yaml(csv_path)
    if csv_obj["metadata"]["name"] != CSV_NAME or str(csv_obj["spec"]["version"]) != VERSION:
        raise ValueError("Bundle CSV version does not match the selected release")
    catalog_path = ROOT / "catalog/shiftwise-operator/catalog.yaml"
    with catalog_path.open() as stream:
        documents = list(yaml.safe_load_all(stream))
    channels = [item for item in documents if item and item.get("schema") == "olm.channel"
                and item.get("package") == PACKAGE and item.get("name") == "stable"]
    if len(channels) != 1 or not channels[0].get("entries"):
        raise ValueError("Published catalog must contain exactly one nonempty stable channel")
    prefix = f"{PACKAGE}.v"
    versions = []
    for entry in channels[0]["entries"]:
        if not entry["name"].startswith(prefix):
            raise ValueError("Unexpected catalog entry")
        versions.append(version_tuple(entry["name"][len(prefix):]))
    if version_tuple(VERSION) <= max(versions):
        raise ValueError("Selected version must be newer than the current stable catalog")
    if history_path is not None and not history_path.is_file():
        raise ValueError("Historical catalog file does not exist")
    catalog_docs = catalog(csv_obj, history_path)
    with catalog_path.open("w") as fh:
        yaml.safe_dump_all(catalog_docs, fh, sort_keys=False, width=10**9)
    print(f"generated catalog for {CSV_NAME}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--catalog-only", type=Path, metavar="CSV")
    parser.add_argument("--history", type=Path, metavar="CATALOG")
    args = parser.parse_args()
    if args.catalog_only:
        generate_catalog_only(args.catalog_only, args.history)
    else:
        if args.history:
            parser.error("--history requires --catalog-only")
        main()
