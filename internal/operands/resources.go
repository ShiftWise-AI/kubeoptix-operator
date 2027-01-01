package operands

import (
	"fmt"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

const (
	resourceHarvester      = "harvester"
	resourceAnalyzer       = "analyzer"
	resourceConfigurations = "configurations"
	resourceCoreAI         = "coreAI"
	resourceDashboard      = "dashboard"
	resourceOAuthProxy     = "oauthProxy"
	resourceReporter       = "reporter"
	resourcePostgres       = "postgres"
)

func cpuMem(reqCPU, reqMem, limCPU, limMem string) corev1.ResourceRequirements {
	out := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{},
		Limits:   corev1.ResourceList{},
	}
	if reqCPU != "" {
		out.Requests[corev1.ResourceCPU] = resource.MustParse(reqCPU)
	}
	if reqMem != "" {
		out.Requests[corev1.ResourceMemory] = resource.MustParse(reqMem)
	}
	if limCPU != "" {
		out.Limits[corev1.ResourceCPU] = resource.MustParse(limCPU)
	}
	if limMem != "" {
		out.Limits[corev1.ResourceMemory] = resource.MustParse(limMem)
	}
	if len(out.Requests) == 0 {
		out.Requests = nil
	}
	if len(out.Limits) == 0 {
		out.Limits = nil
	}
	return out
}

func defaultContainerResources() map[string]corev1.ResourceRequirements {
	return map[string]corev1.ResourceRequirements{
		resourceHarvester:      cpuMem("500m", "1Gi", "2000m", "4Gi"),
		resourceAnalyzer:       cpuMem("250m", "512Mi", "1000m", "2Gi"),
		resourceConfigurations: cpuMem("100m", "256Mi", "", "768Mi"),
		resourceCoreAI:         cpuMem("500m", "1Gi", "2000m", "4Gi"),
		resourceDashboard:      cpuMem("50m", "64Mi", "500m", "256Mi"),
		resourceOAuthProxy:     cpuMem("50m", "64Mi", "200m", "128Mi"),
		resourceReporter:       cpuMem("500m", "1Gi", "2000m", "4Gi"),
		resourcePostgres:       cpuMem("100m", "256Mi", "", "512Mi"),
	}
}

// ResolveResourceSettings validates overrides and stores the complete effective resource set.
func ResolveResourceSettings(s *Settings, spec *shiftwisev1alpha1.ResourcesSpec) error {
	resolved, err := resolveContainerResources(spec)
	if err != nil {
		return err
	}
	s.Resources = resolved
	return nil
}

func resolveContainerResources(spec *shiftwisev1alpha1.ResourcesSpec) (map[string]corev1.ResourceRequirements, error) {
	resolved := defaultContainerResources()
	if spec == nil {
		return resolved, nil
	}
	overrides := []struct {
		name  string
		value *shiftwisev1alpha1.ContainerResourceSpec
	}{
		{resourceHarvester, spec.Harvester},
		{resourceAnalyzer, spec.Analyzer},
		{resourceConfigurations, spec.Configurations},
		{resourceCoreAI, spec.CoreAI},
		{resourceDashboard, spec.Dashboard},
		{resourceOAuthProxy, spec.OAuthProxy},
		{resourceReporter, spec.Reporter},
		{resourcePostgres, spec.Postgres},
	}
	for _, override := range overrides {
		if override.value == nil {
			continue
		}
		value, err := resolveContainerResource(override.name, resolved[override.name], override.value)
		if err != nil {
			return nil, err
		}
		resolved[override.name] = value
	}
	return resolved, nil
}

func resolveContainerResource(name string, defaults corev1.ResourceRequirements, override *shiftwisev1alpha1.ContainerResourceSpec) (corev1.ResourceRequirements, error) {
	requests, err := resolveResourceList("requests", name, defaults.Requests, override.Requests.CPU, override.Requests.Memory, false)
	if err != nil {
		return corev1.ResourceRequirements{}, err
	}
	limits, err := resolveResourceList("limits", name, defaults.Limits, override.Limits.CPU, override.Limits.Memory, true)
	if err != nil {
		return corev1.ResourceRequirements{}, err
	}
	for _, resourceName := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		request := requests[resourceName]
		limit, limited := limits[resourceName]
		if limited && request.Cmp(limit) > 0 {
			return corev1.ResourceRequirements{}, fmt.Errorf(
				"invalid spec.resources.%s.requests.%s %q: exceeds spec.resources.%s.limits.%s %q",
				name, resourceName, request.String(), name, resourceName, limit.String(),
			)
		}
	}
	return corev1.ResourceRequirements{Requests: requests, Limits: limits}, nil
}

func resolveResourceList(kind, container string, defaults corev1.ResourceList, cpu, memory *string, allowRemoval bool) (corev1.ResourceList, error) {
	resolved := defaults.DeepCopy()
	values := []struct {
		name     corev1.ResourceName
		override *string
	}{
		{corev1.ResourceCPU, cpu},
		{corev1.ResourceMemory, memory},
	}
	for _, value := range values {
		if value.override == nil {
			continue
		}
		path := fmt.Sprintf("spec.resources.%s.%s.%s", container, kind, value.name)
		if *value.override == "" {
			if allowRemoval {
				delete(resolved, value.name)
				continue
			}
			return nil, fmt.Errorf("invalid %s: must be greater than zero", path)
		}
		quantity, err := resource.ParseQuantity(*value.override)
		if err != nil {
			return nil, fmt.Errorf("invalid %s %q: %w", path, *value.override, err)
		}
		if quantity.Sign() <= 0 {
			return nil, fmt.Errorf("invalid %s %q: must be greater than zero", path, *value.override)
		}
		resolved[value.name] = quantity
	}
	if len(resolved) == 0 {
		return nil, nil
	}
	return resolved, nil
}

func resourcesFor(s Settings, name string) corev1.ResourceRequirements {
	if resources, ok := s.Resources[name]; ok {
		return *resources.DeepCopy()
	}
	defaults := defaultContainerResources()
	resources := defaults[name]
	return *resources.DeepCopy()
}

func accessModes(modes []string) []corev1.PersistentVolumeAccessMode {
	out := make([]corev1.PersistentVolumeAccessMode, 0, len(modes))
	for _, m := range modes {
		out = append(out, corev1.PersistentVolumeAccessMode(m))
	}
	return out
}
