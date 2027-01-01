package controller

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/yaml"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestGeneratedHarvesterInventoryRBACScope(t *testing.T) {
	data, err := os.ReadFile("../../config/rbac/role.yaml")
	if err != nil {
		t.Fatal(err)
	}
	role := &rbacv1.ClusterRole{}
	if err := yaml.Unmarshal(data, role); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rule := range role.Rules {
		if len(rule.APIGroups) != 1 || rule.APIGroups[0] != rbacv1.GroupName ||
			len(rule.Resources) != 1 || rule.Resources[0] != "clusterroles" ||
			len(rule.ResourceNames) != 1 || rule.ResourceNames[0] != constants.HarvesterInventoryRole {
			continue
		}
		found = hasVerb(rule.Verbs, "bind") && hasVerb(rule.Verbs, "escalate")
		if len(rule.Verbs) != 2 {
			t.Fatalf("inventory escalation verbs = %v, want bind and escalate", rule.Verbs)
		}
	}
	if !found {
		t.Fatal("generated Operator RBAC lacks scoped bind/escalate permission for the Harvester inventory role")
	}
}

func hasVerb(verbs []string, want string) bool {
	for _, verb := range verbs {
		if verb == want {
			return true
		}
	}
	return false
}

func TestReconcileReadinessErrors(t *testing.T) {
	resource := schema.GroupResource{Group: "apps", Resource: "statefulsets"}
	for _, tc := range []struct {
		name                     string
		readinessErr, operandErr error
		wantPhase                string
	}{
		{name: "forbidden", readinessErr: apierrors.NewForbidden(resource, constants.HarvesterName, errors.New("denied")), wantPhase: "Error"},
		{name: "timeout", readinessErr: apierrors.NewTimeoutError("API timed out", 1), wantPhase: "Error"},
		{name: "combined errors", readinessErr: apierrors.NewServiceUnavailable("API unavailable"), operandErr: errors.New("PVC read failed"), wantPhase: "Error"},
		{name: "missing workload", readinessErr: apierrors.NewNotFound(resource, constants.HarvesterName), wantPhase: "Initializing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()
			if err := clientgoscheme.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := shiftwisev1alpha1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			sw := &shiftwisev1alpha1.ShiftWise{ObjectMeta: metav1.ObjectMeta{Name: "shiftwise", Namespace: "shiftwise-ai", UID: "test-uid", Generation: 1, Finalizers: []string{constants.Finalizer}}, Spec: shiftwisev1alpha1.ShiftWiseSpec{Storage: shiftwisev1alpha1.StorageSpec{AccessModes: []string{"ReadWriteOnce"}}}}
			reads := 0
			inject := true
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sw).WithStatusSubresource(sw).WithInterceptorFuncs(interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if inject {
						if _, ok := obj.(*corev1.PersistentVolumeClaim); ok && tc.operandErr != nil {
							return tc.operandErr
						}
						if _, ok := obj.(*appsv1.StatefulSet); ok && key.Name == constants.HarvesterName {
							reads++
							// Without an operand error, the first read belongs to workload creation;
							// the second is the readiness check. A PVC error skips workload creation.
							if reads == 2 || tc.operandErr != nil {
								return tc.readinessErr
							}
						}
					}
					return c.Get(ctx, key, obj, opts...)
				},
			}).Build()
			r := &ShiftWiseReconciler{Client: c, Scheme: scheme}
			key := client.ObjectKeyFromObject(sw)
			result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
			if tc.wantPhase == "Error" {
				if !errors.Is(err, tc.readinessErr) {
					t.Fatalf("readiness error not returned: %v", err)
				}
				if tc.operandErr != nil && !errors.Is(err, tc.operandErr) {
					t.Fatalf("operand error lost: %v", err)
				}
				if result != (ctrl.Result{}) {
					t.Fatalf("API errors should use controller retry: %+v", result)
				}
			} else if err != nil || result.RequeueAfter != requeueAfter {
				t.Fatalf("missing workload should use normal polling: result=%+v, err=%v", result, err)
			}
			got := &shiftwisev1alpha1.ShiftWise{}
			if err := c.Get(ctx, key, got); err != nil {
				t.Fatal(err)
			}
			if got.Status.Phase != tc.wantPhase || got.Status.ReadyComponents != "0/6" {
				t.Fatalf("unexpected status: %+v", got.Status)
			}
			if tc.wantPhase == "Error" {
				if !strings.Contains(got.Status.Message, tc.readinessErr.Error()) || !strings.Contains(got.Status.Message, "shiftwise-ai/"+constants.HarvesterName) {
					t.Fatalf("status lacks API error context: %s", got.Status.Message)
				}
				if tc.operandErr != nil && !strings.Contains(got.Status.Message, tc.operandErr.Error()) {
					t.Fatalf("status lost operand error: %s", got.Status.Message)
				}
			}
			// A successful later reconciliation must clear the previous API failure.
			inject = false
			result, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
			if err != nil || result.RequeueAfter != requeueAfter {
				t.Fatalf("recovery failed: result=%+v, err=%v", result, err)
			}
			if err := c.Get(ctx, key, got); err != nil {
				t.Fatal(err)
			}
			if got.Status.Phase != "Initializing" || got.Status.Message != "reconciled KubeOptix inventory" {
				t.Fatalf("stale error after recovery: %+v", got.Status)
			}
		})
	}
}

func TestReconcileUpdatesAnalyzerBeforeConfigurations(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := shiftwisev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	instance := &shiftwisev1alpha1.ShiftWise{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "shiftwise",
			Namespace:  "shiftwise-ai",
			UID:        "test-uid",
			Generation: 1,
			Finalizers: []string{constants.Finalizer},
		},
		Spec: shiftwisev1alpha1.ShiftWiseSpec{
			Storage: shiftwisev1alpha1.StorageSpec{AccessModes: []string{"ReadWriteOnce"}},
		},
	}
	var workloads []string
	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(instance).
		WithStatusSubresource(instance).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, ok := obj.(*appsv1.StatefulSet); ok {
					workloads = append(workloads, obj.GetName())
				}
				return c.Create(ctx, obj, opts...)
			},
		}).
		Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme}
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(instance)})
	if err != nil {
		t.Fatal(err)
	}
	analyzer, configurations := -1, -1
	for i, name := range workloads {
		switch name {
		case constants.AnalyzerName:
			analyzer = i
		case constants.ConfigurationsName:
			configurations = i
		}
	}
	if analyzer < 0 || configurations < 0 || analyzer >= configurations {
		t.Fatalf("workload rollout order = %v, want Analyzer before Configurations", workloads)
	}
}

func TestReconcileInvalidStorageReportsError(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme, shiftwisev1alpha1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	instance := &shiftwisev1alpha1.ShiftWise{
		ObjectMeta: metav1.ObjectMeta{Name: "shiftwise", Namespace: "shiftwise-ai", Generation: 1, Finalizers: []string{constants.Finalizer}},
		Spec:       shiftwisev1alpha1.ShiftWiseSpec{Storage: shiftwisev1alpha1.StorageSpec{Size: "invalid"}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(instance).WithObjects(instance).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme}
	key := client.ObjectKeyFromObject(instance)
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
	if err != nil {
		t.Fatal(err)
	}
	if result.RequeueAfter <= 0 {
		t.Fatal("expected retry after invalid storage")
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, key, got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || !strings.Contains(got.Status.Message, "spec.storage.size") {
		t.Fatalf("unexpected status: %+v", got.Status)
	}
	pvcs := &corev1.PersistentVolumeClaimList{}
	if err := c.List(ctx, pvcs); err != nil {
		t.Fatal(err)
	}
	if len(pvcs.Items) != 0 {
		t.Fatal("invalid storage created a PVC")
	}
}

func TestReconcileInvalidResourcesPreservesLastAppliedWorkload(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, appsv1.AddToScheme, shiftwisev1alpha1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	invalid := "invalid"
	instance := &shiftwisev1alpha1.ShiftWise{
		ObjectMeta: metav1.ObjectMeta{Name: "shiftwise", Namespace: "shiftwise-ai", Generation: 2, Finalizers: []string{constants.Finalizer}},
		Spec: shiftwisev1alpha1.ShiftWiseSpec{
			Resources: &shiftwisev1alpha1.ResourcesSpec{
				Harvester: &shiftwisev1alpha1.ContainerResourceSpec{
					Requests: shiftwisev1alpha1.ResourceRequestSpec{CPU: &invalid},
				},
			},
		},
	}
	existing := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterName, Namespace: constants.DefaultNamespace, Labels: map[string]string{
			"app.kubernetes.io/managed-by": constants.ManagedBy,
			"app.kubernetes.io/part-of":    constants.AppName,
		}},
		Spec: appsv1.StatefulSetSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name: constants.HarvesterName,
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
					},
				}}},
			},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(instance).WithObjects(instance, existing).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme}
	key := client.ObjectKeyFromObject(instance)
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
	if err != nil {
		t.Fatal(err)
	}
	if result.RequeueAfter != requeueAfter {
		t.Fatalf("result = %+v, want resource validation retry", result)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, key, got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || !strings.Contains(got.Status.Message, "spec.resources.harvester.requests.cpu") {
		t.Fatalf("unexpected status: %+v", got.Status)
	}
	condition := apimeta.FindStatusCondition(got.Status.Conditions, "Ready")
	if condition == nil || condition.Status != metav1.ConditionFalse ||
		!strings.Contains(condition.Message, "spec.resources.harvester.requests.cpu") {
		t.Fatalf("unexpected readiness condition: %+v", condition)
	}
	workload := &appsv1.StatefulSet{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(existing), workload); err != nil {
		t.Fatal(err)
	}
	if workload.Spec.Template.Spec.Containers[0].Resources.Requests.Cpu().String() != "500m" {
		t.Fatalf("invalid update changed workload resources: %v", workload.Spec.Template.Spec.Containers[0].Resources)
	}
}

func TestReconcileInvalidTimeZonePreservesLastAppliedWorkload(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, appsv1.AddToScheme, shiftwisev1alpha1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	instance := &shiftwisev1alpha1.ShiftWise{
		ObjectMeta: metav1.ObjectMeta{Name: "shiftwise", Namespace: "shiftwise-ai", Generation: 2, Finalizers: []string{constants.Finalizer}},
		Spec: shiftwisev1alpha1.ShiftWiseSpec{
			TimeZone: "Mars/Olympus",
		},
	}
	existing := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterName, Namespace: constants.DefaultNamespace, Labels: map[string]string{
			"app.kubernetes.io/managed-by": constants.ManagedBy,
			"app.kubernetes.io/part-of":    constants.AppName,
		}},
		Spec: appsv1.StatefulSetSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{
					Name: constants.HarvesterName,
					Env:  []corev1.EnvVar{{Name: "TZ", Value: "America/Sao_Paulo"}},
				}}},
			},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(instance).WithObjects(instance, existing).Build()
	r := &ShiftWiseReconciler{Client: c, Scheme: scheme}
	key := client.ObjectKeyFromObject(instance)
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
	if err != nil {
		t.Fatal(err)
	}
	if result.RequeueAfter != requeueAfter {
		t.Fatalf("result = %+v, want time zone validation retry", result)
	}
	got := &shiftwisev1alpha1.ShiftWise{}
	if err := c.Get(ctx, key, got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "Error" || !strings.Contains(got.Status.Message, "spec.timeZone") {
		t.Fatalf("unexpected status: %+v", got.Status)
	}
	condition := apimeta.FindStatusCondition(got.Status.Conditions, "InvalidTimeZone")
	if condition == nil || condition.Status != metav1.ConditionTrue ||
		condition.Reason != "InvalidTimeZone" || !strings.Contains(condition.Message, "spec.timeZone") {
		t.Fatalf("unexpected time zone condition: %+v", condition)
	}
	ready := apimeta.FindStatusCondition(got.Status.Conditions, "Ready")
	if ready == nil || ready.Status != metav1.ConditionFalse {
		t.Fatalf("unexpected readiness condition: %+v", ready)
	}
	workload := &appsv1.StatefulSet{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(existing), workload); err != nil {
		t.Fatal(err)
	}
	env := workload.Spec.Template.Spec.Containers[0].Env
	if len(env) != 1 || env[0].Name != "TZ" || env[0].Value != "America/Sao_Paulo" {
		t.Fatalf("invalid update changed workload time zone: %v", env)
	}
}
