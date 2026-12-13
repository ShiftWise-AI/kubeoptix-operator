# ShiftWise Operator

ShiftWise AI manages the KubeOptix platform on OpenShift. The Operator deploys
and manages its data collection, analysis, AI, reporting, dashboard, and database
components.

## Installation

The recommended and standard installation method is the OpenShift Console
OperatorHub catalog.

1. Open the OpenShift Console and switch to the **Administrator** perspective.
2. Select **Operators → OperatorHub** (or the available Operators catalog).
3. Search for **ShiftWise Operator**.
4. Select the Operator from the **Community** catalog.
5. Select **Install** and use the default installation options.
6. Wait for the Operator to appear as successfully installed under **Operators → Installed Operators**.

## Alternative: command-line installation

The script registers the project's catalog and creates an automatic OLM
subscription to its `stable` channel. The catalog's `stable` image tracks the
latest published Operator release; OLM selects the channel's current version and
automatically applies subsequent updates. Catalog synchronization can take a
few minutes.

Prerequisites:

- An active OpenShift cluster with the `oc` CLI installed and logged in.
- Permissions to create a CatalogSource and install Operators, and to list
  subscriptions across the cluster.
- The default cluster-wide OperatorGroup in `openshift-operators`.
- `curl` to download the script.

Download and run the script:

```bash
curl -fLO https://raw.githubusercontent.com/ShiftWise-AI/kubeoptix-operator/main/hack/install-catalog.sh
chmod +x install-catalog.sh
./install-catalog.sh
```

The script can be run again without creating duplicate resources. If an existing
ShiftWise subscription uses another catalog or installation configuration, manage
that subscription in the OpenShift Console instead.

## Basic usage

In the console, check **Operators → Installed Operators** for **ShiftWise
Operator**. Create the `shiftwise-ai` project if it does not exist, select it,
and create a **ShiftWise** instance using the default settings. Wait for the
instance to become **Ready**. The components run in the same project.

Only one ShiftWise installation can run in a cluster. Additional instances, or
instances created outside `shiftwise-ai`, report `Error` without installing
components when watched by the Operator. An additional instance is retried and
can start after the existing installation has been fully removed. The default
installation watches all namespaces.
Existing instances outside `shiftwise-ai` must be deleted before creating a new
installation; their existing components are not removed automatically on upgrade.

For a command-line installation, check the subscription with:

```bash
oc get subscriptions -n openshift-operators
```

<<<<<<< HEAD
Maintainers who need to publish a new version to quay.io (requires `podman login quay.io` with push access to the `parraes` org) can build and push before applying the `CatalogSource`:

```bash
./hack/install-catalog.sh --build --version 1.0.8
```

At the end, the script confirms that the `CatalogSource` is **READY** and that the package shows up in the `PackageManifest`:

```bash
oc get catalogsource shiftwise-operator-catalog -n openshift-marketplace
oc get packagemanifest -n openshift-marketplace | grep shiftwise
```

**Screenshot 1 — CatalogSource READY on OpenShift**

![CatalogSource READY](docs/images/01-catalogsource.png)

---

## 2. Install from OperatorHub

1. In the console, open **Operators → OperatorHub**.
2. In the source filter, check **ShiftWise Operator Catalog**.
3. Search for **ShiftWise Operator** and open the tile.
4. Click **Install** and confirm. The suggested namespace is `shiftwise-ai`.

**Screenshot 2 — OperatorHub, searching for ShiftWise Operator**

![OperatorHub](docs/images/02-operatorhub.png)

**Screenshot 3 — Operator install screen**

![Install](docs/images/03-install.png)

---

## 3. Find the installed operator

**Operators → Installed Operators**. In the project selector, use `shiftwise-ai` or **All Projects** and open **ShiftWise Operator**.

**Screenshot 4 — Installed Operators**

![Installed Operators](docs/images/04-installed-operators.png)

---

## 4. Create a ShiftWise instance

On the operator page, confirm the project is **`shiftwise-ai`**. Then: **ShiftWise → Create ShiftWise** tab.

Use **storage** to configure the shared `harvester-app-data` PVC. New claims default to `ReadWriteMany` (RWX). If the cluster's default StorageClass does not support RWX, set `spec.storage.storageClassName` to a class that does.

Existing PVCs are not changed. To migrate an existing `ReadWriteOnce` (RWO) claim, back up the data, stop workloads that write to the volume, and copy the data to a new RWX PVC. Then set `spec.storage.existingClaim` to the new claim name. Changing `spec.storage.accessModes` does not convert a bound claim.

**Screenshot 5 — Create ShiftWise form**

![Create ShiftWise](docs/images/05-create-shiftwise.png)

Wait for the instance to become **Ready**.

**Screenshot 6 — Instance Ready**

![ShiftWise Ready](docs/images/06-shiftwise-ready.png)

Via CLI:
=======
To create the sample instance from a local checkout, apply the sample and check
its status:
>>>>>>> origin/develop

```bash
oc apply -f config/samples/shiftwise.ai_v1alpha1_shiftwise.yaml
oc get shiftwise shiftwise -n shiftwise-ai
oc get route kubeoptix-dashboard -n shiftwise-ai
```

The sample uses the `shiftwise-ai` project, which must exist before applying it.
Open the dashboard using the route once the instance is ready.

Deleting a ShiftWise instance while the Operator is running deletes its
PostgreSQL and Operator-created shared PVCs. Their storage may be permanently
deleted depending on the volume reclaim policy; a claim specified in
`spec.storage.existingClaim` is retained. The Operator may
also delete a namespace it created, including other resources added to it.
Pre-existing namespaces and namespaces containing the Operator, the instance,
another ShiftWise instance, or an existing claim are retained. Cleanup can remain
blocked by API errors, resource finalizers, or ambiguous legacy ownership; check
the Operator logs before retrying.

For contribution guidance, see [CONTRIBUTING.md](CONTRIBUTING.md). The optional
isolated API-server cleanup test requires `KUBEBUILDER_ASSETS` to point to
compatible `kube-apiserver` and `etcd` binaries.

## License

Licensed under the [Apache License 2.0](LICENSE).
