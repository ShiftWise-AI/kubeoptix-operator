package operands

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func ReconcileHarvester(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	name := constants.HarvesterName
	ls := labels(name, name)
	if err := reconcileSharedPVC(ctx, c, scheme, owner, s); err != nil {
		return err
	}
	if err := reconcileHarvesterServiceAccount(ctx, c, scheme, owner, s); err != nil {
		return err
	}
	if err := reconcileClusterReaderBinding(ctx, c, scheme, name+"-cluster-reader", constants.HarvesterServiceAccount, s, ls); err != nil {
		return err
	}
	if err := reconcileHarvesterInventoryReader(ctx, c, scheme, s, ls); err != nil {
		return err
	}
	if err := reconcileHarvesterSecretsReader(ctx, c, scheme, s, ls); err != nil {
		return err
	}
	if err := apply(ctx, c, scheme, owner, apiService(constants.HarvesterAPIService, s.Namespace, name, name, 8000, ls)); err != nil {
		return err
	}
	if err := deleteRoute(ctx, c, constants.HarvesterRoute, s.Namespace); err != nil {
		return err
	}
	if err := applyMaxReplicaPolicy(ctx, c, scheme, name+"-max-replicas", s.Namespace, name, 1, ls); err != nil {
		return err
	}
	return apply(ctx, c, scheme, owner, harvesterSTS(s, ls))
}

func reconcileHarvesterInventoryReader(ctx context.Context, c client.Client, scheme *runtime.Scheme, s Settings, ls map[string]string) error {
	return reconcileHarvesterReader(ctx, c, scheme, s, ls, constants.HarvesterInventoryRole, harvesterInventoryRules())
}

func reconcileHarvesterSecretsReader(ctx context.Context, c client.Client, scheme *runtime.Scheme, s Settings, ls map[string]string) error {
	return reconcileHarvesterReader(ctx, c, scheme, s, ls, constants.HarvesterSecretsRole, []rbacv1.PolicyRule{{
		APIGroups: []string{""},
		Resources: []string{"secrets"},
		Verbs:     []string{"list"},
	}})
}

func reconcileHarvesterReader(ctx context.Context, c client.Client, scheme *runtime.Scheme, s Settings, ls map[string]string, roleName string, rules []rbacv1.PolicyRule) error {
	role := &rbacv1.ClusterRole{
		ObjectMeta: clusterMeta(roleName, ls),
		Rules:      rules,
	}
	if err := apply(ctx, c, scheme, nil, role); err != nil {
		return err
	}
	binding := &rbacv1.ClusterRoleBinding{
		ObjectMeta: clusterMeta(roleName, ls),
		RoleRef: rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     "ClusterRole",
			Name:     roleName,
		},
		Subjects: []rbacv1.Subject{{
			Kind:      "ServiceAccount",
			Name:      constants.HarvesterServiceAccount,
			Namespace: s.Namespace,
		}},
	}
	return apply(ctx, c, scheme, nil, binding)
}

func harvesterInventoryRules() []rbacv1.PolicyRule {
	return []rbacv1.PolicyRule{
		{APIGroups: []string{"policy.networking.k8s.io"}, Resources: []string{"adminnetworkpolicies", "baselineadminnetworkpolicies"}, Verbs: []string{"list"}},
		{APIGroups: []string{"k8s.ovn.org"}, Resources: []string{"egressfirewalls"}, Verbs: []string{"list"}},
		{APIGroups: []string{"crd.projectcalico.org", "projectcalico.org"}, Resources: []string{"networkpolicies", "globalnetworkpolicies"}, Verbs: []string{"list"}},
		{APIGroups: []string{"cilium.io"}, Resources: []string{"ciliumnetworkpolicies", "ciliumclusterwidenetworkpolicies"}, Verbs: []string{"list"}},
		{APIGroups: []string{"config.openshift.io"}, Resources: []string{"networks"}, Verbs: []string{"list"}},
		{APIGroups: []string{"autoscaling.k8s.io"}, Resources: []string{"verticalpodautoscalers"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"monitoring.openshift.io"}, Resources: []string{"alertingrules", "alertrelabelconfigs"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"monitoring.coreos.com"}, Resources: []string{"alertmanagerconfigs", "alertmanagers", "podmonitors", "probes", "prometheuses", "prometheusrules", "servicemonitors", "thanosrulers"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"network.operator.openshift.io"}, Resources: []string{"operatorpkis"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"whereabouts.cni.cncf.io"}, Resources: []string{"overlappingrangeipreservations", "ippools", "nodeslicepools"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"controlplane.operator.openshift.io"}, Resources: []string{"podnetworkconnectivitychecks"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"ingress.operator.openshift.io"}, Resources: []string{"dnsrecords"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"helm.openshift.io"}, Resources: []string{"projecthelmchartrepositories"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"operator.openshift.io"}, Resources: []string{"ingresscontrollers"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"ipam.cluster.x-k8s.io"}, Resources: []string{"ipaddressclaims", "ipaddresses"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"k8s.cni.cncf.io"}, Resources: []string{"ipamclaims"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"infrastructure.cluster.x-k8s.io"}, Resources: []string{"metal3remediations", "metal3remediationtemplates"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"storage.k8s.io"}, Resources: []string{"csistoragecapacities"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"operators.coreos.com"}, Resources: []string{"operatorconditions"}, Verbs: []string{"get", "list"}},
	}
}

func harvesterSTS(s Settings, ls map[string]string) *appsv1.StatefulSet {
	name := constants.HarvesterName
	sts := &appsv1.StatefulSet{
		ObjectMeta: objectMeta(name, s.Namespace, ls),
		Spec: appsv1.StatefulSetSpec{
			ServiceName: constants.HarvesterAPIService,
			Replicas:    replicas(1),
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					ServiceAccountName:           constants.HarvesterServiceAccount,
					AutomountServiceAccountToken: boolPtr(true),
					Containers: []corev1.Container{{
						Name:            name,
						Image:           s.HarvesterImage,
						ImagePullPolicy: corev1.PullAlways,
						Command:         []string{"/bin/sh", "-c"},
						Args:            []string{harvesterStartupScript},
						Env: []corev1.EnvVar{
							envVar("HOME", "/tmp"),
							envVar("KUBECONFIG", "/tmp/.kube/config"),
							envVar("TZ", s.TimeZone),
						},
						Ports:          []corev1.ContainerPort{{Name: "http", ContainerPort: 8000, Protocol: corev1.ProtocolTCP}},
						StartupProbe:   httpProbe("/health", 8000, 10, 5, 2, 12),
						ReadinessProbe: httpProbe("/health", 8000, 0, 10, 2, 3),
						LivenessProbe:  httpProbe("/health", 8000, 0, 10, 2, 3),
						VolumeMounts:   []corev1.VolumeMount{mount("app-data", "/app/data")},
						Resources:      resourcesFor(s, resourceHarvester),
					}},
					Volumes: []corev1.Volume{pvcVolume("app-data", s.ClaimName)},
				},
			},
		},
	}
	stsSelector(sts, name, name)
	return sts
}

func apiService(svcName, namespace, app, instance string, port int32, ls map[string]string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: objectMeta(svcName, namespace, ls),
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: selectorLabels(app, instance),
			Ports: []corev1.ServicePort{{
				Name:       "http",
				Port:       port,
				TargetPort: intstr.FromInt32(port),
				Protocol:   corev1.ProtocolTCP,
			}},
		},
	}
}
