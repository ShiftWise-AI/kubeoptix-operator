#!/usr/bin/env bash
# Register the published ShiftWise Operator OLM catalog.
set -euo pipefail

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }

[[ $# -eq 0 ]] || die "this script takes no arguments"
command -v oc >/dev/null 2>&1 || die "oc is not installed or not in PATH"
oc whoami >/dev/null 2>&1 || die "not logged in to a cluster; run oc login first"
oc get --raw /apis/route.openshift.io/v1 >/dev/null 2>&1 || die "the current cluster is not OpenShift or its API is unavailable"

catalog="shiftwise-operator-catalog"
marketplace="openshift-marketplace"
log "applying the published stable catalog"
oc apply -f - <<EOF || die "failed to apply CatalogSource $marketplace/$catalog"
apiVersion: operators.coreos.com/v1alpha1
kind: CatalogSource
metadata:
  name: $catalog
  namespace: $marketplace
spec:
  sourceType: grpc
  image: quay.io/parraes/shiftwise-operator-catalog:stable
  displayName: ShiftWise Operator Catalog
  publisher: ShiftWise AI
  grpcPodConfig:
    securityContextConfig: restricted
  updateStrategy:
    registryPoll:
      interval: 10m
EOF

log "waiting for the catalog to become ready"
state=""
for ((i = 0; i < 180; i++)); do
  state="$(oc get catalogsource "$catalog" -n "$marketplace" -o 'jsonpath={.status.connectionState.lastObservedState}')" \
    || die "cannot read CatalogSource $marketplace/$catalog"
  [[ "$state" == "READY" ]] && break
  sleep 2
done
[[ "$state" == "READY" ]] || die "catalog did not become ready (last state: ${state:-unknown}); check its pod in $marketplace"

log "catalog is ready; install ShiftWise Operator separately from OperatorHub"
