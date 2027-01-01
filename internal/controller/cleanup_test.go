package controller

import (
	"context"
	"errors"
	"testing"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func cleanupScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := shiftwisev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func legacyMeta(name, namespace string) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name: name, Namespace: namespace, UID: types.UID(name + "-uid"),
		Labels: map[string]string{
			"app.kubernetes.io/managed-by": constants.ManagedBy,
			"app.kubernetes.io/part-of":    constants.AppName,
		},
	}
}

func deletingInstance(namespace string) *shiftwisev1alpha1.ShiftWise {
	now := metav1.Now()
	return &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "shiftwise", Namespace: namespace, UID: "instance-uid",
		Finalizers: []string{constants.Finalizer}, DeletionTimestamp: &now,
	}}
}

func reconcileUntilDeleted(t *testing.T, r *ShiftWiseReconciler, instance *shiftwisev1alpha1.ShiftWise) {
	t.Helper()
	ctx := context.Background()
	key := client.ObjectKeyFromObject(instance)
	for i := 0; i < 10; i++ {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatalf("reconcile %d: %v", i, err)
		}
		if err := r.Get(ctx, key, &shiftwisev1alpha1.ShiftWise{}); apierrors.IsNotFound(err) {
			return
		} else if err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("instance still exists after cleanup")
}

func TestCleanupPreservesDataAndRemovesRuntimeResources(t *testing.T) {
	t.Setenv("POD_NAMESPACE", "operator")
	ctx := context.Background()
	scheme := cleanupScheme(t)
	instance := deletingInstance("operator")
	ns := constants.DefaultNamespace
	postgres := &appsv1.StatefulSet{ObjectMeta: legacyMeta(constants.PostgresName, ns)}
	service := &corev1.Service{ObjectMeta: legacyMeta(constants.DashboardService, ns)}
	claim := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{
		Name: "data-" + constants.PostgresName + "-0", Namespace: ns, UID: "postgres-pvc",
		Labels: map[string]string{"app.kubernetes.io/name": constants.PostgresName, "app.kubernetes.io/instance": constants.PostgresName},
	}}
	tls := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{
		Name: constants.DashboardTLSSecret, Namespace: ns, UID: "tls",
		Annotations: map[string]string{"service.beta.openshift.io/originating-service-uid": string(service.UID)},
	}}
	route := &unstructured.Unstructured{}
	route.SetGroupVersionKind(schema.GroupVersionKind{Group: "route.openshift.io", Version: "v1", Kind: "Route"})
	route.SetName(constants.DashboardRoute)
	route.SetNamespace(ns)
	route.SetUID("route")
	route.SetLabels(legacyMeta("", "").Labels)
	objects := []client.Object{
		instance, &corev1.Namespace{ObjectMeta: legacyMeta(ns, "")}, postgres, service, claim, tls, route,
		&appsv1.StatefulSet{ObjectMeta: legacyMeta(constants.HarvesterName, ns)},
		&corev1.PersistentVolumeClaim{ObjectMeta: legacyMeta(constants.DataClaimName, ns)},
		&corev1.ConfigMap{ObjectMeta: legacyMeta(constants.DashboardConfigMap, ns)},
		&networkingv1.NetworkPolicy{ObjectMeta: legacyMeta("kubeoptix-deny-ingress", ns)},
		&corev1.Secret{ObjectMeta: legacyMeta(constants.PostgresSecretName, ns)},
		&corev1.ServiceAccount{ObjectMeta: legacyMeta(constants.SharedServiceAccount, ns)},
		&corev1.ServiceAccount{ObjectMeta: legacyMeta(constants.HarvesterServiceAccount, ns)},
		&rbacv1.ClusterRoleBinding{ObjectMeta: legacyMeta(constants.HarvesterName+"-cluster-reader", "")},
		&rbacv1.ClusterRole{ObjectMeta: legacyMeta(constants.HarvesterInventoryRole, "")},
		&rbacv1.ClusterRoleBinding{ObjectMeta: legacyMeta(constants.HarvesterInventoryRole, "")},
		&rbacv1.ClusterRole{ObjectMeta: legacyMeta(constants.HarvesterSecretsRole, "")},
		&rbacv1.ClusterRoleBinding{ObjectMeta: legacyMeta(constants.HarvesterSecretsRole, "")},
		&rbacv1.Role{ObjectMeta: legacyMeta(constants.HarvesterSecretsRole, ns)},
		&rbacv1.RoleBinding{ObjectMeta: legacyMeta(constants.HarvesterSecretsRole, ns)},
		&admissionv1.ValidatingAdmissionPolicy{ObjectMeta: legacyMeta(constants.AnalyzerName+"-max-replicas", "")},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	reconcileUntilDeleted(t, r, instance)
	for _, obj := range objects[1:] {
		copy := obj.DeepCopyObject().(client.Object)
		err := c.Get(ctx, client.ObjectKeyFromObject(obj), copy)
		_, isNamespace := obj.(*corev1.Namespace)
		_, isClaim := obj.(*corev1.PersistentVolumeClaim)
		_, isSecret := obj.(*corev1.Secret)
		preserved := isNamespace || isClaim || isSecret
		if preserved {
			if err != nil {
				t.Errorf("preserved %T %s: %v", obj, client.ObjectKeyFromObject(obj), err)
			}
		} else if !apierrors.IsNotFound(err) {
			t.Errorf("%T %s not removed: %v", obj, client.ObjectKeyFromObject(obj), err)
		}
	}
}

func TestCleanupPreservesExternalResourcesAndNamespace(t *testing.T) {
	t.Setenv("POD_NAMESPACE", "operator")
	scheme := cleanupScheme(t)
	instance := deletingInstance("operator")
	instance.Spec.Storage.ExistingClaim = "external-pvc"
	ns := constants.DefaultNamespace
	externalNS := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}
	externalPVC := &corev1.PersistentVolumeClaim{ObjectMeta: legacyMeta("external-pvc", ns)}
	externalService := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: constants.DashboardService, Namespace: ns}}
	foreignPolicy := &admissionv1.ValidatingAdmissionPolicy{ObjectMeta: legacyMeta(constants.AnalyzerName+"-max-replicas", "")}
	foreignPolicy.Annotations = map[string]string{constants.OwnerUIDAnnotation: "other-instance"}
	managed := &corev1.ConfigMap{ObjectMeta: legacyMeta(constants.DashboardConfigMap, ns)}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(instance, externalNS, externalPVC, externalService, foreignPolicy, managed).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	reconcileUntilDeleted(t, r, instance)
	for _, obj := range []client.Object{externalNS, externalPVC, externalService, foreignPolicy} {
		if err := c.Get(context.Background(), client.ObjectKeyFromObject(obj), obj.DeepCopyObject().(client.Object)); err != nil {
			t.Errorf("external %T %s was removed: %v", obj, client.ObjectKeyFromObject(obj), err)
		}
	}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(managed), &corev1.ConfigMap{}); !apierrors.IsNotFound(err) {
		t.Fatalf("managed configmap still exists: %v", err)
	}
}

func TestCleanupAfterPostgresWasManuallyDeleted(t *testing.T) {
	scheme := cleanupScheme(t)
	instance := deletingInstance(constants.DefaultNamespace)
	pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{
		Name: "data-" + constants.PostgresName + "-0", Namespace: constants.DefaultNamespace, UID: "retained-claim",
		Labels: map[string]string{"app.kubernetes.io/name": constants.PostgresName, "app.kubernetes.io/instance": constants.PostgresName},
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(instance, pvc).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	reconcileUntilDeleted(t, r, instance)
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(pvc), &corev1.PersistentVolumeClaim{}); err != nil {
		t.Fatalf("PostgreSQL claim was not preserved: %v", err)
	}
}

func TestCleanupWaitsForFinalizersAndRetriesErrors(t *testing.T) {
	scheme := cleanupScheme(t)
	instance := deletingInstance("operator")
	workload := &appsv1.StatefulSet{ObjectMeta: legacyMeta(constants.HarvesterName, constants.DefaultNamespace)}
	workload.Finalizers = []string{"example.com/block"}
	denied := errors.New("delete denied")
	inject := true
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(instance, workload).WithInterceptorFuncs(interceptor.Funcs{
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			if inject {
				return denied
			}
			return c.Delete(ctx, obj, opts...)
		},
	}).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)}
	if _, err := r.Reconcile(context.Background(), req); !errors.Is(err, denied) {
		t.Fatalf("expected delete error, got %v", err)
	}
	inject = false
	result, err := r.Reconcile(context.Background(), req)
	if err != nil || result.RequeueAfter == 0 {
		t.Fatalf("expected wait for workload finalizer: result=%+v err=%v", result, err)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(context.Background(), req.NamespacedName, got); err != nil || len(got.Finalizers) == 0 {
		t.Fatalf("instance finalizer removed too early: %v", err)
	}
	stuck := &appsv1.StatefulSet{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(workload), stuck); err != nil {
		t.Fatal(err)
	}
	stuck.Finalizers = nil
	if err := c.Update(context.Background(), stuck); err != nil {
		t.Fatal(err)
	}
	reconcileUntilDeleted(t, r, instance)
}

func TestCleanupRejectsAmbiguousLegacyOwnership(t *testing.T) {
	scheme := cleanupScheme(t)
	first := deletingInstance("one")
	second := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "two", UID: "other"}}
	obj := &corev1.ConfigMap{ObjectMeta: legacyMeta(constants.DashboardConfigMap, constants.DefaultNamespace)}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(first, second, obj).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(first)}); err == nil {
		t.Fatal("expected ambiguous legacy ownership to block cleanup")
	}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(obj), &corev1.ConfigMap{}); err != nil {
		t.Fatalf("ambiguous resource was removed: %v", err)
	}
}

func TestCleanupPreservesNamespaceForAnotherInstance(t *testing.T) {
	t.Setenv("POD_NAMESPACE", "operator")
	scheme := cleanupScheme(t)
	first := deletingInstance("one")
	second := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "two", UID: "other"}}
	ns := &corev1.Namespace{ObjectMeta: legacyMeta(constants.DefaultNamespace, "")}
	ns.Annotations = map[string]string{constants.OwnerUIDAnnotation: string(first.UID)}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(first, second, ns).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	reconcileUntilDeleted(t, r, first)
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(ns), &corev1.Namespace{}); err != nil {
		t.Fatalf("namespace shared with another installation was deleted: %v", err)
	}
}

func TestInstallDeleteAndReinstall(t *testing.T) {
	t.Setenv("POD_NAMESPACE", constants.DefaultNamespace)
	ctx := context.Background()
	scheme := cleanupScheme(t)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: constants.DefaultNamespace}}
	instance := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "shiftwise", Namespace: ns.Name, UID: "first-installation",
	}, Spec: shiftwisev1alpha1.ShiftWiseSpec{Storage: shiftwisev1alpha1.StorageSpec{AccessModes: []string{"ReadWriteOnce"}}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ns, instance).WithStatusSubresource(instance).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)}
	for i := 0; i < 2; i++ {
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatalf("install reconcile %d: %v", i, err)
		}
	}
	workload := &appsv1.StatefulSet{}
	if err := c.Get(ctx, client.ObjectKey{Name: constants.DashboardName, Namespace: ns.Name}, workload); err != nil {
		t.Fatalf("installation did not create dashboard: %v", err)
	}
	current := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, req.NamespacedName, current); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, current); err != nil {
		t.Fatal(err)
	}
	reconcileUntilDeleted(t, r, current)
	second := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: instance.Name, Namespace: ns.Name, UID: "second-installation",
	}, Spec: instance.Spec}
	if err := c.Create(ctx, second); err != nil {
		t.Fatalf("create second installation: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatalf("reinstall reconcile %d: %v", i, err)
		}
	}
	if err := c.Get(ctx, client.ObjectKey{Name: constants.DashboardName, Namespace: ns.Name}, workload); err != nil {
		t.Fatalf("reinstallation did not create dashboard: %v", err)
	}
	if workload.Annotations[constants.OwnerUIDAnnotation] != string(second.UID) {
		t.Fatalf("dashboard not owned by new installation: %v", workload.Annotations)
	}
}
