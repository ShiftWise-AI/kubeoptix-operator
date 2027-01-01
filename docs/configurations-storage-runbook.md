# Configurations storage migration runbook

The Operator runs Configurations with digest-pinned file-backed image `1.0.10`. Existing PostgreSQL
StatefulSets, claims, Services, and Secrets are retained for rollback, but PostgreSQL is no longer
part of Configurations readiness or network access. Upgrade from a PostgreSQL-backed release only
after a complete importer, reverse migration or explicitly accepted data-loss window, and all
cutover evidence have been approved.

## Prerequisites

- Verify the target Configurations image is published, digest-pinned, and compatible with the
  installed Operator and the providers contract.
- Inventory every persisted setting, document, draft, version, credential, and database schema
  version. Treat credentials and encryption keys as sensitive at every step.
- Verify the selected shared PVC has sufficient free space, can be mounted read-write by all
  consumers, and supports the scheduling constraints required for ReadWriteOnce storage.
- Verify `kubeoptix-configurations-storage-key` contains a Base64-encoded 32-byte `settings-key`.
  Keep an access-controlled backup of the Secret outside the CR and operator status.
- Complete and verify the application-level export/import before applying the Operator image that
  performs the cutover. The Configurations image does not import PostgreSQL records automatically.
- Rehearse the full restore in an isolated namespace or cluster before the production cutover.

The Operator preserves an existing storage Secret and rejects a missing, malformed, or inaccessible
key instead of replacing it. Configurations readiness fails when the selected claim is not writable.
The Operator does not inject PostgreSQL credentials or wait for the retained database during
reconciliation, and removes Configurations-to-PostgreSQL ingress after cutover.

## Backup and restore rehearsal

1. Suspend Operator reconciliation and stop all Configurations writers. Verify that Dashboard and
   direct API writes are blocked and that no migration, publication, or draft update is in progress.
2. Take a transaction-consistent `pg_dump` plus the PostgreSQL connection Secret. Copy the shared
   PVC and record its claim, StorageClass, access modes, and reclaim policy.
3. Back up `kubeoptix-configurations-storage-key` separately. Never place key material in the dump,
   command output, ticket, log, CR, or Operator status.
4. Restore the database, PVC, and Secrets in isolation. Verify checksums, non-secret values, document
   and version counts, provider credential usability, arbitrary UID access, readiness, restart, and
   RWO/RWX scheduling behavior.
5. Exercise a complete restore-to-production dry run. Do not proceed if any restore or credential
   check fails.

## Import and cutover gate

Cutover is forbidden until the following evidence is recorded:

- a supported exporter/importer maps every legacy record and credential;
- source and target counts, identities, versions, checksums, and metadata match;
- credentials are usable without being printed or copied into test output;
- Analyzer, Core AI, Dashboard, and direct Configurations API flows pass against the target;
- the target reports ready only with a readable key and writable PVC;
- a reverse migration is verified, or the responsible owner explicitly accepts a bounded loss
  window for post-cutover writes.

With those gates satisfied:

1. Keep writers suspended and take the final backup.
2. Import into a separate target directory on the selected PVC.
3. Verify the imported data and capture the cutover timestamp and source revision.
4. Switch only to the approved Configurations `1.0.10` digest already pinned by the Operator. Keep
   PostgreSQL, its PVC, Secret, Service, and backups unchanged.
5. Confirm the Configurations pod reaches Ready with the expected storage mount and key. The
   Service forwards writes only to Ready endpoints.
6. Resume writes only after end-to-end checks pass.

## Rollback

1. Suspend new writes immediately.
2. If a verified reverse migration exists, export all post-cutover changes and restore them to
   PostgreSQL. Otherwise restore the final pre-cutover backup and document the accepted loss window.
3. Restore the last known-good Configurations image and database credentials.
4. Verify database integrity, settings, document versions, credential usability, API clients, and
   readiness before resuming writes.
5. Keep the file-backed PVC, new storage Secret, and rollback evidence until the retention period is
   approved. Database decommissioning requires a separate decision after successful restore tests.

## Failure handling

- Missing or invalid `settings-key`: stop; restore the original Secret from backup. Never generate a
  replacement over existing file-backed data.
- PVC is read-only, full, inaccessible, or not writable by the runtime UID: stop; do not initialize or
  overwrite the target directory.
- Import counts, checksums, identities, or credentials differ: stop and retain the legacy service.
- PostgreSQL, its claim, Service, or Secret is unavailable during rollback validation: do not
  delete or recreate it; recover from the tested backup.
