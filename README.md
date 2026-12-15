# ShiftWise Operator

> **One-line elevator pitch:** Install and manage the integrated KubeOptix assessment platform on Red Hat OpenShift through a `ShiftWise` custom resource.

[![CI](https://img.shields.io/github/actions/workflow/status/ShiftWise-AI/kubeoptix-operator/publish-quay.yml?branch=main&style=flat-square)](https://github.com/ShiftWise-AI/kubeoptix-operator/actions)
[![Release](https://img.shields.io/github/v/release/ShiftWise-AI/kubeoptix-operator?style=flat-square)](https://github.com/ShiftWise-AI/kubeoptix-operator/releases)
[![License](https://img.shields.io/github/license/ShiftWise-AI/kubeoptix-operator?style=flat-square)](LICENSE)
![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8?style=flat-square&logo=go&logoColor=white)

**Project status:** Active development.

---

## Table of Contents

- [Overview](#overview)
- [Key Features](#key-features)
- [Architecture & Ecosystem Role](#architecture--ecosystem-role)
- [Prerequisites](#prerequisites)
- [Quick Start](#quick-start)
- [Configuration](#configuration)
- [Usage & Examples](#usage--examples)
- [Development & Testing](#development--testing)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

## Overview

ShiftWise Operator manages the KubeOptix platform on OpenShift. It reconciles a `ShiftWise` custom resource and installs the collection, analysis, dashboard, reporting, configuration, and database components into the `shiftwise-ai` project.

The Operator is distributed through the ShiftWise Operator Catalog. The standard installation path is OpenShift OperatorHub; a command-line helper can register the catalog.

## Key Features

- Installs the integrated platform using OpenShift's Operator Lifecycle Manager (OLM).
- Reconciles a `ShiftWise` custom resource and reports readiness.
- Configures shared data storage and a common time zone for application workloads.
- Restricts the deployment to one active ShiftWise installation per cluster.
- Cleans up Operator-managed resources when an instance is removed, subject to ownership and safety checks.

## Architecture & Ecosystem Role

The Operator is the deployment and lifecycle layer for the KubeOptix services. Workloads run in the `shiftwise-ai` project; the Dashboard is exposed through an OpenShift Route, while the other services communicate inside the project.

```mermaid
flowchart LR
    Admin[Cluster administrator] --> OLM[OperatorHub / OLM]
    OLM --> Operator[ShiftWise Operator]
    User[ShiftWise custom resource] --> Operator
    Operator --> Harvester[Harvester]
    Operator --> Analyzer[Analyzer]
    Operator --> CoreAI[Core AI]
    Operator --> Dashboard[Dashboard]
    Operator --> Configurations[Configurations API]
    Operator --> Reporter[Reporter]
    Operator --> Database[(PostgreSQL)]
    Dashboard --> Route[OpenShift Route]
```

### Project Structure

```text
.
├── api/                 # Custom resource API types
├── cmd/                 # Operator entry point
├── config/              # CRDs, RBAC, samples, and OLM configuration
├── internal/            # Reconciliation and platform logic
├── hack/                # Installation, release, and generation helpers
├── bundle/
├── catalog/
├── go.mod
└── Makefile
```

## Prerequisites

- OpenShift 4.x with the default cluster-wide OperatorGroup in `openshift-operators`.
- Cluster permissions to register and read a `CatalogSource` in `openshift-marketplace`, and to install the Operator separately through OperatorHub.
- A default StorageClass supporting the desired PVC access mode, or an explicitly configured storage class.
- For development: Go 1.26 or later, as specified by `go.mod`.
- `oc` and `curl` for command-line catalog installation.

## Quick Start

### Install from OperatorHub

1. Open the OpenShift Console and switch to the **Administrator** perspective.
2. Select **Operators → OperatorHub**.
3. Search for **ShiftWise Operator**, select the entry from **ShiftWise Operator Catalog**, and install with the default options.
4. Wait for it to appear under **Operators → Installed Operators**.
5. Select a project watched by the Operator (for example `openshift-operators`). Open **ShiftWise Operator** under **Installed Operators** and create a **ShiftWise** instance from its provided APIs. The Operator creates the `shiftwise-ai` project for its workloads if necessary.
6. Wait for the instance status to become **Ready**, then open the Dashboard Route.

The catalog must be registered before the Operator is discoverable in OperatorHub. If it is not already available, use the alternative below.

### Register the catalog from the command line

The helper only registers the catalog; it does not install the Operator or create a subscription:

```bash
curl -fLO https://raw.githubusercontent.com/ShiftWise-AI/kubeoptix-operator/main/hack/install-catalog.sh
chmod +x install-catalog.sh
./install-catalog.sh
```

Catalog synchronization can take a few minutes. The helper is safe to rerun and does not change existing subscriptions; those configured for automatic updates may still update when the catalog changes. After it completes, install the Operator separately from OperatorHub.

### Publishing catalogs

The normal Operator release publishes the Operator and bundle images, but does not publish or update the Quay catalog. After that release succeeds, repository maintainers can run these workflows from `main` in GitHub Actions:

The first release in the current series was `1.1.0`; later releases increment its patch number. A previously reserved release keeps its existing version.

1. **Publish catalog to Quay manually**: enter the published version as complete semantic version (for example `1.1.0`). The workflow verifies the bundle against the release tag, preserves the existing catalog history, scans the catalog image, and advances `stable`. The existing `quay-release` environment and Quay credentials are required. The selected version must be newer than the existing stable catalog.
2. **Prepare OpenShift community submission**: enter the same published version. By default, download the artifact, copy its `operators/shiftwise-operator/<version>` directory into an up-to-date fork of [community-operators-prod](https://github.com/redhat-openshift-ecosystem/community-operators-prod), commit with your own [DCO sign-off](https://redhat-openshift-ecosystem.github.io/operator-pipelines/users/contributing-prerequisites/), and open a PR manually. Alternatively, select `open_pull_request` to have the workflow create a signed-off commit on a new fork branch and open the PR. Set repository variables `COMMUNITY_FORK_OWNER`, `COMMUNITY_DCO_NAME`, and `COMMUNITY_DCO_EMAIL` to the authorized fork owner and DCO identity, and configure the `COMMUNITY_PR_TOKEN` secret with permission to push to the fork and open a PR upstream. The identity must belong to someone authorized to certify the DCO for the contribution. The workflow never merges the PR; community CI and review run before publication. It reuses an existing open PR for the version, but refuses to overwrite an existing fork branch without one.

The community artifact targets OpenShift 4.18 through 4.22 and uses the existing community stable channel and scorecard configuration. It includes a `release-config.yaml` for the community pipeline's subsequent catalog update. If the upstream catalog mapping changes, preparation stops for review instead of guessing. Community publication is independent of the private catalog workflow.

If catalog history must be recovered, the private catalog workflow accepts the digest of an older image from the same catalog repository. It merges that image's stable-channel history with the current catalog before publishing.

## Configuration

Use the `ShiftWise` custom resource to configure shared storage and the time zone:

| Field | Default | Description |
| :--- | :--- | :--- |
| `spec.storage` | Operator defaults | PVC configuration for shared application data |
| `spec.storage.accessModes` | Determined from StorageClass annotation, or RWX for CRC hostpath | Explicit access mode for a newly created shared claim |
| `spec.storage.storageClassName` | Cluster default | StorageClass for a newly created PVC |
| `spec.storage.existingClaim` | — | Reuse an existing PVC instead of creating one |
| `spec.timeZone` | `America/Sao_Paulo` | IANA time zone applied to application StatefulSets |

Example:

```yaml
spec:
  timeZone: America/Sao_Paulo
  storage:
    accessModes:
      - ReadWriteMany
```

When `accessModes` is omitted, the Operator selects the named StorageClass, or the most recently created default StorageClass, and reads its `shiftwise.ai/rwx-supported` annotation. An administrator can set it to `true` for RWX or `false` for RWO after verifying the storage backend. If the annotation is absent, the Operator defaults to RWX only for the CRC StorageClass `crc-csi-hostpath-provisioner` with provisioner `kubevirt.io.hostpath-provisioner`. Kubernetes does not expose a reliable per-StorageClass list of supported access modes; for other classes without the annotation, or any class with an invalid annotation, the instance reports an error. Alternatively set `spec.storage.accessModes` explicitly.

RWO permits access from multiple pods only when they run on the same node. On a multi-node cluster, ensure all shared-volume consumers can run on that node or use a genuinely shared RWX backend. An existing PVC is not converted when its access mode changes. To migrate a `ReadWriteOnce` claim, back up the data, stop writers, copy the data to a new `ReadWriteMany` claim, and set `spec.storage.existingClaim` to that claim's name.

## Usage & Examples

Alternatively, create the sample resource from a local checkout. The sample creates the instance in `openshift-operators`; the Operator creates `shiftwise-ai`:

```bash
oc apply -f config/samples/shiftwise.ai_v1alpha1_shiftwise.yaml
oc get shiftwise shiftwise -n openshift-operators
oc get route kubeoptix-dashboard -n shiftwise-ai
```

After installing the Operator, inspect its subscription:

```bash
oc get subscriptions -n openshift-operators
```

The Operator binds the `cluster-reader` role and manages the
`harvester-secrets-reader` ClusterRole and ClusterRoleBinding for the shared
`shiftwisea-ai-user` service account. The latter grants `list` on Secrets in all
namespaces for certificate collection. Listing Secrets exposes their full values
to this service account, which is also used by the reporter. Installations
upgraded from a previous version retain the old namespace-scoped Role and
RoleBinding until the ShiftWise instance is removed.

Only one ShiftWise installation can run in a cluster. The instance can be created
in any namespace watched by the Operator; components run in `shiftwise-ai`.
Additional instances report `Error` without installing components and can be
retried after the existing installation has been fully removed. The default
installation watches all namespaces.

Changing `spec.timeZone` updates the pod templates and triggers a rolling update so workloads receive the new value. The Operator's suggested default time zone is `America/Sao_Paulo`; set another IANA identifier such as `Europe/Lisbon` or `UTC` when appropriate.

> [!WARNING]
> Deleting a `ShiftWise` instance while the Operator is running deletes its PostgreSQL and Operator-created shared PVCs. Depending on the volume reclaim policy, stored data may be permanently deleted. A claim supplied with `spec.storage.existingClaim` is retained. The Operator may also delete a namespace it created, including other resources added to it. Back up required data before deletion.

Pre-existing namespaces and namespaces containing the Operator, the instance, another ShiftWise instance, or an existing claim are retained. Cleanup can remain blocked by API errors, resource finalizers, or ambiguous legacy ownership; inspect the Operator logs before retrying.

## Development & Testing

Run the unit tests:

```bash
go test ./...
```

The Makefile also provides:

```bash
make test
make build
make lint
```

`make test` runs formatting, `go vet`, and `go test ./...`. `make lint` uses `golangci-lint` when installed; otherwise it reports that linting was skipped. The optional isolated API-server cleanup test requires `KUBEBUILDER_ASSETS` to point to compatible `kube-apiserver` and `etcd` binaries.

## Contributing

Contributions are welcome. Read the repository's [CONTRIBUTING.md](CONTRIBUTING.md) before submitting a pull request.

## Security

Review the Operator's RBAC permissions and storage settings before deployment. Do not include cluster credentials or sensitive manifests in public issues. Do not report vulnerabilities through public issues; contact project maintainers through a private channel.

## License

Licensed under the [Apache License 2.0](LICENSE).
