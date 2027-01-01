package v1alpha1

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/yaml"
	sigsyaml "sigs.k8s.io/yaml"
)

func TestResourceSchemaIsOptionalAndValidatesQuantities(t *testing.T) {
	for _, path := range []string{
		"../../config/crd/bases/shiftwise.ai_shiftwises.yaml",
		"../../bundle/manifests/shiftwise.ai_shiftwises.yaml",
		"../../config/manifests/shiftwise-operator.yaml",
	} {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			decoder := yaml.NewYAMLOrJSONDecoder(strings.NewReader(string(data)), 4096)
			var crd apiextensionsv1.CustomResourceDefinition
			for crd.Kind == "" {
				if err := decoder.Decode(&crd); err != nil {
					t.Fatal(err)
				}
			}
			spec := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"]
			for _, required := range spec.Required {
				if required == "resources" {
					t.Fatal("resources must remain optional for existing instances")
				}
			}
			resources := spec.Properties["resources"]
			if resources.Default != nil {
				t.Fatal("resources must not be defaulted into the CR")
			}
			for _, container := range []string{"harvester", "analyzer", "configurations", "coreAI", "dashboard", "oauthProxy", "reporter", "postgres"} {
				containerSchema := resources.Properties[container]
				if containerSchema.Type != "object" {
					t.Fatalf("%s schema is missing", container)
				}
				for _, kind := range []string{"requests", "limits"} {
					quantities := containerSchema.Properties[kind]
					for _, dimension := range []string{"cpu", "memory"} {
						field := quantities.Properties[dimension]
						pattern := field.Pattern
						if pattern == "" {
							t.Fatalf("%s.%s.%s has no quantity validation", container, kind, dimension)
						}
						re := regexp.MustCompile(pattern)
						for _, valid := range []string{"500m", "1", "1.5", "1Gi", "1e3"} {
							if !re.MatchString(valid) {
								t.Errorf("%s.%s.%s rejects valid quantity %q", container, kind, dimension, valid)
							}
							quantity, err := resource.ParseQuantity(valid)
							if err != nil || quantity.Sign() <= 0 {
								t.Fatalf("invalid test quantity %q: %v", valid, err)
							}
						}
						if kind == "limits" && !re.MatchString("") {
							t.Errorf("%s.limits.%s must allow an explicit empty value to remove the default", container, dimension)
						}
						if kind == "requests" && re.MatchString("") {
							t.Errorf("%s.requests.%s must reject an explicit empty value", container, dimension)
						}
						for _, invalid := range []string{"invalid", "0", "-1", " 1Gi", "1GiB"} {
							if invalid == "" && kind == "limits" {
								continue
							}
							if re.MatchString(invalid) {
								t.Errorf("%s.%s.%s accepts invalid value %q", container, kind, dimension, invalid)
							}
						}
						if field.Default != nil {
							t.Errorf("%s.%s.%s has a default that would materialize overrides", container, kind, dimension)
						}
					}
				}
			}
		})
	}
}

func TestResourceOverridesSurviveSerializationAndDeepCopy(t *testing.T) {
	empty := ""
	cpu := "750m"
	original := &ShiftWise{
		Spec: ShiftWiseSpec{
			Resources: &ResourcesSpec{
				Harvester: &ContainerResourceSpec{
					Requests: ResourceRequestSpec{CPU: &cpu},
					Limits:   ResourceLimitSpec{Memory: &empty},
				},
			},
		},
	}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var restored ShiftWise
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	copy := restored.DeepCopy()
	if copy.Spec.Resources == nil || copy.Spec.Resources.Harvester == nil ||
		*copy.Spec.Resources.Harvester.Requests.CPU != cpu ||
		*copy.Spec.Resources.Harvester.Limits.Memory != "" {
		t.Fatalf("resource overrides did not survive serialization and deep copy: %s", data)
	}
	*copy.Spec.Resources.Harvester.Requests.CPU = "1"
	if *restored.Spec.Resources.Harvester.Requests.CPU != cpu {
		t.Fatal("deep copy shares resource pointers with the source")
	}
}

func TestOLMCreationFormContainsResourceDefaults(t *testing.T) {
	for _, path := range []string{
		"../../config/manifests/bases/shiftwise-operator.clusterserviceversion.yaml",
		"../../bundle/manifests/shiftwise-operator.v1.0.2.clusterserviceversion.yaml",
	} {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var csv struct {
				Metadata struct {
					Annotations map[string]string `json:"annotations"`
				} `json:"metadata"`
				Spec struct {
					CRDs struct {
						Owned []struct {
							SpecDescriptors []struct {
								Path string `json:"path"`
							} `json:"specDescriptors"`
						} `json:"owned"`
					} `json:"customresourcedefinitions"`
				} `json:"spec"`
			}
			if err := sigsyaml.Unmarshal(data, &csv); err != nil {
				t.Fatal(err)
			}
			descriptors := map[string]bool{}
			for _, owned := range csv.Spec.CRDs.Owned {
				for _, descriptor := range owned.SpecDescriptors {
					descriptors[descriptor.Path] = true
				}
			}
			var examples []struct {
				Spec struct {
					Resources map[string]struct {
						Requests map[string]string `json:"requests"`
						Limits   map[string]string `json:"limits"`
					} `json:"resources"`
				} `json:"spec"`
			}
			if err := json.Unmarshal([]byte(csv.Metadata.Annotations["alm-examples"]), &examples); err != nil {
				t.Fatal(err)
			}
			if len(examples) != 1 {
				t.Fatalf("alm-examples = %d, want 1", len(examples))
			}
			for container, defaults := range map[string][4]string{
				"harvester":      {"500m", "1Gi", "2000m", "4Gi"},
				"analyzer":       {"250m", "512Mi", "1000m", "2Gi"},
				"configurations": {"100m", "256Mi", "", "768Mi"},
				"coreAI":         {"500m", "1Gi", "2000m", "4Gi"},
				"dashboard":      {"50m", "64Mi", "500m", "256Mi"},
				"oauthProxy":     {"50m", "64Mi", "200m", "128Mi"},
				"reporter":       {"500m", "1Gi", "2000m", "4Gi"},
				"postgres":       {"100m", "256Mi", "", "512Mi"},
			} {
				example := examples[0].Spec.Resources[container]
				if example.Requests["cpu"] != defaults[0] || example.Requests["memory"] != defaults[1] ||
					example.Limits["cpu"] != defaults[2] || example.Limits["memory"] != defaults[3] {
					t.Errorf("%s creation defaults = %v, want %v", container, example, defaults)
				}
				if defaults[2] == "" {
					if _, present := example.Limits["cpu"]; present {
						t.Errorf("%s creation example materializes an absent CPU limit", container)
					}
				}
				for _, field := range []string{
					"requests.cpu", "requests.memory", "limits.cpu", "limits.memory",
				} {
					path := "resources." + container + "." + field
					if !descriptors[path] {
						t.Errorf("missing OLM spec descriptor %s", path)
					}
				}
			}
		})
	}
}
