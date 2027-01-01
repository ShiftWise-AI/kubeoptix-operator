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

		HarvesterImage:      "quay.io/parraes/kubeoptix-harvester:1.0.12@sha256:01d5e52e22efbec3ed4ebd9cd7fac711274f16406293ada5ac506997f9bdc1ac",
		AnalyzerImage:       "quay.io/parraes/kubeoptix-analyzer:1.0.10@sha256:5faec3b57a03cfe0468b40bdec53db70aa85908eaf4831b40733472667533f88",
		CoreAIImage:         "quay.io/parraes/kubeoptix-core-ai:1.0.11@sha256:3cdb84898f2b7565ee8680a2f451fe629b788446af9744a741b98c4d79a89ed3",
		ConfigurationsImage: "quay.io/parraes/kubeoptix-configurations:1.0.8@sha256:745b67a4f5306024247bea130943519380d01e3c40b3394c36b268f0fb34f5e7",
		ReporterImage:       "quay.io/parraes/kubeoptix-reporter:1.0.10@sha256:0197edb98cc55c2492651e55e29550cf34bb74ceb472e9610e85109862c9d23b",
		DashboardImage:      "quay.io/parraes/kubeoptix-dashboard:1.0.11@sha256:79e8402346c7096f0c9f961c3d12730e55090bbecf120eb1b5766a95a1958329",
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
