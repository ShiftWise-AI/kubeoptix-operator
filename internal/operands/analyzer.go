package operands

import (
	"context"
	"fmt"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func ReconcileAnalyzer(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	name := constants.AnalyzerName
	ls := labels(name, name)
	if err := reconcileRuntimeSecret(ctx, c, scheme, owner, s); err != nil {
		return err
	}
	if err := apply(ctx, c, scheme, owner, apiService(constants.AnalyzerAPIService, s.Namespace, name, name, 8000, ls)); err != nil {
		return err
	}
	if err := deleteRoute(ctx, c, constants.AnalyzerRoute, s.Namespace); err != nil {
		return err
	}
	if err := applyMaxReplicaPolicy(ctx, c, scheme, name+"-max-replicas", s.Namespace, name, 1, ls); err != nil {
		return err
	}
	return apply(ctx, c, scheme, owner, analyzerSTS(s, ls))
}

func ProviderRolloutReady(ctx context.Context, c client.Client, s Settings) (bool, error) {
	configurations := &appsv1.StatefulSet{}
	if err := c.Get(ctx, client.ObjectKey{Name: constants.ConfigurationsName, Namespace: s.Namespace}, configurations); err != nil {
		if apierrors.IsNotFound(err) {
			return true, nil
		}
		return false, fmt.Errorf("read Configurations StatefulSet before provider rollout: %w", err)
	}
	if statefulSetContainerImage(configurations) == s.ConfigurationsImage {
		return true, nil
	}
	if !s.Analyzer {
		return true, nil
	}

	analyzer := &appsv1.StatefulSet{}
	if err := c.Get(ctx, client.ObjectKey{Name: constants.AnalyzerName, Namespace: s.Namespace}, analyzer); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("read Analyzer StatefulSet before provider rollout: %w", err)
	}
	return statefulSetContainerImage(analyzer) == s.AnalyzerImage && statefulSetRolloutReady(analyzer), nil
}

func statefulSetContainerImage(sts *appsv1.StatefulSet) string {
	if len(sts.Spec.Template.Spec.Containers) == 0 {
		return ""
	}
	return sts.Spec.Template.Spec.Containers[0].Image
}

func analyzerSTS(s Settings, ls map[string]string) *appsv1.StatefulSet {
	name := constants.AnalyzerName
	sts := &appsv1.StatefulSet{
		ObjectMeta: objectMeta(name, s.Namespace, ls),
		Spec: appsv1.StatefulSetSpec{
			ServiceName: constants.AnalyzerAPIService,
			Replicas:    replicas(1),
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					DNSPolicy: corev1.DNSClusterFirst,
					Containers: []corev1.Container{{
						Name:            name,
						Image:           s.AnalyzerImage,
						ImagePullPolicy: corev1.PullAlways,
						Env: []corev1.EnvVar{
							envVar("HOME", "/tmp"),
							envVar("KUBECONFIG", "/tmp/kubeconfig"),
							envVar("ENV", "openshift"),
							envVar("SYSTEM_SETTINGS_URL", "http://"+constants.ConfigurationsAPIService+":8000"),
							secretEnv(constants.RuntimeTokenKey, constants.RuntimeSecretName, constants.RuntimeTokenKey),
							envVar("LLM_TIMEOUT_S", strconv.FormatInt(int64(defaultPositiveInt32(s.AnalyzerLLMTimeoutSeconds, 180)), 10)),
							envVar("TZ", s.TimeZone),
						},
						Ports:          []corev1.ContainerPort{{Name: "http", ContainerPort: 8000, Protocol: corev1.ProtocolTCP}},
						StartupProbe:   httpProbe("/health", 8000, 10, 5, 2, 12),
						ReadinessProbe: httpProbe("/health", 8000, 0, 10, 2, 3),
						LivenessProbe:  httpProbe("/health", 8000, 0, 10, 2, 3),
						VolumeMounts:   []corev1.VolumeMount{mount("app-data", "/app/data")},
						Resources:      resourcesFor(s, resourceAnalyzer),
					}},
					Volumes: []corev1.Volume{pvcVolume("app-data", s.ClaimName)},
				},
			},
		},
	}
	stsSelector(sts, name, name)
	return sts
}
