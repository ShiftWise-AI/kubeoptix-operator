package operands

import (
	corev1 "k8s.io/api/core/v1"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

// Settings is the resolved inventory for one ShiftWise instance.
type Settings struct {
	Namespace string
	Instance  string
	TimeZone  string

	AnalyzerLLMTimeoutSeconds int32
	Resources                 map[string]corev1.ResourceRequirements

	HarvesterImage      string
	AnalyzerImage       string
	CoreAIImage         string
	ConfigurationsImage string
	ReporterImage       string
	DashboardImage      string
	PostgresImage       string

	ClaimName    string
	StorageSize  string
	StorageClass string
	AccessModes  []string

	PostgresSecret   string
	PostgresUser     string
	PostgresDatabase string

	Harvester      bool
	Configurations bool
	Analyzer       bool
	CoreAI         bool
	Reporter       bool
	Dashboard      bool
}

func FromCR(sw *shiftwisev1alpha1.ShiftWise) Settings {
	s := Settings{
		Namespace: sw.Spec.Namespace(),
		Instance:  sw.Name,
		TimeZone:  firstNonEmpty(sw.Spec.TimeZone, "America/Sao_Paulo"),

		AnalyzerLLMTimeoutSeconds: defaultPositiveInt32(sw.Spec.Analyzer.LLMTimeoutSeconds, 180),
		Resources:                 defaultContainerResources(),

		ClaimName:    firstNonEmpty(sw.Spec.Storage.ExistingClaim, sw.Spec.Storage.Name, constants.DataClaimName),
		StorageSize:  firstNonEmpty(sw.Spec.Storage.Size, constants.DefaultStorageSize),
		StorageClass: sw.Spec.Storage.StorageClassName,
		AccessModes:  sw.Spec.Storage.AccessModes,

		PostgresSecret:   constants.PostgresSecretName,
		PostgresUser:     constants.DefaultPostgresUser,
		PostgresDatabase: constants.DefaultPostgresDB,

		Harvester:      true,
		Configurations: true,
		Analyzer:       true,
		CoreAI:         true,
		Reporter:       true,
		Dashboard:      true,

		HarvesterImage:      "quay.io/parraes/kubeoptix-harvester:1.0.13@sha256:f29b5561d296c657d4bd5a90f44e0d57d4ae533380af5a9c228bfd3fa3129c9f",
		AnalyzerImage:       "quay.io/parraes/kubeoptix-analyzer:1.0.10@sha256:5faec3b57a03cfe0468b40bdec53db70aa85908eaf4831b40733472667533f88",
		CoreAIImage:         "quay.io/parraes/kubeoptix-core-ai:1.0.14@sha256:820d77f63c5784122ec8123c9441deffd5b98ed277cd2d66ec746ce70486f0e4",
		ConfigurationsImage: "quay.io/parraes/kubeoptix-configurations:1.0.10@sha256:26c797ec362b84a45bb65a31b0ccdee4c049ed4a33d2299bc1cd69d450c19201",
		ReporterImage:       "quay.io/parraes/kubeoptix-reporter:1.0.10@sha256:0197edb98cc55c2492651e55e29550cf34bb74ceb472e9610e85109862c9d23b",
		DashboardImage:      "quay.io/parraes/kubeoptix-dashboard:1.0.13@sha256:89a1158c43619aa5d0a0a11aab4873da900769b129aaef4286c06fb638dd99fe",
		PostgresImage:       constants.DefaultPostgresImage,
	}
	return s
}

func registryImage(name string) string {
	return constants.ImageRegistry + "/" + name + ":" + constants.ImageTag
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func defaultPositiveInt32(value, fallback int32) int32 {
	if value > 0 {
		return value
	}
	return fallback
}

func enabledComponents(s Settings) []string {
	names := make([]string, 0, 6)
	if s.Harvester {
		names = append(names, constants.HarvesterName)
	}
	if s.Configurations {
		names = append(names, constants.PostgresName, constants.ConfigurationsName)
	}
	if s.Analyzer {
		names = append(names, constants.AnalyzerName)
	}
	if s.CoreAI {
		names = append(names, constants.CoreAIName)
	}
	if s.Reporter {
		names = append(names, constants.ReporterName)
	}
	if s.Dashboard {
		names = append(names, constants.DashboardName)
	}
	return names
}
