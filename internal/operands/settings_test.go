package operands

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
)

func TestTimeZoneAcrossStatefulSets(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	sw := newShiftWise()
	ctx := context.Background()
	builders := []func(Settings, map[string]string) *appsv1.StatefulSet{
		harvesterSTS, analyzerSTS, coreAISTS, reporterSTS,
		configurationsSTS, postgresSTS, dashboardSTS,
	}
	// Reuse the client to verify timezone changes also update existing workloads.
	for _, tc := range []struct {
		name, configured, want string
	}{
		{"omitted", "", "America/Sao_Paulo"},
		{"custom", "Europe/Lisbon", "Europe/Lisbon"},
		{"utc", "UTC", "UTC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sw.Spec.TimeZone = tc.configured
			s := FromCR(sw)
			for _, build := range builders {
				sts := build(s, nil)
				if err := apply(ctx, c, scheme, nil, sts); err != nil {
					t.Fatal(err)
				}
				got := &appsv1.StatefulSet{}
				if err := c.Get(ctx, client.ObjectKeyFromObject(sts), got); err != nil {
					t.Fatal(err)
				}
				for _, container := range got.Spec.Template.Spec.Containers {
					count := 0
					for _, env := range container.Env {
						if env.Name == "TZ" {
							count++
							if env.Value != tc.want || env.ValueFrom != nil {
								t.Errorf("%s/%s TZ = %+v, want %q", got.Name, container.Name, env, tc.want)
							}
						}
					}
					if count != 1 {
						t.Errorf("%s/%s has %d TZ entries, want 1", got.Name, container.Name, count)
					}
				}
			}
			if got := dashboardConfigMap(s, nil).Data["TZ"]; got != tc.want {
				t.Errorf("dashboard ConfigMap TZ = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateTimeZone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, configured string
		wantError        bool
	}{
		{name: "omitted", configured: ""},
		{name: "utc", configured: "UTC"},
		{name: "sao paulo", configured: "America/Sao_Paulo"},
		{name: "daylight saving zone", configured: "Europe/Lisbon"},
		{name: "malformed", configured: "not a zone", wantError: true},
		{name: "unknown IANA name", configured: "Mars/Olympus", wantError: true},
		{name: "fixed offset", configured: "UTC+03:00", wantError: true},
		{name: "runtime local zone", configured: "Local", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sw := newShiftWise()
			sw.Spec.TimeZone = tc.configured
			err := ValidateTimeZone(FromCR(sw).TimeZone)
			if tc.wantError && err == nil {
				t.Fatalf("ValidateTimeZone(%q) succeeded", tc.configured)
			}
			if !tc.wantError && err != nil {
				t.Fatalf("ValidateTimeZone(%q): %v", tc.configured, err)
			}
			if err != nil && !strings.Contains(err.Error(), "spec.timeZone") {
				t.Fatalf("error lacks field path: %v", err)
			}
		})
	}
}

func TestTimeZoneDatabaseIncludesDaylightSavingRules(t *testing.T) {
	t.Parallel()
	location, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatal(err)
	}
	_, winterOffset := time.Date(2024, time.January, 1, 12, 0, 0, 0, location).Zone()
	_, summerOffset := time.Date(2024, time.July, 1, 12, 0, 0, 0, location).Zone()
	if winterOffset == summerOffset {
		t.Fatal("Europe/Lisbon has no daylight-saving transition in the embedded IANA database")
	}
}

func TestFromCRDefaults(t *testing.T) {
	t.Parallel()
	s := FromCR(newShiftWise())
	if s.Namespace != "shiftwise-ai" {
		t.Fatalf("namespace = %q", s.Namespace)
	}
	if s.ClaimName != "harvester-app-data" {
		t.Fatalf("claim = %q", s.ClaimName)
	}
	if s.PostgresSecret != "kubeoptix-db" {
		t.Fatalf("postgres secret = %q", s.PostgresSecret)
	}
	const harvesterImage = "quay.io/parraes/kubeoptix-harvester:1.0.13@sha256:f29b5561d296c657d4bd5a90f44e0d57d4ae533380af5a9c228bfd3fa3129c9f"
	if s.HarvesterImage != harvesterImage {
		t.Fatalf("harvester image = %q, want %q", s.HarvesterImage, harvesterImage)
	}
	if !strings.HasPrefix(s.ReporterImage, "quay.io/parraes/kubeoptix-reporter:") {
		t.Fatalf("reporter image = %q, want quay.io/parraes/kubeoptix-reporter with a version tag", s.ReporterImage)
	}
	const configurationsImage = "quay.io/parraes/kubeoptix-configurations:1.0.10@sha256:26c797ec362b84a45bb65a31b0ccdee4c049ed4a33d2299bc1cd69d450c19201"
	if s.ConfigurationsImage != configurationsImage {
		t.Fatalf("configurations image = %q, want %q", s.ConfigurationsImage, configurationsImage)
	}
	if !s.Harvester || !s.Configurations || !s.Analyzer || !s.CoreAI || !s.Reporter || !s.Dashboard {
		t.Fatal("all components should be enabled by default")
	}
	if got := enabledComponents(s); len(got) != 6 {
		t.Fatalf("enabled workloads = %d, want 6 applications", len(got))
	}
}

func TestFromCRStorage(t *testing.T) {
	t.Parallel()
	sw := newShiftWise()
	sw.Spec.Storage.Size = "50Gi"
	sw.Spec.Storage.Name = "custom-data"
	s := FromCR(sw)
	if s.StorageSize != "50Gi" {
		t.Fatalf("size = %q", s.StorageSize)
	}
	if s.ClaimName != "custom-data" {
		t.Fatalf("claim = %q", s.ClaimName)
	}
}

func TestPhase(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		Phase(0, 6, nil): "Initializing",
		Phase(3, 6, nil): "Progressing",
		Phase(6, 6, nil): "Ready",
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}

func TestRandomAlphanum(t *testing.T) {
	t.Parallel()
	a, err := randomAlphanum(24, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b, err := randomAlphanum(24, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 24 || len(b) != 24 {
		t.Fatalf("len a=%d b=%d", len(a), len(b))
	}
	if a == b {
		t.Fatal("generated identical passwords")
	}
}

func newShiftWise() *shiftwisev1alpha1.ShiftWise {
	return &shiftwisev1alpha1.ShiftWise{
		ObjectMeta: metav1.ObjectMeta{Name: "shiftwise", Namespace: "shiftwise-ai"},
		Spec: shiftwisev1alpha1.ShiftWiseSpec{
			Storage: shiftwisev1alpha1.StorageSpec{AccessModes: []string{"ReadWriteMany"}},
		},
	}
}
