package operands

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func TestProviderRuntimeContract(t *testing.T) {
	t.Parallel()
	analyzer := analyzerSTS(Settings{Namespace: "test", AnalyzerLLMTimeoutSeconds: 180}, nil)
	configurations := configurationsSTS(Settings{Namespace: "test"}, nil)

	for name, sts := range map[string]struct {
		workload *corev1.PodSpec
		token    bool
	}{
		"analyzer":       {&analyzer.Spec.Template.Spec, true},
		"configurations": {&configurations.Spec.Template.Spec, true},
	} {
		if len(sts.workload.Containers) == 0 {
			t.Fatalf("%s has no containers", name)
		}
		foundToken := false
		for _, variable := range sts.workload.Containers[0].Env {
			if variable.Name != constants.RuntimeTokenKey {
				continue
			}
			foundToken = true
			if variable.Value != "" || variable.ValueFrom == nil || variable.ValueFrom.SecretKeyRef == nil {
				t.Fatalf("%s runtime token must be Secret-backed: %+v", name, variable)
			}
			ref := variable.ValueFrom.SecretKeyRef
			if ref.Name != constants.RuntimeSecretName || ref.Key != constants.RuntimeTokenKey {
				t.Fatalf("%s runtime token reference = %s/%s", name, ref.Name, ref.Key)
			}
		}
		if foundToken != sts.token {
			t.Fatalf("%s runtime token found = %t, want %t", name, foundToken, sts.token)
		}
	}

	settingsURL := envValue(analyzer.Spec.Template.Spec.Containers[0].Env, "SYSTEM_SETTINGS_URL")
	if settingsURL != "http://configurations-api:8000" {
		t.Fatalf("SYSTEM_SETTINGS_URL = %q, want service root", settingsURL)
	}
	if analyzer.Spec.Template.Spec.HostNetwork {
		t.Fatal("analyzer must retain pod-network connectivity")
	}
	if analyzer.Spec.Template.Spec.DNSPolicy != corev1.DNSClusterFirst {
		t.Fatalf("analyzer DNS policy = %q, want ClusterFirst", analyzer.Spec.Template.Spec.DNSPolicy)
	}

	podJSON, err := json.Marshal(analyzer.Spec.Template.Spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"LLM_API_KEY",
		"GEMINI_API_KEY",
		"GOOGLE_API_KEY",
		"ANTHROPIC_API_KEY",
		"XAI_API_KEY",
		"CURSOR_API_KEY",
	} {
		if strings.Contains(string(podJSON), name) {
			t.Fatalf("provider credential %s is present in the analyzer pod spec", name)
		}
	}
}

func TestAnalyzerLLMTimeoutReconciliation(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	sw := newShiftWise()
	ctx := context.Background()

	for _, tc := range []struct {
		name       string
		configured int32
		want       string
	}{
		{name: "default", want: "180"},
		{name: "override", configured: 300, want: "300"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sw.Spec.Analyzer.LLMTimeoutSeconds = tc.configured
			sts := analyzerSTS(FromCR(sw), nil)
			if err := apply(ctx, c, scheme, nil, sts); err != nil {
				t.Fatal(err)
			}

			got := &appsv1.StatefulSet{}
			if err := c.Get(ctx, client.ObjectKeyFromObject(sts), got); err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, variable := range got.Spec.Template.Spec.Containers[0].Env {
				if variable.Name != "LLM_TIMEOUT_S" {
					continue
				}
				count++
				if variable.Value != tc.want || variable.ValueFrom != nil {
					t.Fatalf("LLM_TIMEOUT_S = %+v, want %q", variable, tc.want)
				}
			}
			if count != 1 {
				t.Fatalf("LLM_TIMEOUT_S entries = %d, want 1", count)
			}
		})
	}
}

func TestProviderRolloutWaitsForAnalyzer(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	settings := Settings{
		Namespace:                 "test",
		Analyzer:                  true,
		AnalyzerImage:             "analyzer:new",
		AnalyzerLLMTimeoutSeconds: 180,
		ConfigurationsImage:       "configurations:new",
	}
	newAnalyzer := analyzerSTS(settings, nil)
	newAnalyzer.Generation = 2
	newAnalyzer.Status.ObservedGeneration = 2
	newAnalyzer.Status.ReadyReplicas = 1
	newAnalyzer.Status.CurrentRevision = "new"
	newAnalyzer.Status.UpdateRevision = "new"
	oldConfigurations := configurationsSTS(settings, nil)
	oldConfigurations.Spec.Template.Spec.Containers[0].Image = "configurations:old"

	for _, tc := range []struct {
		name                string
		analyzer            *appsv1.StatefulSet
		configurationsImage string
		want                bool
	}{
		{"ready", newAnalyzer, "configurations:old", true},
		{"rolling", func() *appsv1.StatefulSet {
			sts := newAnalyzer.DeepCopy()
			sts.Status.CurrentRevision = "old"
			return sts
		}(), "configurations:old", false},
		{"no image cutover", func() *appsv1.StatefulSet {
			sts := newAnalyzer.DeepCopy()
			sts.Status.CurrentRevision = "old"
			return sts
		}(), "configurations:new", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configurations := oldConfigurations.DeepCopy()
			configurations.Spec.Template.Spec.Containers[0].Image = tc.configurationsImage
			configurations.ObjectMeta = metav1.ObjectMeta{
				Name:      constants.ConfigurationsName,
				Namespace: settings.Namespace,
			}
			analyzer := tc.analyzer.DeepCopy()
			analyzer.ObjectMeta = metav1.ObjectMeta{
				Name:       constants.AnalyzerName,
				Namespace:  settings.Namespace,
				Generation: 2,
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(configurations, analyzer).Build()
			got, err := ProviderRolloutReady(context.Background(), c, settings)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("ProviderRolloutReady() = %t, want %t", got, tc.want)
			}
		})
	}
}

func envValue(variables []corev1.EnvVar, name string) string {
	for _, variable := range variables {
		if variable.Name == name {
			return variable.Value
		}
	}
	return ""
}
