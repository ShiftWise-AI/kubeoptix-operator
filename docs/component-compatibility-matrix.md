# Component compatibility matrix

## Supported published baseline

This is the compatibility boundary implemented by the Operator. Upgrade only to a complete
recorded set; do not independently replace an image with a `develop` build or an unverified digest.

The Quay tags were resolved again on 2027-01-01 and each resolved to the digest below. The release
tags also resolve to the listed source commits. The inspected images do not contain a complete
build provenance attestation linking the image manifest to that source commit, so signed provenance
remains a promotion gate rather than a completed check.

| Component | Published image | Release source |
| :--- | :--- | :--- |
| Harvester | `quay.io/parraes/kubeoptix-harvester:1.0.13@sha256:f29b5561d296c657d4bd5a90f44e0d57d4ae533380af5a9c228bfd3fa3129c9f` | `v1.0.13` at `76f2068a288301e2eb3cfe885c9872a7cde554c5` |
| Analyzer | `quay.io/parraes/kubeoptix-analyzer:1.0.10@sha256:5faec3b57a03cfe0468b40bdec53db70aa85908eaf4831b40733472667533f88` | `v1.0.10` at `6e54c1834113b0a788c2a63a9717418562bc6e8b` |
| Configurations | `quay.io/parraes/kubeoptix-configurations:1.0.8@sha256:745b67a4f5306024247bea130943519380d01e3c40b3394c36b268f0fb34f5e7` | `v1.0.8` at `f175cab27b6564ebfe8819c784e9dca6d46ce7c7` |
| Core AI | `quay.io/parraes/kubeoptix-core-ai:1.0.11@sha256:3cdb84898f2b7565ee8680a2f451fe629b788446af9744a741b98c4d79a89ed3` | `v1.0.11` at `d00a08bcd84831aa150de34ef35e02fda9824d03` |
| Dashboard | `quay.io/parraes/kubeoptix-dashboard:1.0.11@sha256:79e8402346c7096f0c9f961c3d12730e55090bbecf120eb1b5766a95a1958329` | `v1.0.11` at `f5edd6db2b3848f247dac89e6c36427a17062da7` |
| Reporter | `quay.io/parraes/kubeoptix-reporter:1.0.10@sha256:0197edb98cc55c2492651e55e29550cf34bb74ceb472e9610e85109862c9d23b` | `v1.0.10` at `2d659f2026994f1524f3872bd93668c929ec188b` |

The current six-image set is supported only with the PostgreSQL-backed Configurations contract and
the Operator-generated Services, probes, Secrets, and network policies. Mixed `develop` revisions,
the file-backed Configurations candidate, and independent application upgrades are pending
validation and unsupported.

## Service and data contracts

| Producer or store | Contract | Consumer |
| :--- | :--- | :--- |
| Harvester | `http://harvester-api:8000`, `/health` | Dashboard |
| Analyzer | `http://analyzer-api:8000`, `/health`; shared report data | Dashboard |
| Configurations | `http://configurations-api:8000`; PostgreSQL compatibility store; Secret-backed runtime token | Harvester, Analyzer, Core AI, Reporter, Dashboard |
| Core AI | `http://core-ai-api.<namespace>.svc.cluster.local:8000`, `/health/live`, `/health/ready` | Dashboard |
| Reporter | `http://reporter-api:8000`, `/health`; `/app/data/reports` | Dashboard |
| Dashboard | OpenShift Route through port 8443 to OAuth proxy, then `localhost:8080` | Users authenticated by OpenShift OAuth |
| Shared PVC | Harvester, Analyzer, Configurations, Core AI, and Reporter use the same claim; reports remain on disk | Module file flow |
| PostgreSQL | Port 5432, compatibility credentials from `kubeoptix-db` | Configurations |

Analyzer and Configurations share `kubeoptix-configurations-runtime`. Harvester and Core AI request
system settings through Configurations; Analyzer uses the service root and the Secret-backed runtime
token. Reporter resolves report and version files on the shared claim. Dashboard is the only
application pod allowed to initiate report, Harvester, Analyzer, or Core AI requests.

The Operator installs default-deny ingress for all managed application and database pods. Explicit
policies permit only the consumers above plus OpenShift ingress to Dashboard port 8443. The Reporter
Service has no Route and accepts network traffic only from Dashboard pods. A ClusterIP Service is
not an authentication boundary, and network identity based on pod labels cannot replace application
authorization. Accounts that can create or relabel workloads in the application namespace can
impersonate an allowed source and must therefore remain trusted cluster administrators.

## Validation coverage

`go test ./internal/operands ./internal/controller` verifies:

- all six references contain both an immutable tag and SHA-256 digest;
- generated Services, environment URLs, probes, the shared claim, runtime Secrets, and OAuth
  proxy arguments stay aligned with the contracts;
- the Analyzer rollout completes before Configurations changes;
- network policies select every internal workload, deny unrelated ingress, and limit Reporter to
  Dashboard plus allow only OpenShift ingress to Dashboard;
- generated network policies are idempotent and removed during installation cleanup;
- PostgreSQL, shared-PVC, runtime-Secret, and storage-key state is preserved;
- explicit ReadWriteOnce and ReadWriteMany claim choices are retained without rewriting an
  existing claim.

Live OpenShift validation is a release gate for each new digest and must additionally execute:

1. Start from a clean namespace with the recorded digest set and wait for all seven workloads.
2. Run Harvester collection and assert Configurations settings lookup, Analyzer analysis,
   Core AI appendix/ZIP generation, Reporter report/PDF rendering, and Dashboard authenticated
   proxy/download for the same generated assessment.
3. Repeat through the Dashboard with both a valid and an expired/invalid OpenShift identity.
   Confirm an unauthenticated Route request and a direct Reporter request from a test pod in
   another namespace are denied.
4. Exercise Configurations old and new document metadata where both shapes are supported, and
   verify checksums, current-version selection, report grouping, and downloads.
5. Record readiness, startup, liveness, DNS lookup, Service target ports, and HTTP failures without
   printing credentials, tokens, full CR payloads, or sensitive settings.
6. Repeat with an RWX claim and with an RWO claim. For RWO, require every shared-PVC pod on the
   same node and block the release on a multi-attach or scheduling conflict.
7. Restart every pod, verify data and Secrets remain stable, and rerun the report publication and
   download flow.

## Upgrade and rollback

The Operator persists immutable references in StatefulSet pod templates. Its reconciliation order
is:

1. create network policy and the shared storage/security prerequisites;
2. reconcile Harvester;
3. reconcile Analyzer and wait for its desired revision to become ready;
4. reconcile Configurations only after the Analyzer compatibility gate passes;
5. reconcile Core AI and Reporter;
6. reconcile Dashboard last.

Before an upgrade, back up the PostgreSQL database, PostgreSQL claim and Secret, the shared claim,
and the storage/runtime Secrets. Pre-pull or otherwise verify every target digest, scan its
provenance, and record the exact set before changing the Operator image.

Upgrade only with both old and target application sets available. If Configurations is still at the
old provider contract, Analyzer is deployed first so it can consume the legacy response. Do not
advance until Analyzer is ready. If any later component fails readiness or the report path, stop and
restore the previous Operator image and digest set; do not continue with a partial mixed set.

Rollback is a StatefulSet template rollback performed by the last-known-good Operator image. Roll
back Analyzer and Configurations as a pair. Preserve all PVCs and Secrets and never restore a
database or file store by deleting/recreating the claim. Before resuming writes, rerun readiness,
settings, report publication, render, and download checks.

The file-backed Configurations candidate has a separate data migration boundary. Follow
`configurations-storage-runbook.md`; image rollback alone is not a data rollback after new
file-backed writes.

## Known limits and promotion gates

- RWO is accepted only when the storage stack and scheduler place every shared-PVC consumer on one
  node. The Operator currently has no cross-workload co-location controller; prefer RWX for
  availability and block rollout on multi-attach errors.
- PVC access mode conversion is not performed. An existing claim is preserved as-is.
- `develop` differences documented in the README are not part of the supported compatibility set.
- Live end-to-end status is attached to the validated Operator/component digest set; a new digest
  invalidates that evidence and requires the full validation matrix again.
- Missing signed build provenance, a failed unauthenticated access test, an unavailable probe,
  report loss, or a failed RWO/RWX rehearsal blocks promotion.
