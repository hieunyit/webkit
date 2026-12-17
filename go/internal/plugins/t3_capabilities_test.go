package plugins

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/api/coreapi"
	"github.com/hieunyit/webkit/go/module"
)

// jsonShape lists every JSON leaf path of a struct type ("egress[].host").
func jsonShape(t reflect.Type, prefix string) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		if t.Kind() == reflect.Slice {
			prefix += "[]"
		}
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return []string{prefix}
	}
	var out []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		out = append(out, jsonShape(t.Field(i).Type, strings.TrimPrefix(prefix+"."+name, "."))...)
	}
	slices.Sort(out)
	return out
}

// TestT_3_CapabilitiesMatchSpec (EXTERNAL-7 item 5.4): module.Capabilities, the OpenAPI schema PluginCapabilities (its
// generated model) and the plugin.yaml schema of the CLI list the same capabilities, nested fields included. The
// approval screen is checked against the same spec by web/packages/webkit-app/src/t3.capabilities.test.tsx.
func TestT_3_CapabilitiesMatchSpec(t *testing.T) {
	goShape := jsonShape(reflect.TypeFor[module.Capabilities](), "")
	if spec := jsonShape(reflect.TypeFor[coreapi.PluginCapabilities](), ""); !slices.Equal(goShape, spec) {
		t.Errorf("module.Capabilities and PluginCapabilities in api/core.openapi.yaml differ (run make gen-api after a spec change)\n go:   %v\n spec: %v", goShape, spec)
	}

	raw, err := os.ReadFile("../../../tools/webkit-plugin/plugin.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Properties struct {
			Capabilities struct {
				Properties map[string]any `json:"properties"`
			} `json:"capabilities"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var cli, top []string
	for k := range doc.Properties.Capabilities.Properties {
		cli = append(cli, k)
	}
	// the CLI schema describes plugin.yaml: compare the yaml names (capabilities.use is yaml-only, json:"-", PR-06)
	typ := reflect.TypeFor[module.Capabilities]()
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("yaml"), ",")
		top = append(top, name)
	}
	slices.Sort(cli)
	slices.Sort(top)
	if !slices.Equal(cli, top) {
		t.Errorf("plugin.schema.json and module.Capabilities differ\n schema: %v\n go:     %v", cli, top)
	}
}
