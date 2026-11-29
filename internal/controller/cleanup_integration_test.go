package controller

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestCleanupWithAPIServer(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS is required for the API-server integration test")
	}
	t.Setenv("POD_NAMESPACE", "operator")
	ctx := context.Background()
	environment := &envtest.Environment{CRDDirectoryPaths: []string{filepath.Join("..", "..", "config", "crd", "bases")}, ErrorIfCRDPathMissing: true}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error(err)
		}
	})
	scheme := cleanupScheme(t)
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: constants.DefaultNamespace}}
	if err := c.Create(ctx, ns); err != nil {
		t.Fatal(err)
	}
	instance := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{Name: "lifecycle", Namespace: ns.Name}}
	if err := c.Create(ctx, instance); err != nil {
		t.Fatal(err)
	}
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme, APIReader: c}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name: constants.DashboardConfigMap, Namespace: ns.Name,
		Annotations: map[string]string{constants.OwnerUIDAnnotation: string(instance.UID)},
		Finalizers:  []string{"test.example/wait"},
	}}
	if err := c.Create(ctx, cm); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, instance); err != nil {
		t.Fatal(err)
	}
	result, err := r.Reconcile(ctx, req)
	if err != nil || result.RequeueAfter == 0 {
		t.Fatalf("cleanup should wait for ConfigMap finalizer: result=%+v err=%v", result, err)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, req.NamespacedName, got); err != nil || len(got.Finalizers) == 0 {
		t.Fatalf("instance finalizer removed too early: %v", err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(cm), cm); err != nil {
		t.Fatal(err)
	}
	// envtest does not run the Kubernetes garbage collector.
	cm.Finalizers = nil
	if err := c.Update(ctx, cm); err != nil {
		t.Fatal(err)
	}
	err = wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		if _, err := r.Reconcile(ctx, req); err != nil {
			return false, err
		}
		err := c.Get(ctx, req.NamespacedName, &shiftwisev1alpha1.ShiftWise{})
		if apierrors.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(cm), &corev1.ConfigMap{}); !apierrors.IsNotFound(err) {
		t.Fatalf("managed ConfigMap was not removed: %v", err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(ns), &corev1.Namespace{}); err != nil {
		t.Fatalf("namespace containing the CR was not preserved: %v", err)
	}
}
