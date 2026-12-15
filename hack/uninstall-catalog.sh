#!/usr/bin/env bash
# Remove the ShiftWise Operator (subscription + CSV) and its OLM catalog.
# Pass --purge to also delete ShiftWise custom resources and the CRD (destroys data).
set -euo pipefail

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }

purge=false
case "${1:-}" in
  "") ;;
  --purge) purge=true ;;
  *) die "usage: $0 [--purge]" ;;
esac
[[ $# -le 1 ]] || die "usage: $0 [--purge]"

command -v oc >/dev/null 2>&1 || die "oc is not installed or not in PATH"
oc whoami >/dev/null 2>&1 || die "not logged in to a cluster; run oc login first"

catalog="shiftwise-operator-catalog"
marketplace="openshift-marketplace"
package="shiftwise-operator"
crd="shiftwises.shiftwise.ai"

if $purge; then
  log "deleting ShiftWise custom resources"
  if oc get crd "$crd" >/dev/null 2>&1; then
    oc delete shiftwises.shiftwise.ai --all -A --ignore-not-found --wait=true \
      || die "failed to delete ShiftWise resources"
  fi
fi

log "removing subscriptions and ClusterServiceVersions for $package"
subscriptions="$(oc get subscriptions.operators.coreos.com -A \
  -o 'jsonpath={range .items[*]}{.metadata.namespace}{"|"}{.metadata.name}{"|"}{.spec.name}{"|"}{.status.installedCSV}{"|"}{.status.currentCSV}{"\n"}{end}')" \
  || die "cannot list Operator subscriptions"
while IFS='|' read -r ns name pkg installed current; do
  [[ "$pkg" == "$package" ]] || continue
  oc delete subscription.operators.coreos.com "$name" -n "$ns" --ignore-not-found \
    || die "failed to delete subscription $ns/$name"
  for csv in $installed $current; do
    oc delete csv "$csv" -n "$ns" --ignore-not-found \
      || die "failed to delete ClusterServiceVersion $ns/$csv"
  done
done <<< "$subscriptions"

# Catch CSVs left behind by a subscription that no longer exists.
leftover="$(oc get csv -A -o 'jsonpath={range .items[*]}{.metadata.namespace}{"|"}{.metadata.name}{"\n"}{end}' \
  | grep -E "\|${package}\.v" || true)"
while IFS='|' read -r ns name; do
  [[ -n "$name" ]] || continue
  oc delete csv "$name" -n "$ns" --ignore-not-found || die "failed to delete CSV $ns/$name"
done <<< "$leftover"

log "removing CatalogSource $marketplace/$catalog"
oc delete catalogsource.operators.coreos.com "$catalog" -n "$marketplace" --ignore-not-found \
  || die "failed to delete CatalogSource"

if $purge; then
  log "deleting CRD $crd"
  oc delete crd "$crd" --ignore-not-found || die "failed to delete CRD $crd"
else
  log "CRD and custom resources were kept; use --purge to remove them"
fi

log "done"
