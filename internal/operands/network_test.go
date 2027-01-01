package operands

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestNetworkPoliciesRestrictInternalServices(t *testing.T) {
	t.Parallel()
	policies := networkPolicies(FromCR(newShiftWise()))
	byName := make(map[string]*networkingv1.NetworkPolicy, len(policies))
	for _, policy := range policies {
		byName[policy.Name] = policy
	}

	deny := byName[defaultDenyNetworkPolicy]
	if deny == nil || len(deny.Spec.Ingress) != 0 {
		t.Fatal("default-deny ingress policy is missing")
	}
	selected := deny.Spec.PodSelector.MatchExpressions
	if len(selected) != 1 || selected[0].Key != "app.kubernetes.io/name" ||
		selected[0].Operator != metav1.LabelSelectorOpIn || len(selected[0].Values) != 7 {
		t.Fatalf("default-deny selector = %+v", deny.Spec.PodSelector)
	}

	reporter := byName["kubeoptix-allow-"+constants.ReporterName]
	assertPolicyPeer(t, reporter, constants.ReporterName, constants.DashboardName, 8000)
	if len(reporter.Spec.Ingress[0].From) != 1 {
		t.Fatalf("Reporter ingress peers = %+v, want Dashboard only", reporter.Spec.Ingress[0].From)
	}

	assertPolicyPeer(t, byName["kubeoptix-allow-"+constants.HarvesterName], constants.HarvesterName, constants.DashboardName, 8000)
	assertPolicyPeer(t, byName["kubeoptix-allow-"+constants.AnalyzerName], constants.AnalyzerName, constants.DashboardName, 8000)
	assertPolicyPeer(t, byName["kubeoptix-allow-"+constants.CoreAIName], constants.CoreAIName, constants.DashboardName, 8000)
	if _, exists := byName["kubeoptix-allow-"+constants.PostgresName]; exists {
		t.Fatal("PostgreSQL ingress policy remains after file-backed cutover")
	}

	configurations := byName["kubeoptix-allow-"+constants.ConfigurationsName]
	if configurations == nil || len(configurations.Spec.Ingress) != 1 || len(configurations.Spec.Ingress[0].From) != 5 {
		t.Fatalf("Configurations ingress policy = %+v", configurations)
	}
	for _, source := range []string{
		constants.HarvesterName,
		constants.AnalyzerName,
		constants.CoreAIName,
		constants.ReporterName,
		constants.DashboardName,
	} {
		assertPeerPresent(t, configurations, source)
	}

	dashboard := byName["kubeoptix-allow-"+constants.DashboardName]
	if dashboard == nil || len(dashboard.Spec.Ingress) != 1 ||
		len(dashboard.Spec.Ingress[0].From) != 1 ||
		dashboard.Spec.Ingress[0].From[0].NamespaceSelector == nil ||
		dashboard.Spec.Ingress[0].From[0].NamespaceSelector.MatchLabels[routerIngressLabel] != "ingress" ||
		dashboard.Spec.Ingress[0].Ports[0].Port.IntVal != 8443 {
		t.Fatalf("Dashboard router ingress policy = %+v", dashboard)
	}
}

func TestReconcileNetworkPoliciesIsIdempotent(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	settings := FromCR(newShiftWise())
	obsolete := allowPodIngress(settings, constants.PostgresName, 5432, constants.ConfigurationsName)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obsolete).Build()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := ReconcileNetworkPolicies(ctx, c, scheme, nil, settings); err != nil {
			t.Fatal(err)
		}
	}
	policies := &networkingv1.NetworkPolicyList{}
	if err := c.List(ctx, policies, client.InNamespace(settings.Namespace)); err != nil {
		t.Fatal(err)
	}
	if got, want := len(policies.Items), len(networkPolicies(settings)); got != want {
		t.Fatalf("network policies = %d, want %d", got, want)
	}
	err := c.Get(ctx, client.ObjectKeyFromObject(obsolete), &networkingv1.NetworkPolicy{})
	if client.IgnoreNotFound(err) != nil {
		t.Fatalf("obsolete PostgreSQL policy remains: %v", err)
	}
}

func assertPolicyPeer(t *testing.T, policy *networkingv1.NetworkPolicy, destination, source string, port int32) {
	t.Helper()
	if policy == nil {
		t.Fatalf("missing policy for %s", destination)
	}
	if policy.Spec.PodSelector.MatchLabels["app.kubernetes.io/name"] != destination {
		t.Fatalf("%s pod selector = %+v", destination, policy.Spec.PodSelector)
	}
	if len(policy.Spec.Ingress) != 1 || len(policy.Spec.Ingress[0].Ports) != 1 ||
		policy.Spec.Ingress[0].Ports[0].Port == nil ||
		policy.Spec.Ingress[0].Ports[0].Port.IntVal != port {
		t.Fatalf("%s ingress = %+v, want port %d", destination, policy.Spec.Ingress, port)
	}
	assertPeerPresent(t, policy, source)
}

func assertPeerPresent(t *testing.T, policy *networkingv1.NetworkPolicy, source string) {
	t.Helper()
	for _, rule := range policy.Spec.Ingress {
		for _, peer := range rule.From {
			if peer.PodSelector != nil && peer.PodSelector.MatchLabels["app.kubernetes.io/name"] == source {
				return
			}
		}
	}
	t.Fatalf("%s policy does not allow source %s: %+v", policy.Name, source, policy.Spec.Ingress)
}
