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

### Operator alignment discovery

The following is a **proposal**, not current configuration or permission to upgrade images. It records the investigation for [#128](https://github.com/ShiftWise-AI/kubeoptix-operator/issues/128). The Operator `develop` baseline is [2235a880](https://github.com/ShiftWise-AI/kubeoptix-operator/tree/2235a880dabceea4e818aa2e106cae9a77733aaa); the component images are pinned by tag and digest in [settings.go](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/internal/operands/settings.go). A branch commit or release note alone does not establish that a pinned image includes a change. Verify release-to-image provenance and exercise the complete version combination before rollout.

#### Component contract matrix

Snapshot checked 2027-01-01. The image column refers to the current Operator, not a recommendation. `develop` changes marked Unreleased are not evidence of incompatibility with today's pinned images. No full cross-version integration or image provenance verification was performed; retain the pins until those checks pass.

| Module / `develop` SHA | Operator image | Evidence, impact and proposed action |
| :--- | :--- | :--- |
| Analyzer [904a9861](https://github.com/ShiftWise-AI/kubeoptix-analyzer/commit/904a9861a2862cdd1f3e44acfa367098db2b0db5) | `1.0.10` | [Chart](https://github.com/ShiftWise-AI/kubeoptix-analyzer/blob/904a9861a2862cdd1f3e44acfa367098db2b0db5/helm/kubeoptix-analyzer/values.yaml) uses `analyzer-api:8000`, settings URL and optional `/app/data`; Operator mounts the claim and sets the URL but no probes (chart defaults probes off). [Unreleased notes](https://github.com/ShiftWise-AI/kubeoptix-analyzer/blob/904a9861a2862cdd1f3e44acfa367098db2b0db5/RELEASE_NOTES.md) add document packages/publication, provider-aware settings and 180s timeout. **High:** exercise shared filesystem and publication against the matching Configurations API; coordinate credential contract in [#125](https://github.com/ShiftWise-AI/kubeoptix-operator/issues/125), timeout in [#126](https://github.com/ShiftWise-AI/kubeoptix-operator/issues/126). Report-generation changes alone do not prove an Operator change is needed. |
| Configurations [2074e114](https://github.com/ShiftWise-AI/kubeoptix-configurations/commit/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209) | `1.0.8` | [Unreleased notes](https://github.com/ShiftWise-AI/kubeoptix-configurations/blob/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209/RELEASE_NOTES.md) remove PostgreSQL and explicitly exclude database migration. [Chart](https://github.com/ShiftWise-AI/kubeoptix-configurations/blob/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209/helm/configurations-api/templates/statefulset.yaml) mounts shared PVC and key, while existing Operator does not; port 8000, single replica and `/q/health/*` probes agree. **Critical:** migration and key lifecycle below must precede a compatible released image; do not remove PostgreSQL. Legacy document migration endpoints are not a PostgreSQL import. |
| Core AI [76416ab1](https://github.com/ShiftWise-AI/kubeoptix-core-ai/commit/76416ab129fe117e2f952893f5724d5f76415722) | `1.0.11` | [Chart](https://github.com/ShiftWise-AI/kubeoptix-core-ai/blob/76416ab129fe117e2f952893f5724d5f76415722/helm/kubeoptix-core-ai/values.example.yaml) and Operator agree on settings URL, port 8000, shared paths, resources and `/health/live`/`ready` probes. [Unreleased notes](https://github.com/ShiftWise-AI/kubeoptix-core-ai/blob/76416ab129fe117e2f952893f5724d5f76415722/RELEASE_NOTES.md) describe reports and appendix/ZIP changes. **Medium:** test collection-to-report-to-Dashboard/Reporter flows and storage capacity; report-content changes alone do not establish an Operator change. |
| Dashboard [1d18f155](https://github.com/ShiftWise-AI/kubeoptix-dashboard/commit/1d18f155c4eb9d605c3f5de2a3625d5ae017218d) | `1.0.11` | [Server](https://github.com/ShiftWise-AI/kubeoptix-dashboard/blob/1d18f155c4eb9d605c3f5de2a3625d5ae017218d/server.mjs) listens on 8080 and proxies Harvester, Analyzer, Reporter, Core AI and settings; the Operator supplies all five URLs and `/healthz` probes. Operator's OAuth sidecar listens on 8443, while the [chart](https://github.com/ShiftWise-AI/kubeoptix-dashboard/blob/1d18f155c4eb9d605c3f5de2a3625d5ae017218d/helm/kubeoptix-dashboard/templates/statefulset.yaml) uses a different sidecar port: verify Service/Route wiring rather than copying the port. Snapshot archive handling changed in [#93](https://github.com/ShiftWise-AI/kubeoptix-dashboard/pull/93); no Operator change established. **Medium:** integration-test proxy paths, authentication, report downloads and cross-version APIs. |
| Harvester [d756b777](https://github.com/ShiftWise-AI/kubeoptix-harvester/commit/d756b777099c4addeb3a3570822121dd15d91cfb) | `1.0.12` | [Unreleased notes](https://github.com/ShiftWise-AI/kubeoptix-harvester/blob/d756b777099c4addeb3a3570822121dd15d91cfb/RELEASE_NOTES.md) describe new inventories; [chart](https://github.com/ShiftWise-AI/kubeoptix-harvester/blob/d756b777099c4addeb3a3570822121dd15d91cfb/helm/kubeoptix-harvester/values.example.yaml) uses `/app/data`, `harvester-api:8000` and `/health`, consistent with Operator. Chart adds [SCC/RBAC](https://github.com/ShiftWise-AI/kubeoptix-harvester/blob/d756b777099c4addeb3a3570822121dd15d91cfb/helm/kubeoptix-harvester/templates/clusterrole-security-context.yaml) and [network inventory](https://github.com/ShiftWise-AI/kubeoptix-harvester/blob/d756b777099c4addeb3a3570822121dd15d91cfb/helm/kubeoptix-harvester/templates/clusterrole-network-isolation.yaml) list permissions; Operator grants `cluster-reader` and `list` secrets. **High:** compare effective cluster-reader grants against each new API; add only missing least-privilege permissions and test missing CRDs/denied access. Check Configurations URL/default and anonymization compatibility before upgrading. |
| Reporter [464c06c7](https://github.com/ShiftWise-AI/kubeoptix-reporter/commit/464c06c722be14b0d37916a2e8dbd7e1cf28d23b) | `1.0.10` | [Chart](https://github.com/ShiftWise-AI/kubeoptix-reporter/blob/464c06c722be14b0d37916a2e8dbd7e1cf28d23b/helm/kubeoptix-reporter/values.example.yaml) uses `reporter-api:8000`, `/app/data`, settings URL and `/health`; Operator supplies the same service/data paths but not an explicit settings URL, and uses different resource/probe timing. Verify the application's default and preserve Operator resource defaults, not chart defaults. Local document lookup and API fallback are described in [README](https://github.com/ShiftWise-AI/kubeoptix-reporter/blob/464c06c722be14b0d37916a2e8dbd7e1cf28d23b/README.md); the local read path does not validate authorization. **High:** verify service isolation and authorization across direct and Dashboard access, and package/render compatibility before rollout; no assumption that an internal Service alone enforces isolation. |

Chart build examples use `main`, not these `develop` SHAs; render/build the intended source explicitly during validation. No GitHub Releases were returned for the six modules; tags exist, but neither a tag nor Unreleased notes prove which commit is in the pinned digest. Confirm published image availability, digest provenance and compatibility before promoting any version.

The new [Configurations runtime credential endpoint](https://github.com/ShiftWise-AI/kubeoptix-configurations/blob/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209/README.md) requires an internal token when configured; [Analyzer](https://github.com/ShiftWise-AI/kubeoptix-analyzer/blob/904a9861a2862cdd1f3e44acfa367098db2b0db5/agent/system_settings.py) uses that endpoint and retains a legacy fallback for a 404, not for authorization failures. The Operator does not configure the token today. Agree on protected service-to-service authentication and test both old/new combinations under #125 without placing provider credentials in the CR or pod metadata. Configurations supports provider choices that Analyzer may not execute; verify the exact supported matrix rather than treating settings availability as runtime support.

#### Resource configuration proposal

Today resources are hard-coded, not fields in `ShiftWise`. The compatibility baseline below is per container, not per pod; `—` means **no CPU limit**, not zero or an implicit limit. Kubernetes admission policies such as LimitRange may independently affect the admitted pod. Sources: [operand builders](https://github.com/ShiftWise-AI/kubeoptix-operator/tree/2235a880dabceea4e818aa2e106cae9a77733aaa/internal/operands) and [cpuMem](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/internal/operands/resources.go).

| Container | CPU request | Memory request | CPU limit | Memory limit |
| :--- | :--- | :--- | :--- | :--- |
| Harvester | 500m | 1Gi | 2000m | 4Gi |
| Analyzer | 250m | 512Mi | 1000m | 2Gi |
| Configurations | 100m | 256Mi | — | 768Mi |
| Core AI | 500m | 1Gi | 2000m | 4Gi |
| Dashboard | 50m | 64Mi | 500m | 256Mi |
| Dashboard OAuth proxy | 50m | 64Mi | 200m | 128Mi |
| Reporter | 500m | 1Gi | 2000m | 4Gi |
| PostgreSQL (while retained) | 100m | 256Mi | — | 512Mi |

Propose optional per-container `spec.resources` entries with CPU and memory `requests` and `limits`, including separate OAuth proxy and PostgreSQL entries. For a missing entry or individual quantity, merge with the corresponding baseline above; never infer a CPU limit for Configurations or PostgreSQL. An explicitly supplied value wins. Use Kubernetes quantity parsing and reject malformed or negative quantities and any resolved request greater than its corresponding limit. Define and test how to explicitly remove an existing default limit before exposing that operation; omission alone means baseline. Do not silently clamp or overwrite user input. Validate the **resolved** combination, including a partial override that conflicts with a default.

Populate concrete defaults in the creation experience, including the OLM `alm-examples`/form and sample, while retaining controller-side defaults for old CRs and partially specified objects. Avoid schema defaults that materialize an unwanted CPU limit or unexpectedly change stored CRs. Rebuild StatefulSet pod templates from the resolved CR so a change rolls pods; a direct manual workload edit is currently overwritten by reconciliation, and is not an override. Add CRD schema and validation, generated deepcopy/manifests, CSV descriptors, bundle, examples and documentation together; test upgrades and rollback with old and partially populated CRs. Rollback to an older CRD may prune new fields: preserve/export the CR before downgrade and document restoration rather than promising lossless rollback.

#### Time zone proposal

Keep `spec.timeZone` as the sole source, default `America/Sao_Paulo`; do not introduce a second setting. The [API](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/api/v1alpha1/shiftwise_types.go) requires a nonempty string but does **not** validate that it is an IANA zone. The [CSV](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/config/manifests/bases/shiftwise-operator.clusterserviceversion.yaml) includes a text descriptor and default in `alm-examples`; actual console behavior needs an OpenShift test. The Operator injects `TZ` into all six modules, PostgreSQL and the OAuth proxy; Dashboard also receives it via ConfigMap. [Reconciliation](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/internal/operands/apply.go) updates the StatefulSet template, so a changed value should trigger its normal rollout; verify on a cluster, including single-replica interruption and readiness.

The six `develop` Containerfiles use UBI 10, with [Python](https://github.com/ShiftWise-AI/kubeoptix-analyzer/blob/904a9861a2862cdd1f3e44acfa367098db2b0db5/Containerfile), [Java](https://github.com/ShiftWise-AI/kubeoptix-configurations/blob/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209/Containerfile) or [Node](https://github.com/ShiftWise-AI/kubeoptix-dashboard/blob/1d18f155c4eb9d605c3f5de2a3625d5ae017218d/Containerfile); none explicitly installs `tzdata`. This does not establish whether the base image or runtime bundles it, or whether the pinned images do. PostgreSQL and the OpenShift OAuth proxy are separate images. No runtime or browser test was performed.

Validate against an up-to-date IANA database, not just a regular expression. Propose reconciliation validation with a clear status condition and no workload update on invalid input, avoiding a new admission webhook availability dependency. For an already accepted invalid CR, preserve the last deployed template and report the error until the user corrects it; test creation with no prior workload and upgrades before deciding final semantics. Verify that every pinned and target image has suitable timezone data and that its runtime actually honors `TZ`, including the browser-side Dashboard, PostgreSQL and proxy. Environment injection alone does not prove that reports, Java, Python, JavaScript or database sessions use the requested zone. Test `UTC`, `America/Sao_Paulo`, a DST-observing zone and invalid/unknown names. Store timestamps as unambiguous UTC instants; apply the user's zone for presentation without rewriting historical data. Existing #65 covered injection, not these runtime guarantees.

#### Configurations storage migration proposal

The current [Configurations workload](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/internal/operands/configurations.go) provisions PostgreSQL, passes its Secret and mounts neither the shared claim nor an application encryption key. The [PostgreSQL StatefulSet](https://github.com/ShiftWise-AI/kubeoptix-operator/blob/2235a880dabceea4e818aa2e106cae9a77733aaa/internal/operands/postgres.go) uses its own claim template. The new file-backed implementation must not be substituted for the pinned image without a tested migration; no database or PVC deletion is implied.

1. Inventory all stored settings and credentials, API/schema versions, PVC ownership/reclaim policies and consumers. Establish a maintenance window, stop writers and take consistent, access-controlled backups of PostgreSQL, its credentials, the shared PVC and the encryption Secret/key; test restoration in isolation. Keep keys out of CRs, manifests, status and logs.
2. Before cutover, define a supported exporter/importer or explicit manual migration for **every** persisted setting and credential, with a reversible mapping and verification of counts, nonsecret fields and credential usability without printing credentials. The new service does not automatically migrate PostgreSQL data; block cutover if a complete mapping or a safe verification is unavailable.
3. Provision a durable, restricted Secret/key once, never regenerate it on reconciliation or upgrade, and back it up separately with access control and recovery/rotation procedures. The current develop chart mounts the claim at `/app/data` and the Secret entry `settings-key` at `/run/secrets/kubeoptix/settings-key`; the default data directory is `/app/data/configuration`. See [chart](https://github.com/ShiftWise-AI/kubeoptix-configurations/blob/2074e114eea8b3cb58ff1ae8ee69f2a587a8e209/helm/configurations-api/README.md). Verify the released contract, arbitrary OpenShift UID, directory ownership/mode, filesystem locking and durability, RWX/RWO scheduling and single-writer semantics. A missing or unreadable key or data must fail safely, not initialize over existing data.
4. With writes quiesced, import into a separate target, verify data and both Analyzer/Core AI/Dashboard API flows, then switch the service to the tested image and resume writes. Record the cutover point and monitor readiness and application behavior. Retain the old image, database, PVC and credentials throughout the rollback window.
5. To roll back after writes to the new store, first stop writers and reconcile or export **all post-cutover changes** back to PostgreSQL using a tested reverse migration. If none exists, rollback means restoring a consistent pre-cutover backup with an explicitly accepted loss window; it is not automatically lossless. Verify the restored service and clients before reopening writes. Only consider eventual database decommission after validated backups/restores, compatibility checks, a defined retention period, rollback approval and an explicit separate decision.

#### Follow-up work to create and link to #128

These are proposed issue scopes, **not issues already opened**. Each needs its own owner, release gate and link to #128. Existing [#125](https://github.com/ShiftWise-AI/kubeoptix-operator/issues/125) (providers and secure credentials) and [#126](https://github.com/ShiftWise-AI/kubeoptix-operator/issues/126) (Analyzer timeout) remain the canonical issues for those topics.

1. **Configurations migration and storage (critical).** Scope: migration tooling/runbook, stable key lifecycle, PVC/Secret mounts, readiness and upgrade/rollback while retaining PostgreSQL. Depends on a released file-backed Configurations and an agreed complete migration, coordinated with #125. Acceptance: no loss of settings, documents, versions or credentials during a verified cutover; no secret exposure or key replacement; no automatic deletion of PostgreSQL or PVC. Tests: existing populated and empty installs, inaccessible key, read-only PVC, arbitrary UID, restart, backup/restore and rollback after new writes.
2. **Per-container resources (high).** Scope: API, merge/default/validation and reconciled templates, CRD, OLM creation form, bundle, examples and docs. Independent of image upgrade; include PostgreSQL while present. Acceptance: the table above is unchanged for old CRs, explicit partial values survive reconcile, missing CPU limits stay absent, invalid/resolved request-over-limit values fail clearly, changes roll out. Tests: unit parsing and defaults, every container and sidecar, API validation, reconciler updates, OLM creation and upgrade/downgrade.
3. **IANA timezone validation and rollout (medium).** Scope: single existing field, validation policy, image tzdata/runtime audit and UI/docs. Independent of migration but test both old and target images. Acceptance: documented default, invalid-value behavior and compatibility for old CRs; all pertinent containers and presentation honor the zone without changing stored instants. Tests: omitted/custom/invalid values, DST, all workload templates and pod rollout, actual reports, browser, database and proxy in OpenShift.
4. **Harvester inventory permissions (high).** Scope: compare chart's new API groups to actual OpenShift `cluster-reader`; add only missing least-privilege read access. Depends on a released Harvester and target cluster APIs. Acceptance: new inventories are available where supported, missing CRDs and forbidden access are reported safely, secrets are not collected. Tests: RBAC manifests, authorization checks and collections on supported/unsupported clusters.
5. **Cross-module integration and release gating (high).** Scope: inventory published image digests and version matrix; validate Analyzer publication, Core AI report/appendix, Reporter reads, Dashboard proxy and authentication, settings and storage flows. Depends on released compatible images and the migration issue for file-backed Configurations; coordinate #125/#126. Acceptance: tested upgrade/rollback matrix with no automatic promotion of unreleased code, explicit access controls for direct services, and documented unsupported combinations. Tests: end-to-end report generation/download, authentication and negative direct-service access, old/new API compatibility, probes, service discovery and PVC modes.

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
