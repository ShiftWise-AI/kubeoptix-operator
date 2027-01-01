# Release Notes

## Unreleased

### Added

- Added a traceable component contract matrix for the six KubeOptix modules,
  including reviewed `develop` revisions, pinned images, compatibility gaps,
  priorities, and executable follow-up issues.
- Added proposals for safe Configurations storage migration, configurable
  per-container compute resources, and IANA time zone validation and rollout.
- Added provider-aware runtime settings rollout support without exposing provider
  credentials in the custom resource, workloads, ConfigMaps, or status.
- Added a stable Secret-backed internal runtime token shared by Configurations
  and Analyzer for protected provider credential retrieval.

### Changed

- Reordered image reconciliation so Analyzer reaches the compatible provider
  settings contract before Configurations is updated.
- Wait for the desired Analyzer StatefulSet revision before rolling out a
  provider-aware Configurations image.
- Added rollout-aware readiness checks for StatefulSet generation and revisions.
- Documented compatible component versions and administrator-managed DNS and
  HTTPS egress requirements for supported AI providers.
