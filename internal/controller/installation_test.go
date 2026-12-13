package controller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestInstallationOutsideNamespaceIsBlocked(t *testing.T) {
	ctx := context.Background()
	scheme := cleanupScheme(t)
	instance := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "example", Namespace: "other", UID: "outside",
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(instance).WithStatusSubresource(instance).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)}); err != nil {
		t.Fatal(err)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(instance), got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || !strings.Contains(got.Status.Message, constants.DefaultNamespace) || len(got.Finalizers) != 0 {
		t.Fatalf("unexpected blocked instance: %+v", got)
	}
	locks := &corev1.ConfigMapList{}
	if err := c.List(ctx, locks); err != nil || len(locks.Items) != 0 {
		t.Fatalf("invalid instance created resources: %v, %v", locks.Items, err)
	}
}

func TestInstallationIsReleasedBeforeAnotherStarts(t *testing.T) {
	t.Setenv("POD_NAMESPACE", "openshift-operators")
	ctx := context.Background()
	scheme := cleanupScheme(t)
	first := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "first", Namespace: constants.DefaultNamespace, UID: "first-uid",
	}}
	second := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "second", Namespace: constants.DefaultNamespace, UID: "second-uid",
	}}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: constants.DefaultNamespace}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ns, first, second).WithStatusSubresource(first, second).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	firstReq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(first)}
	secondReq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(second)}
	for i := 0; i < 2; i++ {
		if _, err := r.Reconcile(ctx, firstReq); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Reconcile(ctx, secondReq); err != nil {
		t.Fatal(err)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, secondReq.NamespacedName, got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || len(got.Finalizers) != 0 {
		t.Fatalf("second installation was not blocked: %+v", got)
	}
	if err := c.Delete(ctx, first); err != nil {
		t.Fatal(err)
	}
	reconcileUntilDeleted(t, r, first)
	for i := 0; i < 2; i++ {
		if _, err := r.Reconcile(ctx, secondReq); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Get(ctx, secondReq.NamespacedName, got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase == "Error" || len(got.Finalizers) == 0 {
		t.Fatalf("second installation did not start after cleanup: %+v", got)
	}
	workload := &appsv1.StatefulSet{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: constants.DefaultNamespace, Name: constants.HarvesterName}, workload); err != nil {
		t.Fatalf("second installation did not create its workload: %v", err)
	}
	if owner := metav1.GetControllerOf(workload); owner == nil || owner.UID != second.UID {
		t.Fatalf("workload has unexpected owner: %v", owner)
	}
}

func TestConcurrentInstallationClaims(t *testing.T) {
	ctx := context.Background()
	scheme := cleanupScheme(t)
	first := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: constants.DefaultNamespace, UID: types.UID("first")}}
	second := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{Name: "second", Namespace: constants.DefaultNamespace, UID: types.UID("second")}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(first, second).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	var wg sync.WaitGroup
	blocked := make([]string, 2)
	errs := make([]error, 2)
	for i, instance := range []*shiftwisev1alpha1.ShiftWise{first, second} {
		wg.Add(1)
		go func(i int, instance *shiftwisev1alpha1.ShiftWise) {
			defer wg.Done()
			blocked[i], errs[i] = r.claimInstallation(ctx, instance)
		}(i, instance)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || (blocked[0] == "") == (blocked[1] == "") {
		t.Fatalf("expected exactly one successful claim: blocked=%v errors=%v", blocked, errs)
	}
}

func TestInstallationPreservesLegacyInstance(t *testing.T) {
	ctx := context.Background()
	scheme := cleanupScheme(t)
	legacy := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "legacy", Namespace: "openshift-operators", UID: "legacy", Finalizers: []string{constants.Finalizer},
	}}
	next := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "next", Namespace: constants.DefaultNamespace, UID: "next",
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(legacy, next).WithStatusSubresource(next).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(next)}); err != nil {
		t.Fatal(err)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(next), got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || !strings.Contains(got.Status.Message, "openshift-operators/legacy") {
		t.Fatalf("legacy installation did not block a new installation: %+v", got.Status)
	}
}

func TestInstallationDoesNotReplaceUnrelatedLock(t *testing.T) {
	ctx := context.Background()
	scheme := cleanupScheme(t)
	instance := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "example", Namespace: constants.DefaultNamespace, UID: "example",
	}}
	lock := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name: constants.InstallationLock, Namespace: constants.DefaultNamespace,
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(instance, lock).WithStatusSubresource(instance).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)}); err != nil {
		t.Fatal(err)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(instance), got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || !strings.Contains(got.Status.Message, "is not a ShiftWise installation lock") {
		t.Fatalf("unrelated ConfigMap did not block installation: %+v", got.Status)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(lock), lock); err != nil || len(lock.OwnerReferences) != 0 {
		t.Fatalf("unrelated ConfigMap was modified: %+v, %v", lock, err)
	}
}

func TestInstallationClaimSurfacesAPIErrors(t *testing.T) {
	scheme := cleanupScheme(t)
	instance := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{
		Name: "example", Namespace: constants.DefaultNamespace, UID: "example",
	}}
	denied := errors.New("list denied")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(instance).WithInterceptorFuncs(interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			return denied
		},
	}).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)})
	if !errors.Is(err, denied) {
		t.Fatalf("expected API error, got %v", err)
	}
}
