package operands

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestReconcileHarvesterRBAC(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := shiftwisev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	sw := newShiftWise()
	sw.UID = "test-installation"
	s := FromCR(sw)
	ctx := WithInstallation(context.Background(), sw.UID)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	wantRules := map[string][]rbacv1.PolicyRule{
		constants.HarvesterInventoryRole: harvesterInventoryRules(),
		constants.HarvesterSecretsRole: {{
			APIGroups: []string{""},
			Resources: []string{"secrets"},
			Verbs:     []string{"list"},
		}},
	}

	for i := 0; i < 2; i++ {
		if err := ReconcileHarvester(ctx, c, scheme, sw, s); err != nil {
			t.Fatal(err)
		}
		for name, rules := range wantRules {
			key := client.ObjectKey{Name: name}
			role := &rbacv1.ClusterRole{}
			if err := c.Get(ctx, key, role); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(role.Rules, rules) {
				t.Fatalf("%s rules = %+v, want %+v", name, role.Rules, rules)
			}
			binding := &rbacv1.ClusterRoleBinding{}
			if err := c.Get(ctx, key, binding); err != nil {
				t.Fatal(err)
			}
			wantRef := rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: name}
			wantSubjects := []rbacv1.Subject{{
				Kind: "ServiceAccount", Name: constants.HarvesterServiceAccount, Namespace: s.Namespace,
			}}
			if binding.RoleRef != wantRef || !reflect.DeepEqual(binding.Subjects, wantSubjects) {
				t.Fatalf("unexpected %s binding: %+v", name, binding)
			}
			for _, obj := range []client.Object{role, binding} {
				if metav1.GetControllerOf(obj) != nil || obj.GetAnnotations()[constants.OwnerUIDAnnotation] != string(sw.UID) {
					t.Fatalf("%T missing installation ownership", obj)
				}
			}
		}
		clusterReader := &rbacv1.ClusterRoleBinding{}
		if err := c.Get(ctx, client.ObjectKey{Name: constants.HarvesterName + "-cluster-reader"}, clusterReader); err != nil {
			t.Fatal(err)
		}
		if len(clusterReader.Subjects) != 1 || clusterReader.Subjects[0].Name != constants.HarvesterServiceAccount {
			t.Fatalf("cluster-reader binding subjects = %+v", clusterReader.Subjects)
		}
		sts := &appsv1.StatefulSet{}
		if err := c.Get(ctx, client.ObjectKey{Name: constants.HarvesterName, Namespace: s.Namespace}, sts); err != nil {
			t.Fatal(err)
		}
		if sts.Spec.Template.Spec.ServiceAccountName != constants.HarvesterServiceAccount {
			t.Fatalf("service account = %q, want %q", sts.Spec.Template.Spec.ServiceAccountName, constants.HarvesterServiceAccount)
		}
		if i == 0 {
			role := &rbacv1.ClusterRole{}
			key := client.ObjectKey{Name: constants.HarvesterInventoryRole}
			if err := c.Get(ctx, key, role); err != nil {
				t.Fatal(err)
			}
			role.Rules[0].Verbs = []string{"create", "delete"}
			if err := c.Update(ctx, role); err != nil {
				t.Fatal(err)
			}
			binding := &rbacv1.ClusterRoleBinding{}
			if err := c.Get(ctx, key, binding); err != nil {
				t.Fatal(err)
			}
			binding.Subjects[0].Name = constants.SharedServiceAccount
			if err := c.Update(ctx, binding); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHarvesterRBACAuthorization(t *testing.T) {
	clusterReader := []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{"namespaces", "serviceaccounts", "pods"}, Verbs: []string{"get", "list", "watch"}},
		{APIGroups: []string{"security.openshift.io"}, Resources: []string{"securitycontextconstraints"}, Verbs: []string{"get", "list", "watch"}},
		{APIGroups: []string{"rbac.authorization.k8s.io"}, Resources: []string{"roles", "rolebindings", "clusterroles", "clusterrolebindings"}, Verbs: []string{"get", "list", "watch"}},
		{APIGroups: []string{"network.openshift.io"}, Resources: []string{"egressnetworkpolicies"}, Verbs: []string{"get", "list", "watch"}},
		{APIGroups: []string{"networking.k8s.io"}, Resources: []string{"networkpolicies"}, Verbs: []string{"get", "list", "watch"}},
	}
	rules := append(clusterReader, harvesterInventoryRules()...)
	rules = append(rules, rbacv1.PolicyRule{
		APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"list"},
	})
	allowed := [][3]string{
		{"security.openshift.io", "securitycontextconstraints", "list"},
		{"rbac.authorization.k8s.io", "clusterroles", "list"},
		{"policy.networking.k8s.io", "adminnetworkpolicies", "list"},
		{"network.openshift.io", "egressnetworkpolicies", "list"},
		{"cilium.io", "ciliumclusterwidenetworkpolicies", "list"},
		{"monitoring.coreos.com", "prometheusrules", "list"},
		{"autoscaling.k8s.io", "verticalpodautoscalers", "get"},
		{"autoscaling.k8s.io", "verticalpodautoscalers", "list"},
		{"", "secrets", "list"},
	}
	denied := [][3]string{
		{"security.openshift.io", "securitycontextconstraints", "use"},
		{"rbac.authorization.k8s.io", "clusterroles", "create"},
		{"policy.networking.k8s.io", "adminnetworkpolicies", "watch"},
		{"cilium.io", "ciliumnetworkpolicies", "delete"},
		{"", "secrets", "get"},
		{"", "secrets", "watch"},
		{"", "configmaps", "delete"},
		{"unknown.example.io", "unknowns", "list"},
	}
	for _, access := range allowed {
		if !rulesAllow(rules, access[0], access[1], access[2]) {
			t.Errorf("expected %s on %s.%s", access[2], access[1], access[0])
		}
	}
	for _, access := range denied {
		if rulesAllow(rules, access[0], access[1], access[2]) {
			t.Errorf("unexpected %s on %s.%s", access[2], access[1], access[0])
		}
	}
}

func rulesAllow(rules []rbacv1.PolicyRule, group, resource, verb string) bool {
	contains := func(items []string, value string) bool {
		for _, item := range items {
			if item == value || item == "*" {
				return true
			}
		}
		return false
	}
	for _, rule := range rules {
		if contains(rule.APIGroups, group) && contains(rule.Resources, resource) && contains(rule.Verbs, verb) {
			return true
		}
	}
	return false
}

func TestReconcileHarvesterReaderErrors(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		resource string
		name     string
	}{
		{resource: "clusterroles", name: constants.HarvesterInventoryRole},
		{resource: "clusterrolebindings", name: constants.HarvesterInventoryRole},
		{resource: "clusterroles", name: constants.HarvesterSecretsRole},
		{resource: "clusterrolebindings", name: constants.HarvesterSecretsRole},
	} {
		t.Run(tc.resource+"/"+tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := FromCR(newShiftWise())
			denied := errors.New("RBAC creation denied")
			c := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					if _, ok := obj.(*rbacv1.ClusterRole); ok && tc.resource == "clusterroles" && obj.GetName() == tc.name {
						return denied
					}
					if _, ok := obj.(*rbacv1.ClusterRoleBinding); ok && tc.resource == "clusterrolebindings" && obj.GetName() == tc.name {
						return denied
					}
					return c.Create(ctx, obj, opts...)
				},
			}).Build()
			if err := ReconcileHarvester(ctx, c, scheme, nil, s); !errors.Is(err, denied) {
				t.Fatalf("RBAC error not returned: %v", err)
			}
			sts := &appsv1.StatefulSet{}
			if err := c.Get(ctx, client.ObjectKey{Name: constants.HarvesterName, Namespace: s.Namespace}, sts); !apierrors.IsNotFound(err) {
				t.Fatalf("harvester workload created despite RBAC error: %v", err)
			}
		})
	}
}

func TestReconcileSharedPVCStorageSize(t *testing.T) {
	for _, tc := range []struct {
		size    string
		invalid bool
	}{
		{"20Gi", false}, {"1.5Gi", false}, {"1e9", false}, {"500M", false}, {"", false},
		{"invalid", true}, {"20GB", true}, {"1GiB", true}, {"0", true}, {"0Gi", true}, {"-1Gi", true}, {" ", true},
	} {
		t.Run(tc.size, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()
			if err := corev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			c := fake.NewClientBuilder().WithScheme(scheme).Build()
			sw := newShiftWise()
			sw.Spec.Storage.Size = tc.size
			s := FromCR(sw)
			err := reconcileSharedPVC(ctx, c, scheme, nil, s)
			pvc := &corev1.PersistentVolumeClaim{}
			getErr := c.Get(ctx, client.ObjectKey{Name: s.ClaimName, Namespace: s.Namespace}, pvc)
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "spec.storage.size") {
					t.Fatalf("expected storage validation error, got %v", err)
				}
				if !apierrors.IsNotFound(getErr) {
					t.Fatalf("invalid size created PVC: %v", getErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if getErr != nil {
				t.Fatal(getErr)
			}
			want := tc.size
			if want == "" {
				want = constants.DefaultStorageSize
			}
			got := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
			if got.Cmp(resource.MustParse(want)) != 0 {
				t.Fatalf("storage = %s, want %s", got.String(), want)
			}
		})
	}
}

func TestReconcileSharedPVCAccessModes(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		accessModes []string
		className   string
		want        corev1.PersistentVolumeAccessMode
	}{
		{name: "explicit RWX", accessModes: []string{string(corev1.ReadWriteMany)}, want: corev1.ReadWriteMany},
		{name: "explicit RWO", accessModes: []string{string(corev1.ReadWriteOnce)}, want: corev1.ReadWriteOnce},
		{name: "explicit RWO for CRC", accessModes: []string{string(corev1.ReadWriteOnce)}, className: "crc-csi-hostpath-provisioner", want: corev1.ReadWriteOnce},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sw := newShiftWise()
			sw.Spec.Storage.AccessModes = tc.accessModes
			sw.Spec.Storage.StorageClassName = tc.className
			s := FromCR(sw)
			c := fake.NewClientBuilder().WithScheme(scheme).Build()
			if err := reconcileSharedPVC(ctx, c, scheme, nil, s); err != nil {
				t.Fatal(err)
			}
			pvc := &corev1.PersistentVolumeClaim{}
			if err := c.Get(ctx, client.ObjectKey{Name: constants.DataClaimName, Namespace: s.Namespace}, pvc); err != nil {
				t.Fatal(err)
			}
			if modes := pvc.Spec.AccessModes; len(modes) != 1 || modes[0] != tc.want {
				t.Fatalf("access modes = %v, want [%s]", modes, tc.want)
			}
		})
	}
}

func TestReconcileSharedPVCAutomaticAccessMode(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		className   string
		provisioner string
		support     string
		annotated   bool
		explicit    bool
		want        corev1.PersistentVolumeAccessMode
		wantErr     bool
	}{
		{name: "RWX supported", support: "true", annotated: true, want: corev1.ReadWriteMany},
		{name: "RWX unsupported", support: "false", annotated: true, want: corev1.ReadWriteOnce},
		{name: "unknown", wantErr: true},
		{name: "invalid annotation", support: "yes", annotated: true, wantErr: true},
		{name: "CRC default", className: "crc-csi-hostpath-provisioner", provisioner: "kubevirt.io.hostpath-provisioner", want: corev1.ReadWriteMany},
		{name: "CRC explicitly selected", className: "crc-csi-hostpath-provisioner", provisioner: "kubevirt.io.hostpath-provisioner", explicit: true, want: corev1.ReadWriteMany},
		{name: "CRC explicit RWO annotation", className: "crc-csi-hostpath-provisioner", provisioner: "kubevirt.io.hostpath-provisioner", support: "false", annotated: true, want: corev1.ReadWriteOnce},
		{name: "CRC invalid annotation", className: "crc-csi-hostpath-provisioner", provisioner: "kubevirt.io.hostpath-provisioner", support: "yes", annotated: true, wantErr: true},
		{name: "CRC empty annotation", className: "crc-csi-hostpath-provisioner", provisioner: "kubevirt.io.hostpath-provisioner", annotated: true, wantErr: true},
		{name: "CRC name with another provisioner", className: "crc-csi-hostpath-provisioner", provisioner: "other", wantErr: true},
		{name: "CRC provisioner with another name", provisioner: "kubevirt.io.hostpath-provisioner", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			className := tc.className
			if className == "" {
				className = "default"
			}
			class := &storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{Name: className, Annotations: map[string]string{
					"storageclass.kubernetes.io/is-default-class": "true",
				}},
				Provisioner: tc.provisioner,
			}
			if tc.annotated {
				class.Annotations["shiftwise.ai/rwx-supported"] = tc.support
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(class).Build()
			sw := newShiftWise()
			sw.Spec.Storage.AccessModes = nil
			if tc.explicit {
				sw.Spec.Storage.StorageClassName = className
			}
			s := FromCR(sw)
			err := reconcileSharedPVC(ctx, c, scheme, nil, s)
			pvc := &corev1.PersistentVolumeClaim{}
			getErr := c.Get(ctx, client.ObjectKey{Name: s.ClaimName, Namespace: s.Namespace}, pvc)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "spec.storage.accessModes") || !apierrors.IsNotFound(getErr) {
					t.Fatalf("unknown capability should block creation: err=%v get=%v", err, getErr)
				}
				return
			}
			if err != nil || getErr != nil {
				t.Fatalf("create PVC: %v, get: %v", err, getErr)
			}
			if len(pvc.Spec.AccessModes) != 1 || pvc.Spec.AccessModes[0] != tc.want || pvc.Spec.StorageClassName == nil || *pvc.Spec.StorageClassName != class.Name {
				t.Fatalf("unexpected PVC spec: %+v", pvc.Spec)
			}
		})
	}
}

func TestSelectedStorageClass(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	older := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{
		Name: "older", CreationTimestamp: metav1.Unix(1, 0),
		Annotations: map[string]string{"storageclass.kubernetes.io/is-default-class": "true"},
	}}
	newer := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{
		Name: "newer", CreationTimestamp: metav1.Unix(2, 0),
		Annotations: map[string]string{"storageclass.beta.kubernetes.io/is-default-class": "true"},
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(older, newer).Build()
	for _, tc := range []struct{ requested, want string }{{"", "newer"}, {"older", "older"}} {
		class, err := selectedStorageClass(ctx, c, tc.requested)
		if err != nil || class.Name != tc.want {
			t.Fatalf("select %q: class=%v err=%v, want %q", tc.requested, class, err, tc.want)
		}
	}
	if _, err := selectedStorageClass(ctx, c, "missing"); err == nil {
		t.Fatal("expected error for missing explicit StorageClass")
	}
	empty := fake.NewClientBuilder().WithScheme(scheme).Build()
	if _, err := selectedStorageClass(ctx, empty, ""); err == nil {
		t.Fatal("expected error when no default StorageClass exists")
	}
}

func TestReconcileSharedPVCPreservesExistingClaim(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	sw := newShiftWise()
	sw.Spec.Storage.ExistingClaim = "existing-data"
	sw.Spec.Storage.Size = "invalid"
	sw.Spec.Storage.AccessModes = nil
	s := FromCR(sw)
	existing := &corev1.PersistentVolumeClaim{ObjectMeta: objectMeta(s.ClaimName, s.Namespace, nil)}
	existing.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
	existing.Spec.Resources.Requests = corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).Build()
	if err := reconcileSharedPVC(ctx, c, scheme, nil, s); err != nil {
		t.Fatal(err)
	}
	got := &corev1.PersistentVolumeClaim{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(existing), got); err != nil {
		t.Fatal(err)
	}
	quantity := got.Spec.Resources.Requests[corev1.ResourceStorage]
	if quantity.Cmp(resource.MustParse("10Gi")) != 0 {
		t.Fatalf("existing storage changed to %s", quantity.String())
	}
	if modes := got.Spec.AccessModes; len(modes) != 1 || modes[0] != corev1.ReadWriteOnce {
		t.Fatalf("existing access modes changed to %v", modes)
	}
}
