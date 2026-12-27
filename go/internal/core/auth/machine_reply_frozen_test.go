package auth

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/api"
)

// machineCredentialMembers is the frozen reply of the machine credential exchange (enrollment and renewal). Runners
// decode it strictly: a member added here stops every deployed runner from enrolling and renewing. A new member goes
// only behind a version or capability the request sends (docs/architecture/human-transaction-authorization.md).
var machineCredentialMembers = []string{"certificate_pem", "env", "expires_at", "generation", "scope_id", "token"}

func TestMachineCredentialReplyFrozen(t *testing.T) {
	var got []string
	rt := reflect.TypeFor[machineResponse]()
	for i := range rt.NumField() {
		name, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" {
			t.Fatalf("machineResponse.%s has no JSON name", rt.Field(i).Name)
		}
		got = append(got, name)
	}
	slices.Sort(got)
	if !slices.Equal(got, machineCredentialMembers) {
		t.Fatalf("machineResponse members %v, frozen %v: a new member needs a version or capability in the request", got, machineCredentialMembers)
	}

	var spec struct {
		Components struct {
			Schemas map[string]struct {
				AdditionalProperties any            `yaml:"additionalProperties"`
				Required             []string       `yaml:"required"`
				Properties           map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(api.CoreSpec, &spec); err != nil {
		t.Fatal(err)
	}
	s, ok := spec.Components.Schemas["MachineCredential"]
	if !ok {
		t.Fatal("api/core.openapi.yaml has no MachineCredential schema")
	}
	props := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		props = append(props, k)
	}
	slices.Sort(props)
	required := slices.Sorted(slices.Values(s.Required))
	if !slices.Equal(props, machineCredentialMembers) || !slices.Equal(required, machineCredentialMembers) {
		t.Fatalf("MachineCredential properties %v, required %v, frozen %v", props, required, machineCredentialMembers)
	}
	if s.AdditionalProperties != false {
		t.Fatal("MachineCredential must keep additionalProperties: false")
	}
}
