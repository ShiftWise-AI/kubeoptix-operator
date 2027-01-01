package operands

import (
	"reflect"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
)

func TestContainerResourceDefaults(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, requestCPU, requestMemory, limitCPU, limitMemory string
		build                                                  func(Settings, map[string]string) *appsv1.StatefulSet
		container                                              int
	}{
		{resourceHarvester, "500m", "1Gi", "2000m", "4Gi", harvesterSTS, 0},
		{resourceAnalyzer, "250m", "512Mi", "1000m", "2Gi", analyzerSTS, 0},
		{resourceConfigurations, "100m", "256Mi", "", "768Mi", configurationsSTS, 0},
		{resourceCoreAI, "500m", "1Gi", "2000m", "4Gi", coreAISTS, 0},
		{resourceDashboard, "50m", "64Mi", "500m", "256Mi", dashboardSTS, 0},
		{resourceOAuthProxy, "50m", "64Mi", "200m", "128Mi", dashboardSTS, 1},
		{resourceReporter, "500m", "1Gi", "2000m", "4Gi", reporterSTS, 0},
		{resourcePostgres, "100m", "256Mi", "", "512Mi", postgresSTS, 0},
	}
	settings := FromCR(newShiftWise())
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resources := tc.build(settings, nil).Spec.Template.Spec.Containers[tc.container].Resources
			assertResourceQuantity(t, resources.Requests, corev1.ResourceCPU, tc.requestCPU)
			assertResourceQuantity(t, resources.Requests, corev1.ResourceMemory, tc.requestMemory)
			assertResourceQuantity(t, resources.Limits, corev1.ResourceCPU, tc.limitCPU)
			assertResourceQuantity(t, resources.Limits, corev1.ResourceMemory, tc.limitMemory)
		})
	}
}

func TestPartialResourceOverridesPreserveDefaults(t *testing.T) {
	t.Parallel()
	sw := newShiftWise()
	sw.Spec.Resources = &shiftwisev1alpha1.ResourcesSpec{
		Harvester: &shiftwisev1alpha1.ContainerResourceSpec{
			Requests: shiftwisev1alpha1.ResourceRequestSpec{CPU: resourceString("750m")},
		},
		Configurations: &shiftwisev1alpha1.ContainerResourceSpec{
			Limits: shiftwisev1alpha1.ResourceLimitSpec{Memory: resourceString("1Gi")},
		},
		Postgres: &shiftwisev1alpha1.ContainerResourceSpec{
			Limits: shiftwisev1alpha1.ResourceLimitSpec{CPU: resourceString("")},
		},
	}
	settings := FromCR(sw)
	if err := ResolveResourceSettings(&settings, sw.Spec.Resources); err != nil {
		t.Fatal(err)
	}
	harvester := settings.Resources[resourceHarvester]
	assertResourceQuantity(t, harvester.Requests, corev1.ResourceCPU, "750m")
	assertResourceQuantity(t, harvester.Requests, corev1.ResourceMemory, "1Gi")
	assertResourceQuantity(t, harvester.Limits, corev1.ResourceCPU, "2000m")
	assertResourceQuantity(t, harvester.Limits, corev1.ResourceMemory, "4Gi")
	configurations := settings.Resources[resourceConfigurations]
	assertResourceQuantity(t, configurations.Requests, corev1.ResourceCPU, "100m")
	assertResourceQuantity(t, configurations.Requests, corev1.ResourceMemory, "256Mi")
	assertResourceQuantity(t, configurations.Limits, corev1.ResourceCPU, "")
	assertResourceQuantity(t, configurations.Limits, corev1.ResourceMemory, "1Gi")
	assertResourceQuantity(t, settings.Resources[resourcePostgres].Limits, corev1.ResourceCPU, "")
}

func TestExplicitEmptyLimitRemovesDefaultsForEveryContainer(t *testing.T) {
	t.Parallel()
	empty := resourceString("")
	spec := &shiftwisev1alpha1.ContainerResourceSpec{
		Limits: shiftwisev1alpha1.ResourceLimitSpec{CPU: empty, Memory: empty},
	}
	resources := &shiftwisev1alpha1.ResourcesSpec{
		Harvester: spec, Analyzer: spec, Configurations: spec, CoreAI: spec,
		Dashboard: spec, OAuthProxy: spec, Reporter: spec, Postgres: spec,
	}
	settings := FromCR(newShiftWise())
	if err := ResolveResourceSettings(&settings, resources); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		resourceHarvester, resourceAnalyzer, resourceConfigurations, resourceCoreAI,
		resourceDashboard, resourceOAuthProxy, resourceReporter, resourcePostgres,
	} {
		if len(settings.Resources[name].Limits) != 0 {
			t.Errorf("%s limits = %v, want none", name, settings.Resources[name].Limits)
		}
	}
}

func TestResourceValidationRejectsInvalidEffectiveValues(t *testing.T) {
	t.Parallel()
	three := resourceString("3")
	invalid := resourceString("invalid")
	negative := resourceString("-1Mi")
	zero := resourceString("0")
	empty := resourceString("")
	cases := []struct {
		name  string
		spec  *shiftwisev1alpha1.ResourcesSpec
		field string
	}{
		{"invalid syntax", &shiftwisev1alpha1.ResourcesSpec{Harvester: &shiftwisev1alpha1.ContainerResourceSpec{Requests: shiftwisev1alpha1.ResourceRequestSpec{CPU: invalid}}}, "spec.resources.harvester.requests.cpu"},
		{"negative", &shiftwisev1alpha1.ResourcesSpec{Analyzer: &shiftwisev1alpha1.ContainerResourceSpec{Requests: shiftwisev1alpha1.ResourceRequestSpec{Memory: negative}}}, "spec.resources.analyzer.requests.memory"},
		{"zero", &shiftwisev1alpha1.ResourcesSpec{Configurations: &shiftwisev1alpha1.ContainerResourceSpec{Limits: shiftwisev1alpha1.ResourceLimitSpec{Memory: zero}}}, "spec.resources.configurations.limits.memory"},
		{"empty request", &shiftwisev1alpha1.ResourcesSpec{OAuthProxy: &shiftwisev1alpha1.ContainerResourceSpec{Requests: shiftwisev1alpha1.ResourceRequestSpec{CPU: empty}}}, "spec.resources.oauthProxy.requests.cpu"},
		{"request above CPU limit", &shiftwisev1alpha1.ResourcesSpec{CoreAI: &shiftwisev1alpha1.ContainerResourceSpec{Requests: shiftwisev1alpha1.ResourceRequestSpec{CPU: three}}}, "spec.resources.coreAI.limits.cpu"},
		{"request above memory limit", &shiftwisev1alpha1.ResourcesSpec{Dashboard: &shiftwisev1alpha1.ContainerResourceSpec{Limits: shiftwisev1alpha1.ResourceLimitSpec{Memory: resourceString("32Mi")}}}, "spec.resources.dashboard.limits.memory"},
		{"reporter override inversion", &shiftwisev1alpha1.ResourcesSpec{Reporter: &shiftwisev1alpha1.ContainerResourceSpec{Requests: shiftwisev1alpha1.ResourceRequestSpec{Memory: resourceString("5Gi")}}}, "spec.resources.reporter.requests.memory"},
		{"postgres override inversion", &shiftwisev1alpha1.ResourcesSpec{Postgres: &shiftwisev1alpha1.ContainerResourceSpec{Limits: shiftwisev1alpha1.ResourceLimitSpec{Memory: resourceString("128Mi")}}}, "spec.resources.postgres.limits.memory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := FromCR(newShiftWise())
			err := ResolveResourceSettings(&settings, tc.spec)
			if err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("error = %v, want field %s", err, tc.field)
			}
		})
	}
}

func TestResourceChangeUpdatesEveryPodTemplateOnlyWhenEffectiveValuesChange(t *testing.T) {
	t.Parallel()
	base := FromCR(newShiftWise())
	overridden := FromCR(newShiftWise())
	spec := &shiftwisev1alpha1.ContainerResourceSpec{
		Requests: shiftwisev1alpha1.ResourceRequestSpec{CPU: resourceString("600m")},
	}
	overrides := &shiftwisev1alpha1.ResourcesSpec{
		Harvester: spec, Analyzer: spec, Configurations: spec, CoreAI: spec,
		Dashboard: spec, OAuthProxy: spec, Reporter: spec, Postgres: spec,
	}
	// Some default limits are lower than 600m, so remove them for this rollout test.
	spec.Limits.CPU = resourceString("")
	for _, override := range []*shiftwisev1alpha1.ContainerResourceSpec{
		overrides.Harvester, overrides.Analyzer, overrides.Configurations, overrides.CoreAI,
		overrides.Dashboard, overrides.OAuthProxy, overrides.Reporter, overrides.Postgres,
	} {
		override.Limits.CPU = resourceString("")
	}
	if err := ResolveResourceSettings(&overridden, overrides); err != nil {
		t.Fatal(err)
	}
	builders := []struct {
		name  string
		build func(Settings, map[string]string) *appsv1.StatefulSet
	}{
		{resourceHarvester, harvesterSTS},
		{resourceAnalyzer, analyzerSTS},
		{resourceConfigurations, configurationsSTS},
		{resourceCoreAI, coreAISTS},
		{resourceDashboard, dashboardSTS},
		{resourceReporter, reporterSTS},
		{resourcePostgres, postgresSTS},
	}
	for _, tc := range builders {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.build(base, nil).Spec.Template
			again := tc.build(base, nil).Spec.Template
			after := tc.build(overridden, nil).Spec.Template
			if !reflect.DeepEqual(before, again) {
				t.Fatal("unchanged resources changed the pod template")
			}
			if reflect.DeepEqual(before, after) {
				t.Fatal("resource override did not change the pod template")
			}
		})
	}
}

func assertResourceQuantity(t *testing.T, resources corev1.ResourceList, name corev1.ResourceName, want string) {
	t.Helper()
	quantity, ok := resources[name]
	if want == "" {
		if ok {
			t.Errorf("%s = %q, want absent", name, quantity.String())
		}
		return
	}
	expected := resource.MustParse(want)
	if !ok || quantity.Cmp(expected) != 0 {
		t.Errorf("%s = %q, want %q", name, quantity.String(), want)
	}
}

func resourceString(value string) *string {
	return &value
}
