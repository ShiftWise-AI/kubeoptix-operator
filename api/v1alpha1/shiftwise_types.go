package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DefaultTargetNamespace is the OpenShift project used for KubeOptix components.
const DefaultTargetNamespace = "shiftwise-ai"

// ShiftWiseSpec defines the desired state of a ShiftWise platform instance.
type ShiftWiseSpec struct {
	// TimeZone sets the IANA time zone used by all application containers.
	// Invalid names are reported in status without replacing the last valid workloads.
	// +kubebuilder:default="America/Sao_Paulo"
	// +kubebuilder:validation:MinLength=1
	TimeZone string `json:"timeZone,omitempty"`

	// Storage configures the shared PVC used by Harvester, Analyzer, Core AI and Reporter.
	Storage StorageSpec `json:"storage,omitempty"`

	// Analyzer configures the kubeoptix-analyzer workload.
	Analyzer AnalyzerSpec `json:"analyzer,omitempty"`

	// Resources optionally overrides CPU and memory requests and limits per container.
	Resources *ResourcesSpec `json:"resources,omitempty"`
}

// AnalyzerSpec configures the Analyzer workload.
type AnalyzerSpec struct {
	// LLMTimeoutSeconds sets the HTTP timeout for Analyzer calls to an LLM provider.
	// +kubebuilder:default=180
	// +kubebuilder:validation:Minimum=1
	LLMTimeoutSeconds int32 `json:"llmTimeoutSeconds,omitempty"`
}

// StorageSpec configures the shared data volume.
type StorageSpec struct {
	ExistingClaim string `json:"existingClaim,omitempty"`
	Name          string `json:"name,omitempty"`
	// Size is a positive Kubernetes quantity (for example, 20Gi). Omit or leave empty to use the default.
	// +kubebuilder:validation:Pattern=`^(\+?([0-9]*[1-9][0-9]*(\.[0-9]*)?|[0-9]*\.[0-9]*[1-9][0-9]*)([eE][+-]?[0-9]+|[numkMGTPE]|[KMGTPE]i)?)?$`
	Size             string   `json:"size,omitempty"`
	StorageClassName string   `json:"storageClassName,omitempty"`
	AccessModes      []string `json:"accessModes,omitempty"`
}

// ResourcesSpec configures resources for each application and auxiliary container.
type ResourcesSpec struct {
	Harvester      *ContainerResourceSpec `json:"harvester,omitempty"`
	Analyzer       *ContainerResourceSpec `json:"analyzer,omitempty"`
	Configurations *ContainerResourceSpec `json:"configurations,omitempty"`
	CoreAI         *ContainerResourceSpec `json:"coreAI,omitempty"`
	Dashboard      *ContainerResourceSpec `json:"dashboard,omitempty"`
	OAuthProxy     *ContainerResourceSpec `json:"oauthProxy,omitempty"`
	Reporter       *ContainerResourceSpec `json:"reporter,omitempty"`
	Postgres       *ContainerResourceSpec `json:"postgres,omitempty"`
}

// ContainerResourceSpec configures requests and limits for one container.
type ContainerResourceSpec struct {
	Requests ResourceRequestSpec `json:"requests,omitempty"`
	Limits   ResourceLimitSpec   `json:"limits,omitempty"`
}

// ResourceRequestSpec accepts positive Kubernetes CPU and memory quantities.
type ResourceRequestSpec struct {
	// +kubebuilder:validation:Pattern=`^(\+?([0-9]*[1-9][0-9]*(\.[0-9]*)?|[0-9]*\.[0-9]*[1-9][0-9]*)([eE][+-]?[0-9]+|[numkMGTPE]|[KMGTPE]i)?)$`
	CPU *string `json:"cpu,omitempty"`

	// +kubebuilder:validation:Pattern=`^(\+?([0-9]*[1-9][0-9]*(\.[0-9]*)?|[0-9]*\.[0-9]*[1-9][0-9]*)([eE][+-]?[0-9]+|[numkMGTPE]|[KMGTPE]i)?)$`
	Memory *string `json:"memory,omitempty"`
}

// ResourceLimitSpec accepts positive Kubernetes quantities or an empty value to remove a default limit.
type ResourceLimitSpec struct {
	// +kubebuilder:validation:Pattern=`^$|^(\+?([0-9]*[1-9][0-9]*(\.[0-9]*)?|[0-9]*\.[0-9]*[1-9][0-9]*)([eE][+-]?[0-9]+|[numkMGTPE]|[KMGTPE]i)?)$`
	CPU *string `json:"cpu,omitempty"`

	// +kubebuilder:validation:Pattern=`^$|^(\+?([0-9]*[1-9][0-9]*(\.[0-9]*)?|[0-9]*\.[0-9]*[1-9][0-9]*)([eE][+-]?[0-9]+|[numkMGTPE]|[KMGTPE]i)?)$`
	Memory *string `json:"memory,omitempty"`
}

// Namespace returns the operand project (always shiftwise-ai).
func (s ShiftWiseSpec) Namespace() string {
	return DefaultTargetNamespace
}

// ShiftWiseStatus defines the observed state of ShiftWise.
type ShiftWiseStatus struct {
	// Phase is a high-level summary: Pending, Initializing, Progressing, Ready or Error.
	// +kubebuilder:validation:Enum=Pending;Initializing;Progressing;Ready;Error
	Phase string `json:"phase,omitempty"`

	// ReadyComponents is a ready/desired count such as "4/6".
	ReadyComponents string `json:"readyComponents,omitempty"`

	// ObservedGeneration is the last reconciled metadata.generation.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Message is a human-readable reconciliation note.
	Message string `json:"message,omitempty"`

	// Conditions follow Kubernetes conventional status conditions.
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=sw,scope=Namespaced,categories=shiftwise
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.readyComponents"
// +kubebuilder:printcolumn:name="Storage",type=string,JSONPath=".spec.storage.size"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// ShiftWise is the Schema for the shiftwises API.
type ShiftWise struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ShiftWiseSpec   `json:"spec,omitempty"`
	Status ShiftWiseStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ShiftWiseList contains a list of ShiftWise.
type ShiftWiseList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ShiftWise `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ShiftWise{}, &ShiftWiseList{})
}
