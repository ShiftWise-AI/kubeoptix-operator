package constants

const (
	DefaultNamespace   = "shiftwise-ai"
	OperatorName       = "shiftwise-operator"
	AppName            = "kubeoptix"
	ManagedBy          = "shiftwise-operator"
	Finalizer          = "shiftwise.ai/cleanup"
	OwnerUIDAnnotation = "shiftwise.ai/owner-uid"
	InstallationLock   = "shiftwise-installation-lock"

	ImageRegistry          = "quay.io/parraes"
	ConfigurationsRegistry = "quay.io/parraes"
	PullAlways             = "Always"
	PullIfNotPresent       = "IfNotPresent"

	HarvesterName      = "kubeoptix-harvester"
	AnalyzerName       = "kubeoptix-analyzer"
	CoreAIName         = "kubeoptix-core-ai"
	ConfigurationsName = "kubeoptix-configurations"
	ReporterName       = "kubeoptix-reporter"
	DashboardName      = "kubeoptix-dashboard"
	PostgresName       = "kubeoptix-db"

	HarvesterAPIService      = "harvester-api"
	AnalyzerAPIService       = "analyzer-api"
	CoreAIAPIService         = "core-ai-api"
	ConfigurationsAPIService = "configurations-api"
	ReporterAPIService       = "reporter-api"
	DashboardService         = "kubeoptix-dashboard"

	HarvesterRoute = "harvester"
	AnalyzerRoute  = "analyzer"
	DashboardRoute = "kubeoptix-dashboard"

	SharedServiceAccount    = "shiftwisea-ai-user"
	HarvesterServiceAccount = "kubeoptix-harvester"
	ClusterReaderRole       = "cluster-reader"
	HarvesterInventoryRole  = "harvester-inventory-reader"
	HarvesterSecretsRole    = "harvester-secrets-reader"

	DataClaimName      = "harvester-app-data"
	PostgresSecretName = "kubeoptix-db"
	RuntimeSecretName  = "kubeoptix-configurations-runtime"
	StorageSecretName  = "kubeoptix-configurations-storage-key"
	DashboardConfigMap = "kubeoptix-dashboard-env"
	DashboardContainer = "dashboard"

	RuntimeTokenKey = "KUBEOPTIX_INTERNAL_RUNTIME_TOKEN"
	StorageKey      = "settings-key"

	DashboardServiceAccount = "kubeoptix-dashboard"
	DashboardOAuthSecret    = "kubeoptix-dashboard-oauth"
	DashboardTLSSecret      = "kubeoptix-dashboard-tls"
	DashboardOAuthContainer = "oauth-proxy"
	OAuthProxyImage         = "image-registry.openshift-image-registry.svc:5000/openshift/oauth-proxy:v4.4"
	AuthDelegatorRole       = "system:auth-delegator"

	DefaultStorageSize  = "20Gi"
	PostgresStorageSize = "10Gi"

	DefaultPostgresImage = "registry.redhat.io/rhel9/postgresql-18:9.8-1787043471"
	DefaultPostgresUser  = "kubeoptix"
	DefaultPostgresDB    = "kubeoptix"

	ReconcileInterval = 30
)

var ImageTag = "1.0.0"
