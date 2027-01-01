package operands

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

const (
	defaultDenyNetworkPolicy = "kubeoptix-deny-ingress"
	routerIngressLabel       = "network.openshift.io/policy-group"
)

func ReconcileNetworkPolicies(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	for _, policy := range networkPolicies(s) {
		if err := apply(ctx, c, scheme, owner, policy); err != nil {
			return fmt.Errorf("reconcile network policy %s: %w", policy.Name, err)
		}
	}
	return deleteObsoleteNetworkPolicy(ctx, c, s, "kubeoptix-allow-"+constants.PostgresName)
}

func NetworkPolicyNames(s Settings) []string {
	policies := networkPolicies(s)
	names := make([]string, 0, len(policies))
	for _, policy := range policies {
		names = append(names, policy.Name)
	}
	return names
}

func networkPolicies(s Settings) []*networkingv1.NetworkPolicy {
	destinations := enabledApplicationNames(s)
	if len(destinations) == 0 {
		return nil
	}

	policies := []*networkingv1.NetworkPolicy{{
		ObjectMeta: networkPolicyMeta(defaultDenyNetworkPolicy, s),
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchExpressions: []metav1.LabelSelectorRequirement{{
					Key:      "app.kubernetes.io/name",
					Operator: metav1.LabelSelectorOpIn,
					Values:   destinations,
				}},
			},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		},
	}}

	if s.Dashboard && s.Harvester {
		policies = append(policies, allowPodIngress(s, constants.HarvesterName, 8000, constants.DashboardName))
	}
	if s.Dashboard && s.Analyzer {
		policies = append(policies, allowPodIngress(s, constants.AnalyzerName, 8000, constants.DashboardName))
	}
	if s.CoreAI && s.Dashboard {
		policies = append(policies, allowPodIngress(s, constants.CoreAIName, 8000, constants.DashboardName))
	}
	if s.Configurations {
		sources := make([]string, 0, 5)
		for _, component := range []struct {
			enabled bool
			name    string
		}{
			{s.Harvester, constants.HarvesterName},
			{s.Analyzer, constants.AnalyzerName},
			{s.CoreAI, constants.CoreAIName},
			{s.Reporter, constants.ReporterName},
			{s.Dashboard, constants.DashboardName},
		} {
			if component.enabled {
				sources = append(sources, component.name)
			}
		}
		if len(sources) > 0 {
			policies = append(policies, allowPodIngress(s, constants.ConfigurationsName, 8000, sources...))
		}
	}
	if s.Dashboard && s.Reporter {
		policies = append(policies, allowPodIngress(s, constants.ReporterName, 8000, constants.DashboardName))
	}
	if s.Dashboard {
		policies = append(policies, allowRouterIngress(s))
	}
	return policies
}

func allowPodIngress(s Settings, destination string, port int32, sources ...string) *networkingv1.NetworkPolicy {
	peers := make([]networkingv1.NetworkPolicyPeer, 0, len(sources))
	for _, source := range sources {
		peers = append(peers, networkingv1.NetworkPolicyPeer{
			PodSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app.kubernetes.io/name": source},
			},
		})
	}
	return allowIngressNetworkPolicy(s, destination, port, peers)
}

func allowRouterIngress(s Settings) *networkingv1.NetworkPolicy {
	peers := []networkingv1.NetworkPolicyPeer{{
		NamespaceSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{routerIngressLabel: "ingress"},
		},
	}}
	return allowIngressNetworkPolicy(s, constants.DashboardName, 8443, peers)
}

func allowIngressNetworkPolicy(s Settings, destination string, port int32, peers []networkingv1.NetworkPolicyPeer) *networkingv1.NetworkPolicy {
	protocol := corev1.ProtocolTCP
	return &networkingv1.NetworkPolicy{
		ObjectMeta: networkPolicyMeta("kubeoptix-allow-"+destination, s),
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{"app.kubernetes.io/name": destination},
			},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{
				From: peers,
				Ports: []networkingv1.NetworkPolicyPort{{
					Protocol: &protocol,
					Port:     &intstr.IntOrString{Type: intstr.Int, IntVal: port},
				}},
			}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		},
	}
}

func networkPolicyMeta(name string, s Settings) metav1.ObjectMeta {
	return objectMeta(name, s.Namespace, labels("network-policy", s.Instance))
}

func enabledApplicationNames(s Settings) []string {
	names := make([]string, 0, 7)
	for _, component := range []struct {
		enabled bool
		name    string
	}{
		{s.Harvester, constants.HarvesterName},
		{s.Analyzer, constants.AnalyzerName},
		{s.Configurations, constants.ConfigurationsName},
		{s.Configurations, constants.PostgresName},
		{s.CoreAI, constants.CoreAIName},
		{s.Reporter, constants.ReporterName},
		{s.Dashboard, constants.DashboardName},
	} {
		if component.enabled {
			names = append(names, component.name)
		}
	}
	return names
}

func deleteObsoleteNetworkPolicy(ctx context.Context, c client.Client, s Settings, name string) error {
	policy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace},
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(policy), policy); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil
		}
		return fmt.Errorf("read obsolete network policy %s: %w", name, err)
	}
	if err := checkInstallation(ctx, policy); err != nil {
		return err
	}
	if err := c.Delete(ctx, policy); err != nil && client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("delete obsolete network policy %s: %w", name, err)
	}
	return nil
}
