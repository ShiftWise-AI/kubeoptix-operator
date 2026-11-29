#!/usr/bin/env bash
# Install ShiftWise Operator from its published OLM catalog.
set -euo pipefail

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }

[[ $# -eq 0 ]] || die "this script takes no arguments"
command -v oc >/dev/null 2>&1 || die "oc is not installed or not in PATH"
oc whoami >/dev/null 2>&1 || die "not logged in to a cluster; run oc login first"
oc get --raw /apis/route.openshift.io/v1 >/dev/null 2>&1 || die "the current cluster is not OpenShift or its API is unavailable"

catalog="shiftwise-operator-catalog"
marketplace="openshift-marketplace"
namespace="openshift-operators"
package="shiftwise-operator"
subscription="$package"

log "checking for existing ShiftWise subscriptions"
subscriptions="$(oc get subscriptions.operators.coreos.com -A \
  -o 'jsonpath={range .items[*]}{.metadata.namespace}{"|"}{.metadata.name}{"|"}{.spec.name}{"|"}{.spec.channel}{"|"}{.spec.source}{"|"}{.spec.sourceNamespace}{"|"}{.spec.installPlanApproval}{"\n"}{end}')" \
  || die "cannot list Operator subscriptions"
existing=""
while IFS='|' read -r sub_ns sub_name sub_package sub_channel sub_source sub_source_ns sub_approval; do
  [[ -n "$sub_name" ]] || continue
  if [[ "$sub_ns" == "$namespace" && "$sub_name" == "$subscription" && "$sub_package" != "$package" ]]; then
    die "subscription $namespace/$subscription already belongs to another package"
  fi
  [[ "$sub_package" == "$package" ]] || continue
  [[ -z "$existing" ]] || die "multiple ShiftWise subscriptions exist; resolve them before continuing"
  [[ "$sub_ns" == "$namespace" && "$sub_channel" == "stable" && "$sub_source" == "$catalog" && "$sub_source_ns" == "$marketplace" && "$sub_approval" == "Automatic" ]] \
    || die "existing subscription $sub_ns/$sub_name uses different installation settings; manage it in the OpenShift Console"
  existing="$sub_name"
done <<< "$subscriptions"
[[ -z "$existing" ]] || subscription="$existing"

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

if [[ -z "$existing" ]]; then
  log "creating an automatic subscription to the stable channel"
  oc create -f - <<EOF || die "failed to create the ShiftWise subscription"
apiVersion: operators.coreos.com/v1alpha1
kind: Subscription
metadata:
  name: $subscription
  namespace: $namespace
spec:
  channel: stable
  name: $package
  source: $catalog
  sourceNamespace: $marketplace
  installPlanApproval: Automatic
EOF
else
  log "using existing subscription $namespace/$subscription"
fi

log "waiting for the Operator to install"
for ((i = 0; i < 180; i++)); do
  versions="$(oc get subscription "$subscription" -n "$namespace" \
    -o 'jsonpath={.status.currentCSV}{"|"}{.status.installedCSV}')" \
    || die "cannot read subscription $namespace/$subscription"
  IFS='|' read -r current installed <<< "$versions"
  if [[ -n "$current" && "$current" == "$installed" ]]; then
    phase="$(oc get csv "$installed" -n "$namespace" --ignore-not-found \
      -o 'jsonpath={.status.phase}')" || die "cannot read ClusterServiceVersion $installed"
    if [[ "$phase" == "Succeeded" ]]; then
      log "installed $installed; OLM will automatically apply stable-channel updates"
      exit 0
    fi
    [[ "$phase" != "Failed" ]] || die "ClusterServiceVersion $installed failed; run oc describe csv $installed -n $namespace"
  fi
  sleep 2
done
die "installation timed out; run oc describe subscription $subscription -n $namespace"
