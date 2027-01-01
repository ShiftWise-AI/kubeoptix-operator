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
- [Provider Settings Rollout](#provider-settings-rollout)
- [Usage & Examples](#usage--examples)
- [Component Contract Investigation](#component-contract-investigation)
- [Configurations Storage Migration Proposal](#configurations-storage-migration-proposal)
- [Resource Configuration Proposal](#resource-configuration-proposal)
- [Time Zone Proposal](#time-zone-proposal)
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

Use the `ShiftWise` custom resource to configure shared storage, the time zone, and the Analyzer LLM timeout:

| Field | Default | Description |
| :--- | :--- | :--- |
| `spec.storage` | Operator defaults | PVC configuration for shared application data |
| `spec.storage.accessModes` | Determined from StorageClass annotation, or RWX for CRC hostpath | Explicit access mode for a newly created shared claim |
| `spec.storage.storageClassName` | Cluster default | StorageClass for a newly created PVC |
| `spec.storage.existingClaim` | — | Reuse an existing PVC instead of creating one |
| `spec.timeZone` | `America/Sao_Paulo` | IANA time zone applied to all application containers |
| `spec.analyzer.llmTimeoutSeconds` | `180` | Timeout in seconds for Analyzer HTTP calls to LLM providers |

Example:

```yaml
spec:
  timeZone: America/Sao_Paulo
  analyzer:
    llmTimeoutSeconds: 300
  storage:
    accessModes:
      - ReadWriteMany
```

When `accessModes` is omitted, the Operator selects the named StorageClass, or the most recently created default StorageClass, and reads its `shiftwise.ai/rwx-supported` annotation. An administrator can set it to `true` for RWX or `false` for RWO after verifying the storage backend. If the annotation is absent, the Operator defaults to RWX only for the CRC StorageClass `crc-csi-hostpath-provisioner` with provisioner `kubevirt.io.hostpath-provisioner`. Kubernetes does not expose a reliable per-StorageClass list of supported access modes; for other classes without the annotation, or any class with an invalid annotation, the instance reports an error. Alternatively set `spec.storage.accessModes` explicitly.

The Operator sets `LLM_TIMEOUT_S` on the Analyzer container. Omitting `spec.analyzer.llmTimeoutSeconds` uses 180 seconds; changing it updates the StatefulSet pod template and rolls out the Analyzer pods with the new value.

RWO permits access from multiple pods only when they run on the same node. On a multi-node cluster, ensure all shared-volume consumers can run on that node or use a genuinely shared RWX backend. An existing PVC is not converted when its access mode changes. To migrate a `ReadWriteOnce` claim, back up the data, stop writers, copy the data to a new `ReadWriteMany` claim, and set `spec.storage.existingClaim` to that claim's name.

## Provider Settings Rollout

Provider credentials remain owned by Configurations and are not fields of the `ShiftWise` custom resource. The Operator injects no provider key, model, base URL, or consent value into workload environment variables, annotations, ConfigMaps, or status. Analyzer receives only the internal Configurations service root and a Secret-backed token for the protected `/system-settings/runtime/llm` contract. Existing token data is preserved on reconciliation and rollout.

The current legacy-compatible pin set is Configurations `1.0.8` plus Analyzer `1.0.10`. Existing installations without provider-aware settings continue to use this pair. A provider-aware rollout requires a published Configurations release newer than `1.0.8` that implements the protected runtime endpoint and a published Analyzer release newer than `1.0.10` that consumes the same contract. Dashboard provider settings additionally require a release newer than the currently pinned `1.0.11`. Release each component by immutable tag-and-digest, and do not pair a credential-masking Configurations image with an Analyzer that still depends on raw credentials in `/system-settings`.

The Analyzer-first reconciliation order preserves the compatibility window: the new Analyzer can fall back to the legacy public settings response while the old Configurations service is running. When the Configurations image changes, the Operator waits until the desired Analyzer image has completed its StatefulSet rollout before replacing Configurations and removing credentials from public responses. Roll back the workload image pair together. The Operator never rewrites provider records, their storage, or the runtime token during ordinary upgrades.

Analyzer provider calls require normal pod DNS and HTTPS egress:

- OpenAI: `api.openai.com` or the administrator-approved OpenAI-compatible host
- Google Gemini: `generativelanguage.googleapis.com`
- Anthropic: `api.anthropic.com`
- xAI/Grok: `api.x.ai`
- Cursor and custom OpenAI-compatible providers: their explicitly configured host

Before enabling external analysis, cluster administrators must allow DNS plus TCP 443 for the applicable hosts through OpenShift `NetworkPolicy`, `EgressFirewall`, proxy, and firewall configuration. A restrictive namespace or pod policy is not overridden by the Operator. Validate DNS and TLS reachability without provider credentials before rollout; during analysis, inspect the Analyzer pod logs for explicit authentication, permission, rate-limit, timeout, TLS, or DNS errors. Do not include credentials in diagnostics or logs.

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

The Harvester runs with its own `kubeoptix-harvester` service account. The
Operator binds OpenShift's `cluster-reader` role to that account, then adds
read-only access through `harvester-inventory-reader` for optional inventory
APIs not guaranteed by `cluster-reader` across OpenShift 4.18 through 4.22:

| API group | Resources | Verbs |
| :--- | :--- | :--- |
| `policy.networking.k8s.io` | `adminnetworkpolicies`, `baselineadminnetworkpolicies` | `list` |
| `k8s.ovn.org` | `egressfirewalls` | `list` |
| `crd.projectcalico.org`, `projectcalico.org` | `networkpolicies`, `globalnetworkpolicies` | `list` |
| `cilium.io` | `ciliumnetworkpolicies`, `ciliumclusterwidenetworkpolicies` | `list` |
| `config.openshift.io` | `networks` | `list` |
| `autoscaling.k8s.io` | `verticalpodautoscalers` | `get`, `list` |
| `monitoring.openshift.io` | `alertingrules`, `alertrelabelconfigs` | `get`, `list` |
| `monitoring.coreos.com` | `alertmanagerconfigs`, `alertmanagers`, `podmonitors`, `probes`, `prometheuses`, `prometheusrules`, `servicemonitors`, `thanosrulers` | `get`, `list` |
| `network.operator.openshift.io` | `operatorpkis` | `get`, `list` |
| `whereabouts.cni.cncf.io` | `overlappingrangeipreservations`, `ippools`, `nodeslicepools` | `get`, `list` |
| `controlplane.operator.openshift.io` | `podnetworkconnectivitychecks` | `get`, `list` |
| `ingress.operator.openshift.io` | `dnsrecords` | `get`, `list` |
| `helm.openshift.io` | `projecthelmchartrepositories` | `get`, `list` |
| `operator.openshift.io` | `ingresscontrollers` | `get`, `list` |
| `ipam.cluster.x-k8s.io` | `ipaddressclaims`, `ipaddresses` | `get`, `list` |
| `k8s.cni.cncf.io` | `ipamclaims` | `get`, `list` |
| `infrastructure.cluster.x-k8s.io` | `metal3remediations`, `metal3remediationtemplates` | `get`, `list` |
| `storage.k8s.io` | `csistoragecapacities` | `get`, `list` |
| `operators.coreos.com` | `operatorconditions` | `get`, `list` |

OpenShift `cluster-reader` already supplies the SCC, RBAC, namespace,
ServiceAccount, and standard or OpenShift-native egress network reads used by
the Harvester, so the Operator does not duplicate those grants. Missing CRDs are
reported by the Harvester as unavailable and do not prevent the remaining
inventories from being collected. A denied API is reported as not authorized.

Certificate metadata collection additionally requires `list` on Secrets in all
namespaces through `harvester-secrets-reader`. Kubernetes Secret responses
include data, so this permission remains isolated from the Reporter service
account; the published Harvester retains only derived X.509 metadata and never
persists or logs Secret values, keys, or Secret manifests.

Only one ShiftWise installation can run in a cluster. The instance can be created
in any namespace watched by the Operator; components run in `shiftwise-ai`.
Additional instances report `Error` without installing components and can be
retried after the existing installation has been fully removed. The default
installation watches all namespaces.

Changing `spec.timeZone` updates the pod templates and triggers a rolling update so workloads receive the new value. The Operator validates the resolved name against its embedded IANA database, independently of the host image. The suggested default is `America/Sao_Paulo`; set another IANA identifier such as `Europe/Lisbon` or `UTC` when appropriate. Invalid names set `status.phase` to `Error` and the `InvalidTimeZone` condition without replacing the last valid workload templates. Existing CRs that omit the field continue to use the default.

`spec.resources` can override CPU and memory requests or limits for each managed container. Omitted fields retain the compatibility defaults; partial overrides do not replace other values. For example, this removes the default Dashboard CPU limit while retaining every other default:

```yaml
spec:
  resources:
    dashboard:
      limits:
        cpu: ""
```

An explicitly empty `limits.cpu` or `limits.memory` removes that default limit. Empty requests are invalid. Invalid quantities, non-positive quantities, or effective requests greater than their limits leave the last applied workloads unchanged and set the `ShiftWise` status to `Error` until corrected.

> [!WARNING]
> Deleting a `ShiftWise` instance while the Operator is running deletes its PostgreSQL and Operator-created shared PVCs. Depending on the volume reclaim policy, stored data may be permanently deleted. A claim supplied with `spec.storage.existingClaim` is retained. The Operator may also delete a namespace it created, including other resources added to it. Back up required data before deletion.

Pre-existing namespaces and namespaces containing the Operator, the instance, another ShiftWise instance, or an existing claim are retained. Cleanup can remain blocked by API errors, resource finalizers, or ambiguous legacy ownership; inspect the Operator logs before retrying.

## Component Contract Investigation

This section records discovery for issue #128. It does not promote `develop` images: the Operator remains pinned to its reviewed tag-and-digest references until a published image and its cross-module contract pass validation.

### Reviewed revisions

| Repository | Reviewed `develop` revision |
| :--- | :--- |
| Operator | [`2235a880dabceea4e818aa2e106cae9a77733aaa`](https://github.com/ShiftWise-AI/kubeoptix-operator/tree/2235a880dabceea4e818aa2e106cae9a77733aaa) |
| Analyzer | [`904a9861a2862cdd1f3e44acfa367098db2b0db5`](https://github.com/ShiftWise-AI/kubeoptix-analyzer/tree/904a9861a2862cdd1f3e44acfa367098db2b0db5) |
| Configurations | [`2074e114eea8b3cb58ff1ae8ee69f2a587a8e209`](https://github.com/ShiftWise-AI/kubeoptix-configurations/tree/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209) |
| Core AI | [`76416ab129fe117e2f952893f5724d5f76415722`](https://github.com/ShiftWise-AI/kubeoptix-core-ai/tree/76416ab129fe117e2f952893f5724d5f76415722) |
| Dashboard | [`1d18f155c4eb9d605c3f5de2a3625d5ae017218d`](https://github.com/ShiftWise-AI/kubeoptix-dashboard/tree/1d18f155c4eb9d605c3f5de2a3625d5ae017218d) |
| Harvester | [`d756b777099c4addeb3a3570822121dd15d91cfb`](https://github.com/ShiftWise-AI/kubeoptix-harvester/tree/d756b777099c4addeb3a3570822121dd15d91cfb) |
| Reporter | [`464c06c722be14b0d37916a2e8dbd7e1cf28d23b`](https://github.com/ShiftWise-AI/kubeoptix-reporter/tree/464c06c722be14b0d37916a2e8dbd7e1cf28d23b) |

None of the reviewed `develop` revisions is contained in the corresponding release tag used by the Operator. Image promotion must therefore verify published digests and compatibility rather than copy the untagged `develop` state.

### Pinned images and contract matrix

| Module | Operator image | `develop` evidence and difference | Current Operator impact | Priority and action |
| :--- | :--- | :--- | :--- | :--- |
| Harvester | `quay.io/parraes/kubeoptix-harvester:1.0.13@sha256:f29b5561d296c657d4bd5a90f44e0d57d4ae533380af5a9c228bfd3fa3129c9f` | The [published release](https://github.com/ShiftWise-AI/kubeoptix-harvester/tree/v1.0.13) adds SCC/RBAC, network-isolation, autoscaling, capacity, and certificate inventories with explicit unavailable and unauthorized states. The reviewed [deployment candidate](https://github.com/ShiftWise-AI/kubeoptix-harvester/blob/d756b777099c4addeb3a3570822121dd15d91cfb/helm/kubeoptix-harvester/templates/statefulset.yaml) additionally declares Configurations lookup and bounded settings timeout. | The Operator grants the published inventory requirements with a Harvester-only service account and list-only supplemental roles. Cross-module endpoint and optional-CRD integration remain subject to end-to-end validation. | High: #134 for image, endpoint, optional-CRD, and end-to-end compatibility. |
| Analyzer | `quay.io/parraes/kubeoptix-analyzer:1.0.10@sha256:5faec3b57a03cfe0468b40bdec53db70aa85908eaf4831b40733472667533f88` | The [chart](https://github.com/ShiftWise-AI/kubeoptix-analyzer/blob/904a9861a2862cdd1f3e44acfa367098db2b0db5/helm/kubeoptix-analyzer/templates/statefulset.yaml) retains the shared PVC and `SYSTEM_SETTINGS_URL`. Candidate code publishes deterministic report, appendix, and asset manifests to Configurations and changes the default LLM timeout to 180 seconds while preserving an environment override. | The URL and `/app/data` mount remain compatible. Publication requires the new Configurations storage contract and its versioned document APIs; it cannot be validated by changing the Analyzer image alone. | High: #134 for publication and cross-version flow. |
| Configurations | `quay.io/parraes/kubeoptix-configurations:1.0.8@sha256:745b67a4f5306024247bea130943519380d01e3c40b3394c36b268f0fb34f5e7` | The candidate [runtime contract](https://github.com/ShiftWise-AI/kubeoptix-configurations/blob/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209/helm/configurations-api/templates/statefulset.yaml) replaces PostgreSQL with `/app/data/configuration` on the shared claim and `/run/secrets/kubeoptix/settings-key` from a separate Secret. Existing database data is not imported automatically. | A direct image update is unsafe: the Operator currently provides only PostgreSQL environment variables and neither required mount. PostgreSQL, its Secret, and its PVC must remain. | Critical: #130 owns the published-image cutover, migration, key backup, verification, rollback, storage scheduling, and retention. #125 owns provider and credential contract coordination. |
| Core AI | `quay.io/parraes/kubeoptix-core-ai:1.0.11@sha256:3cdb84898f2b7565ee8680a2f451fe629b788446af9744a741b98c4d79a89ed3` | The candidate [workload](https://github.com/ShiftWise-AI/kubeoptix-core-ai/blob/76416ab129fe117e2f952893f5724d5f76415722/helm/kubeoptix-core-ai/templates/statefulset.yaml) keeps port 8000, the shared `/app/data` claim, health endpoints, and the existing settings URL. Report generation adds appendix and ZIP packaging and consumes expanded Harvester inventories. | No required Operator deployment change is evident for the pinned image or the reviewed candidate paths and environment names. Richer reports can still require corresponding Analyzer/Dashboard/Reporter versions and storage space. | Medium: validate as one published compatibility set in #134; do not expose report-format assumptions as an image-only update. |
| Dashboard | `quay.io/parraes/kubeoptix-dashboard:1.0.11@sha256:79e8402346c7096f0c9f961c3d12730e55090bbecf120eb1b5766a95a1958329` | The [production server](https://github.com/ShiftWise-AI/kubeoptix-dashboard/blob/1d18f155c4eb9d605c3f5de2a3625d5ae017218d/server.mjs) keeps port 8080, `/healthz`, and the five internal service URLs. Candidate code adds provider UI, document versions, report grouping, per-namespace collection status, server-side identity sessions, and uses `SESSION_SECRET` for stable signing. | Current URLs and proxy shape remain compatible. The Operator creates a stable OAuth Secret but does not inject its `session_secret` into `SESSION_SECRET`; a candidate rollout therefore gets a new random application-session key after each pod restart. Browser time zone presentation is not controlled by the process `TZ` value. | High: #134 for session-secret wiring, API compatibility, authentication, and report/download flow; #133 for time zone presentation. |
| Reporter | `quay.io/parraes/kubeoptix-reporter:1.0.10@sha256:0197edb98cc55c2492651e55e29550cf34bb74ceb472e9610e85109862c9d23b` | The candidate [workload](https://github.com/ShiftWise-AI/kubeoptix-reporter/blob/464c06c722be14b0d37916a2e8dbd7e1cf28d23b/helm/kubeoptix-reporter/templates/statefulset.yaml) reads reports from `/app/data/reports`, resolves version metadata from `/app/data/configuration/documents.json`, and otherwise uses `http://configurations-api:8000`. | The Operator already mounts the shared claim. Both `CONFIGURATIONS_API_URL` and `KUBEOPTIX_CONFIG_DIR` match code defaults, so no environment addition is currently required. The ClusterIP Service remains directly reachable inside the cluster and does not itself enforce authorization. | High: #134 must verify protected report/PDF downloads through Dashboard, deny direct unauthorized Reporter access, and validate old/new Configurations metadata contracts. |

Additional conclusions:

- Service names, cluster-internal URLs, target ports, and single-replica requirements remain aligned for the reviewed revisions.
- The published tag-and-digest baseline, source-release commits, network boundaries, rollout and rollback order, and live validation gates are recorded in the [component compatibility matrix](docs/component-compatibility-matrix.md).
- An internal `Service` is not an authorization boundary. The Operator now installs default-deny ingress with explicit application-to-application peers and OpenShift ingress to Dashboard; Reporter is reachable only from Dashboard pods. Integration tests must still verify denial in the target CNI implementation.
- Shared-PVC consumers must be tested with both RWO and RWX. RWO is safe only when all writers are scheduled to the same node; the Operator does not currently add co-location constraints for Configurations or the other consumers.
- #125 remains the owner for provider and credential evolution. #126 remains the owner for Analyzer timeout configuration. #134 validates the published matrix and must not duplicate either issue.

### Executable work

The investigation is split into independently deliverable issues:

| Work | Issue |
| :--- | :--- |
| Configurations file-storage cutover, migration, key lifecycle, backup, and rollback | #130 |
| Configurable per-container resources and validation | #131 |
| IANA time zone validation and effective presentation | #133 |
| Published image matrix and cross-module rollout/end-to-end validation | #134 |

## Configurations Storage Migration Proposal

The reviewed Configurations candidate has two required inputs absent from the current Operator workload:

1. A writable shared PVC mounted at `/app/data`, producing `/app/data/configuration`.
2. A stable encryption key Secret mounted read-only at `/run/secrets/kubeoptix/settings-key`.

The key protects stored provider credentials. Losing or replacing it makes existing encrypted settings unreadable. `LegacyDocumentMigration` in the candidate only reorganizes legacy file-backed records; it is not a PostgreSQL importer. Therefore, changing the image does not migrate the current database.

The safe migration gate is:

1. Inventory the currently published Configurations schema and every data category: settings, active/legacy provider credentials, documents, versions, report/appendix/assets, checksums, actor metadata, and deletion state. Reject migration if the inventory cannot account for every record.
2. Back up and test-restore PostgreSQL, its PVC, the Operator-created database Secret, the shared PVC, and the future encryption-key Secret. Record count manifests and SHA-256 checksums without placing credentials or full sensitive objects in logs, CRs, status, or issue comments.
3. Export through a purpose-built, authenticated migration tool backed by the old published API/database schema. The export must be deterministic and include an import plan; a raw `pg_dump` is necessary for rollback but is not the application-level migration artifact.
4. Build a staging claim from the backed-up shared data or a writable clone. Provision the key once. Start the candidate image with the key and staging claim, then import and verify counts, identities, current-version pointers, component order, media types, byte sizes, checksums, settings, and credential round trips.
5. Quiesce all writers in a maintenance window. Take a final database/PVC/Secret backup, export the write delta, and complete the import. Block cutover unless application-level verification, readiness, and representative reads/downloads succeed.
6. Replace only the Configurations workload contract while retaining PostgreSQL, its Service, PVC, and Secret. Test Analyzer publication, Harvester settings lookup, Reporter version resolution, and Dashboard edit/download flows against the candidate.
7. Keep a defined rollback window. Before any writes occur on the new store, rollback can restore the old workload and unchanged claim. After new writes occur, restore requires either a verified reverse migration or restoring the final old backups with an explicitly accepted data-loss window. Never overlap old-database and file-backed writers.
8. Retain the database, PVC, and Secret through a separate approval and restoration test. Any later cleanup must be a new decision; it must not be inferred from a successful forward migration.

Failure behavior must be fail-closed:

- Missing, unreadable, or malformed key: do not generate a replacement and do not overwrite existing encrypted settings.
- Unmounted, absent, or non-writable storage: keep the workload unready and preserve all data.
- RWO scheduling conflict, UID/group permission failure, checksum mismatch, incomplete import, or failed rollback rehearsal: block cutover.
- Reconciliation, restart, and image rollback: never regenerate or rotate the key implicitly.

The execution and OpenShift tests, including arbitrary UID, RWO/RWX, backup/restore, key rotation, restart, upgrade, and rollback after new writes, belong to #130.

## Resource Configuration

Preserve the currently reconciled resource values as compatibility defaults. The values are request CPU / request memory -> limit CPU / limit memory:

| Container | Operator default |
| :--- | :--- |
| Harvester | `500m` / `1Gi` -> `2000m` / `4Gi` |
| Analyzer | `250m` / `512Mi` -> `1000m` / `2Gi` |
| Configurations | `100m` / `256Mi` -> no CPU limit / `768Mi` |
| Core AI | `500m` / `1Gi` -> `2000m` / `4Gi` |
| Dashboard | `50m` / `64Mi` -> `500m` / `256Mi` |
| OAuth proxy | `50m` / `64Mi` -> `200m` / `128Mi` |
| Reporter | `500m` / `1Gi` -> `2000m` / `4Gi` |
| PostgreSQL | `100m` / `256Mi` -> no CPU limit / `512Mi` |

The optional `spec.resources` object is keyed by `harvester`, `analyzer`, `configurations`, `coreAI`, `dashboard`, `oauthProxy`, `reporter`, and `postgres`. Each entry represents CPU and memory `requests` and `limits`. Omission resolves to the compatibility table at reconciliation time without writing the defaults into the CR, and a supplied value overrides only that dimension.

An explicitly empty limit removes a default limit. Use `limits.cpu: ""` or `limits.memory: ""` for removal; an omitted limit retains the default, while an empty request is rejected. The sample and OLM creation form show concrete compatibility defaults for discoverability, except that Configurations and PostgreSQL CPU limits remain absent. The Operator never materializes resolved defaults into stored CR fields.

Validation and reconciliation requirements:

- Parse quantities with Kubernetes `resource.ParseQuantity`; reject negative values, invalid formats, unsupported dimensions, and non-finite/zero-sized quantities where inappropriate.
- Resolve a container's effective defaults plus overrides, then reject `requests > limits` for the same resource and report the field path in the condition/message.
- Preserve absence of the Configurations and PostgreSQL CPU limits. Do not silently create a limit.
- Reconcile only valid complete effective values. On invalid input, retain the last applied workload and report a clear condition.
- A change to any effective value must update the pod template and trigger rollout; a no-op or invalid value must not.
- Do not replace partial explicit overrides during later reconciliations, and preserve overrides through Operator upgrades.
- The OLM creation form should prefill the compatibility table for discoverability without requiring old CRs to contain the new fields. Downgrade behavior and CRD field preservation must be documented.

Changing an effective resource value changes the StatefulSet pod template and causes a rollout. Rewriting an equivalent or omitted value is a no-op for the pod template. Cluster admission policies can still reject stricter or unsupported combinations at reconciliation time; correct the CR or policy and retry while the previous template remains available.

When upgrading, existing CRs without `spec.resources` continue using the compatibility defaults. User-authored overrides remain in the CR and are resolved on every reconciliation; they are not copied into Operator-managed objects. Do not downgrade the CRD to a version that does not declare these fields: an API write against the older structural schema can prune them, and an older Operator will ignore them. Back up the CRs, retain the newer CRD, and upgrade the Operator before changing resource settings when rollback is required.

## Time Zones

`spec.timeZone` is the only user-configurable time zone source. Omission resolves to `America/Sao_Paulo` for existing and new CRs. Reconciliation validates the resolved value with the Go IANA database embedded by the Operator. Explicit empty values remain rejected by the CRD, while invalid legacy values that predate this validation are reported through `status.phase: Error` and the `InvalidTimeZone` condition. No managed workload is updated until the value is valid again.

The same value is propagated as `TZ` to Harvester, Analyzer, Configurations, Core AI, Dashboard, Reporter, PostgreSQL, and the OAuth proxy. It is also present in the Dashboard ConfigMap. The direct pod-template environment values cause affected StatefulSets to roll out when the time zone changes.

Historical timestamps remain absolute instants and are never converted or rewritten in persistent data. Time zone selection controls runtime interpretation and presentation only. Locale and time zone are independent: Dashboard presentation must use the configured IANA name as the `Intl.DateTimeFormat` `timeZone` while preserving the original instant.

The six pinned Quay application digests and their current `latest` tags were runtime-checked for `UTC`, `America/Sao_Paulo`, and the July daylight-saving offset in `Europe/Lisbon`. Their Python, Java, Node.js, and system `date` checks all resolved `+0000`, `-0300`, and `+0100`, respectively; each `latest` tag resolved to its pinned digest. The PostgreSQL and OAuth proxy images produced the same offsets in OpenShift.

IANA validation does not prove that a newly published container image contains compatible `tzdata`. The published Dashboard bundle uses `Intl.DateTimeFormat` without an explicit `timeZone` option, so its browser presentation still follows the client's zone rather than `spec.timeZone`. A future Dashboard release must expose this non-secret value to the client and pass it to `Intl.DateTimeFormat`; rollout, readiness, report, download, database timestamp, proxy-log, and browser-display verification must be repeated for any distinct candidate digest.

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
