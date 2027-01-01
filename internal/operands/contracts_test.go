package operands

import (
	"encoding/json"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestPublishedComponentSetUsesImmutableImages(t *testing.T) {
	t.Parallel()
	settings := FromCR(newShiftWise())
	images := []string{
		settings.HarvesterImage,
		settings.AnalyzerImage,
		settings.ConfigurationsImage,
		settings.CoreAIImage,
		settings.ReporterImage,
		settings.DashboardImage,
	}
	for _, image := range images {
		parts := strings.Split(image, "@sha256:")
		if len(parts) != 2 || !strings.Contains(parts[0], ":") || len(parts[1]) != 64 {
			t.Fatalf("image %q is not version-tagged and digest-pinned", image)
		}
	}
}

func TestModuleServiceAndProbeContracts(t *testing.T) {
	t.Parallel()
	settings := FromCR(newShiftWise())
	contracts := []struct {
		name       string
		workload   *appsv1.StatefulSet
		healthPath string
		port       int32
	}{
		{constants.HarvesterName, harvesterSTS(settings, nil), "/health", 8000},
		{constants.AnalyzerName, analyzerSTS(settings, nil), "/health", 8000},
		{constants.ConfigurationsName, configurationsSTS(settings, nil), "/q/health/ready", 8000},
		{constants.CoreAIName, coreAISTS(settings, nil), "/health/ready", 8000},
		{constants.ReporterName, reporterSTS(settings, nil), "/health", 8000},
		{constants.DashboardName, dashboardSTS(settings, nil), "/healthz", 8080},
	}
	for _, contract := range contracts {
		application := findContainer(contract.workload.Spec.Template.Spec.Containers, contract.name)
		if contract.name == constants.CoreAIName {
			application = findContainer(contract.workload.Spec.Template.Spec.Containers, "api")
		} else if contract.name == constants.DashboardName {
			application = findContainer(contract.workload.Spec.Template.Spec.Containers, constants.DashboardContainer)
		}
		if application == nil {
			t.Fatalf("%s application container is missing", contract.name)
		}
		for probeName, probe := range map[string]*corev1.Probe{
			"readiness": application.ReadinessProbe,
			"liveness":  application.LivenessProbe,
		} {
			path := contract.healthPath
			if contract.name == constants.ConfigurationsName && probeName == "liveness" {
				path = "/q/health/live"
			} else if contract.name == constants.CoreAIName && probeName == "liveness" {
				path = "/health/live"
			}
			assertHTTPProbe(t, contract.name, probeName, probe, path, contract.port)
		}
	}
}

func TestDashboardDiscoversAllInternalServices(t *testing.T) {
	t.Parallel()
	settings := FromCR(newShiftWise())
	data := dashboardConfigMap(settings, nil).Data
	want := map[string]string{
		"HARVESTER_API_URL": "http://" + constants.HarvesterAPIService + ":8000",
		"ANALYZER_API_URL":  "http://" + constants.AnalyzerAPIService + ":8000",
		"REPORTER_API_URL":  "http://" + constants.ReporterAPIService + ":8000",
		"CORE_AI_API_URL":   "http://" + constants.CoreAIAPIService + "." + settings.Namespace + ".svc.cluster.local:8000",
		"SETTINGS_API_URL":  "http://" + constants.ConfigurationsAPIService + ":8000",
	}
	for key, value := range want {
		if data[key] != value {
			t.Fatalf("%s = %q, want %q", key, data[key], value)
		}
	}
}

func TestSharedStorageAndDashboardAuthenticationContracts(t *testing.T) {
	t.Parallel()
	settings := FromCR(newShiftWise())
	settings.ClaimName = "selected-data"
	for _, workload := range []*appsv1.StatefulSet{
		harvesterSTS(settings, nil),
		analyzerSTS(settings, nil),
		configurationsSTS(settings, nil),
		coreAISTS(settings, nil),
		reporterSTS(settings, nil),
	} {
		found := false
		for _, volume := range workload.Spec.Template.Spec.Volumes {
			if volume.PersistentVolumeClaim != nil && volume.PersistentVolumeClaim.ClaimName == settings.ClaimName {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s does not mount shared claim %s", workload.Name, settings.ClaimName)
		}
	}

	dashboard := dashboardSTS(settings, nil)
	proxy := findContainer(dashboard.Spec.Template.Spec.Containers, constants.DashboardOAuthContainer)
	if proxy == nil {
		t.Fatal("Dashboard OAuth proxy is missing")
	}
	args, err := json.Marshal(proxy.Args)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"--provider=openshift",
		"--upstream=http://localhost:8080",
		"--cookie-secret-file=/etc/proxy/secrets/session_secret",
		"--pass-user-headers=true",
	} {
		if !strings.Contains(string(args), required) {
			t.Fatalf("OAuth proxy args do not contain %q: %s", required, args)
		}
	}
	foundSecret := false
	for _, volume := range dashboard.Spec.Template.Spec.Volumes {
		if volume.Secret != nil && volume.Secret.SecretName == constants.DashboardOAuthSecret {
			foundSecret = true
		}
	}
	if !foundSecret {
		t.Fatal("Dashboard OAuth session Secret is not mounted")
	}
}

func assertHTTPProbe(t *testing.T, workload, name string, probe *corev1.Probe, path string, port int32) {
	t.Helper()
	if probe == nil || probe.HTTPGet == nil || probe.HTTPGet.Path != path ||
		probe.HTTPGet.Port.IntVal != port {
		t.Fatalf("%s %s probe = %+v, want %s on %d", workload, name, probe, path, port)
	}
}

func findContainer(containers []corev1.Container, name string) *corev1.Container {
	for i := range containers {
		if containers[i].Name == name {
			return &containers[i]
		}
	}
	return nil
}
