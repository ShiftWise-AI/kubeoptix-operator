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

		HarvesterImage:      "quay.io/parraes/kubeoptix-harvester:1.0.9@sha256:743703004e96202c2e644b82858200ce7c6571ff9b7b7c2275c7598d84e69cff",
		AnalyzerImage:       "quay.io/parraes/kubeoptix-analyzer:1.0.10@sha256:5faec3b57a03cfe0468b40bdec53db70aa85908eaf4831b40733472667533f88",
		CoreAIImage:         "quay.io/parraes/kubeoptix-core-ai:1.0.11@sha256:3cdb84898f2b7565ee8680a2f451fe629b788446af9744a741b98c4d79a89ed3",
		ConfigurationsImage: "quay.io/parraes/kubeoptix-configurations:1.0.7@sha256:d111a4e05ef7813060815ef77182d8249538828e382a93e2f45ae8287164ac03",
		ReporterImage:       "quay.io/parraes/kubeoptix-reporter:1.0.9@sha256:ab65d4866c6b20477ef466de69a091078b1295477c8ed899b5523f312028bee0",
		DashboardImage:      "quay.io/parraes/kubeoptix-dashboard:1.0.10@sha256:de5c4545bf970e32ff40e44247c5f8f02498398632dd5a1b8ab24f82cf40b599",
		PostgresImage:       constants.DefaultPostgresImage,
	}
	if len(s.AccessModes) == 0 {
		s.AccessModes = []string{string(corev1.ReadWriteMany)}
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
