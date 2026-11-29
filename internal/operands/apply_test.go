package operands

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestApplyIdentifiesInstallationAndProtectsExternalObjects(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	ctx := WithInstallation(context.Background(), types.UID("installation"))
	legacy := &corev1.ConfigMap{ObjectMeta: objectMeta("legacy", "target", labels("legacy", "legacy"))}
	external := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "external", Namespace: "target"}}
	other := &corev1.ConfigMap{ObjectMeta: objectMeta("other", "target", labels("other", "other"))}
	other.Annotations = map[string]string{constants.OwnerUIDAnnotation: "other-installation"}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(legacy, external, other).Build()

	for _, name := range []string{"new", "legacy"} {
		obj := &corev1.ConfigMap{ObjectMeta: objectMeta(name, "target", labels(name, name))}
		if err := apply(ctx, c, scheme, nil, obj); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
		got := &corev1.ConfigMap{}
		if err := c.Get(ctx, client.ObjectKeyFromObject(obj), got); err != nil {
			t.Fatal(err)
		}
		if got.Annotations[constants.OwnerUIDAnnotation] != "installation" {
			t.Fatalf("%s has no installation identity: %v", name, got.Annotations)
		}
	}
	for _, name := range []string{"external", "other"} {
		obj := &corev1.ConfigMap{ObjectMeta: objectMeta(name, "target", labels(name, name))}
		if err := apply(ctx, c, scheme, nil, obj); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("apply %s should reject an ownership conflict: %v", name, err)
		}
	}
}
