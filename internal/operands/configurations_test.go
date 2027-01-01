package operands

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestConfigurationsStorageContract(t *testing.T) {
	t.Parallel()
	settings := Settings{Namespace: "test", ClaimName: "selected-data"}
	sts := configurationsSTS(settings, nil)
	pod := sts.Spec.Template.Spec
	if !*pod.SecurityContext.RunAsNonRoot {
		t.Fatal("Configurations must run as non-root")
	}
	if pod.SecurityContext.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
		t.Fatal("Configurations must use RuntimeDefault seccomp")
	}
	if pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken {
		t.Fatal("Configurations must not mount a service account token")
	}
	container := pod.Containers[0]
	if container.SecurityContext == nil ||
		container.SecurityContext.AllowPrivilegeEscalation == nil ||
		*container.SecurityContext.AllowPrivilegeEscalation ||
		container.SecurityContext.Capabilities == nil ||
		len(container.SecurityContext.Capabilities.Drop) != 1 ||
		container.SecurityContext.Capabilities.Drop[0] != "ALL" {
		t.Fatal("Configurations container does not satisfy restricted-v2 security requirements")
	}

	var dataMount, keyMount *corev1.VolumeMount
	for i := range container.VolumeMounts {
		switch container.VolumeMounts[i].Name {
		case "app-data":
			dataMount = &container.VolumeMounts[i]
		case "settings-key":
			keyMount = &container.VolumeMounts[i]
		}
	}
	if dataMount == nil || dataMount.MountPath != "/app/data" || dataMount.ReadOnly {
		t.Fatalf("data mount = %+v", dataMount)
	}
	if keyMount == nil || keyMount.MountPath != "/run/secrets/kubeoptix" || !keyMount.ReadOnly {
		t.Fatalf("settings key mount = %+v", keyMount)
	}

	var dataVolume, keyVolume *corev1.Volume
	for i := range pod.Volumes {
		switch pod.Volumes[i].Name {
		case "app-data":
			dataVolume = &pod.Volumes[i]
		case "settings-key":
			keyVolume = &pod.Volumes[i]
		}
	}
	if dataVolume == nil || dataVolume.PersistentVolumeClaim == nil ||
		dataVolume.PersistentVolumeClaim.ClaimName != "selected-data" {
		t.Fatalf("data volume = %+v", dataVolume)
	}
	if keyVolume == nil || keyVolume.Secret == nil ||
		keyVolume.Secret.SecretName != constants.StorageSecretName ||
		len(keyVolume.Secret.Items) != 1 ||
		keyVolume.Secret.Items[0].Key != constants.StorageKey ||
		keyVolume.Secret.Items[0].Path != constants.StorageKey {
		t.Fatalf("settings key volume = %+v", keyVolume)
	}
	if len(container.EnvFrom) != 0 {
		t.Fatal("file-backed Configurations must not receive PostgreSQL credentials")
	}
}

func TestReconcileConfigurationsDoesNotProvisionPostgres(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		appsv1.AddToScheme,
		corev1.AddToScheme,
		policyv1.AddToScheme,
		shiftwisev1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	owner := newShiftWise()
	owner.UID = "owner-uid"
	settings := FromCR(owner)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()

	if err := ReconcileConfigurations(ctx, c, scheme, owner, settings); err != nil {
		t.Fatal(err)
	}
	for _, object := range []client.Object{
		&appsv1.StatefulSet{},
		&corev1.Secret{},
		&corev1.Service{},
		&corev1.ServiceAccount{},
	} {
		switch object.(type) {
		case *appsv1.StatefulSet:
			object.SetName(constants.PostgresName)
		default:
			object.SetName(settings.PostgresSecret)
		}
		object.SetNamespace(settings.Namespace)
		if err := c.Get(ctx, client.ObjectKeyFromObject(object), object); err == nil {
			t.Fatalf("PostgreSQL resource %T was provisioned", object)
		} else if client.IgnoreNotFound(err) != nil {
			t.Fatal(err)
		}
	}
}
