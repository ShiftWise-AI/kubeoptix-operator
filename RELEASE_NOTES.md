# Release Notes

## Unreleased

### Added

- Added a verified component compatibility baseline with immutable tags and
  digests, source release commits, service and storage contracts, live
  OpenShift validation gates, and upgrade and rollback procedures.
- Added default-deny ingress NetworkPolicies with explicit application peers,
  OpenShift Route ingress, and Dashboard-only access to Reporter.
- Added contract tests for pinned images, service discovery, probes, shared
  storage, OAuth proxy authentication, NetworkPolicy restrictions, and
  idempotent policy reconciliation.
- Added a traceable component contract matrix for the six KubeOptix modules,
  including reviewed `develop` revisions, pinned images, compatibility gaps,
  priorities, and executable follow-up issues.
- Added optional per-container CPU and memory requests and limits for Harvester,
  Analyzer, Configurations, Core AI, Dashboard, OAuth proxy, Reporter, and
  PostgreSQL.
- Added a proposal for safe Configurations storage migration.
- Added the Configurations storage mount and a separately managed 32-byte
  encryption key Secret, with fail-closed validation that preserves existing
  keys and refuses replacement when file-backed data may already exist.
- Added a Configurations storage migration runbook covering backups, restore
  verification, writes suspension, import gates, cutover, rollback, and known
  data-loss limitations.
- Added provider-aware runtime settings rollout support without exposing provider
  credentials in the custom resource, workloads, ConfigMaps, or status.
- Added a stable Secret-backed internal runtime token shared by Configurations
  and Analyzer for protected provider credential retrieval.
- Added a dedicated Harvester service account and least-privilege inventory
  ClusterRole for optional OpenShift, networking, monitoring, autoscaling, and
  storage APIs.
- Added positive and negative authorization tests for generated Harvester RBAC.
- Added embedded IANA time zone validation with clear `InvalidTimeZone` status
  conditions, preservation of the last valid workload templates, and embedded
  daylight-saving rules.

### Changed

- Added Analyzer startup, readiness, and liveness probes for the published
  `/health` endpoint.
- Reordered image reconciliation so Analyzer reaches the compatible provider
  settings contract before Configurations is updated.
- Wait for the desired Analyzer StatefulSet revision before rolling out a
  provider-aware Configurations image.
- Added rollout-aware readiness checks for StatefulSet generation and revisions.
- Applied partial resource overrides on top of compatibility defaults and
  supported explicit removal of default limits with empty limit values.
- Reject invalid, non-positive, or inconsistent resource quantities before
  updating workloads, preserving the last applied pod templates and reporting
  the invalid field in status conditions.
- Validated the resolved `spec.timeZone` before reconciliation. Invalid names
  preserve existing workloads; valid updates roll every affected container,
  PostgreSQL, and OAuth proxy.
- Documented compatible component versions and administrator-managed DNS and
  HTTPS egress requirements for supported AI providers.
- Added resource defaults to OLM creation examples and documented upgrade and
  downgrade field-preservation risks.
- Updated the published Harvester image to `1.0.13` with its immutable digest.
- Isolated Harvester inventory and Secret-list permissions from the Reporter
  service account while retaining OpenShift `cluster-reader` access.
- Documented the Harvester permissions, optional API behavior, and Secret
  handling requirements for OpenShift 4.18 through 4.22.
- Documented runtime timezone results for all published application images,
  PostgreSQL, and the OAuth proxy, including DST behavior and digest checks.
- Documented that the published Dashboard still requires an explicit browser
  `timeZone` option before `spec.timeZone` controls browser presentation.
- Preserved PostgreSQL, the shared and PostgreSQL PVCs, runtime Secrets, and the
  application namespace during ShiftWise cleanup.
- Cut over Configurations to digest-pinned file-backed image `1.0.10`, removed
  PostgreSQL credentials and network access from its workload, and excluded the
  retained legacy database from application readiness.
- Added a verified cutover runbook for migration, restart, RWO/RWX, arbitrary
  UID, rollback, and PostgreSQL retention gates.
