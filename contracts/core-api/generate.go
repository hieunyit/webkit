package corecatalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Generated files (paths relative to the repository root). `go test ./contracts/core-api` fails when one of them
// differs from what the catalog generates; `make core-api-gen` rewrites them.
const (
	CompatibilityFile = "contracts/core-api/compatibility.yaml"
	PluginSchemaFile  = "tools/webkit-plugin/plugin.schema.json"
	DocsFile          = "docs/en/guides/plugin-isolation.md"
)

// Markers of the generated table in DocsFile.
const (
	DocsBegin = "<!-- core-api-catalog:begin (generated from contracts/core-api/catalog.yaml by `make core-api-gen`; do not edit) -->"
	DocsEnd   = "<!-- core-api-catalog:end -->"
)

// Snapshot is compatibility.yaml: the shape of every object a released build exposed, so a change that would break a
// plugin (a removal without deprecation, a changed or widened view, a changed signature) shows up as a failure of
// Compatible instead of a silent edit of catalog.yaml.
type Snapshot struct {
	Schema  string           `yaml:"schema"`
	Objects []SnapshotObject `yaml:"objects"`
}

// SnapshotObject is one object of a Snapshot. Shape is "<column> <type>" per column of a view, or "<arg> <type>" per
// argument of a function followed by "returns <type>" ("returns TABLE(<column> <type>, ...)" for RETURNS TABLE).
type SnapshotObject struct {
	ID      string   `yaml:"id"`
	Kind    string   `yaml:"kind"`
	Version int      `yaml:"version"`
	Status  string   `yaml:"status"`
	Grant   string   `yaml:"grant"`
	Risk    string   `yaml:"risk"`
	Shape   []string `yaml:"shape"`
}

// Snapshot is the compatibility snapshot of c.
func (c *Catalog) Snapshot() Snapshot {
	s := Snapshot{Schema: c.Schema}
	for _, o := range c.Objects {
		so := SnapshotObject{ID: o.ID, Kind: o.Kind, Version: o.Version, Status: o.Lifecycle.Status, Grant: o.Grant, Risk: o.Risk}
		if o.Kind == KindView {
			for _, col := range o.Columns {
				so.Shape = append(so.Shape, col.Name+" "+col.Type)
			}
		} else {
			for _, a := range o.Signature.Arguments {
				so.Shape = append(so.Shape, a.Name+" "+a.Type)
			}
			so.Shape = append(so.Shape, "returns "+o.ReturnsSQL())
		}
		s.Objects = append(s.Objects, so)
	}
	return s
}

// ParseSnapshot decodes compatibility.yaml.
func ParseSnapshot(raw []byte) (Snapshot, error) {
	var s Snapshot
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return Snapshot{}, fmt.Errorf("compatibility.yaml: %w", err)
	}
	return s, nil
}

// Render is the content of compatibility.yaml for s (deterministic: catalog order, fixed layout).
func (s Snapshot) Render() []byte {
	var b strings.Builder
	b.WriteString("# Code generated from contracts/core-api/catalog.yaml by `make core-api-gen`; DO NOT EDIT.\n")
	b.WriteString("# Compatibility snapshot of the core_api contract (plan v2 §10). `make core-api-gen` refuses to record a\n")
	b.WriteString("# breaking change (removal without deprecation, changed or widened view, changed signature, new version of an\n")
	b.WriteString("# existing id) unless WEBKIT_CORE_API_ALLOW_BREAKING=1; `make core-api-compat BASE=<ref>` checks the catalog\n")
	b.WriteString("# against the snapshot of another revision.\n")
	b.WriteString("schema: " + s.Schema + "\nobjects:\n")
	for _, o := range s.Objects {
		fmt.Fprintf(&b, "  - id: %s\n    kind: %s\n    version: %d\n    status: %s\n    grant: %s\n    risk: %s\n    shape:\n",
			o.ID, o.Kind, o.Version, o.Status, o.Grant, o.Risk)
		for _, sh := range o.Shape {
			b.WriteString("      - " + strconv.Quote(sh) + "\n")
		}
	}
	return []byte(b.String())
}

// Compatible lists the breaking changes from snapshot old to snapshot cur (nil when compatible). Additions are
// compatible; risk changes and a tightened grant (all_plugins -> capability, PR-04) are recorded in the snapshot
// (reviewed in the diff) but not breaking. Widening a grant back to every plugin role (-> all_plugins) is refused.
func Compatible(old, cur Snapshot) []string {
	var out []string
	byID := map[string]SnapshotObject{}
	for _, o := range cur.Objects {
		byID[o.ID] = o
	}
	for _, o := range old.Objects {
		n, ok := byID[o.ID]
		switch {
		case !ok && o.Status != StatusDeprecated:
			out = append(out, fmt.Sprintf("%s.%s removed without being deprecated first", old.Schema, o.ID))
		case !ok:
		case n.Kind != o.Kind:
			out = append(out, fmt.Sprintf("%s.%s changes kind %s -> %s", old.Schema, o.ID, o.Kind, n.Kind))
		case n.Version != o.Version:
			out = append(out, fmt.Sprintf("%s.%s changes version %d -> %d: a new version is a new object (%s_v%d)",
				old.Schema, o.ID, o.Version, n.Version, o.ID, n.Version))
		case strings.Join(n.Shape, "\n") != strings.Join(o.Shape, "\n"):
			out = append(out, fmt.Sprintf("%s.%s changes shape %v -> %v: never change or widen an existing object, add %s_v%d",
				old.Schema, o.ID, o.Shape, n.Shape, o.ID, o.Version+1))
		case n.Grant == GrantAllPlugins && o.Grant != GrantAllPlugins:
			out = append(out, fmt.Sprintf("%s.%s widens its grant %s -> %s: nothing in core_api is granted to every plugin role",
				old.Schema, o.ID, o.Grant, n.Grant))
		case o.Status == StatusStable && n.Status == StatusExperimental:
			out = append(out, fmt.Sprintf("%s.%s goes back from stable to experimental", old.Schema, o.ID))
		}
	}
	return out
}

var schemaBlockRe = regexp.MustCompile(`(?s)\n    "coreApiView": \{\n.*?\n    \}`)

// PluginSchema returns schema (the content of tools/webkit-plugin/plugin.schema.json) with $defs.coreApiView, the
// type of a capabilities.core_read entry, regenerated from c.
func (c *Catalog) PluginSchema(schema []byte) ([]byte, error) {
	var names []string
	for _, o := range c.Views() {
		names = append(names, o.ID)
	}
	def := struct {
		Description string   `json:"description"`
		Type        string   `json:"type"`
		Enum        []string `json:"enum"`
	}{"A core_api view (capabilities.core_read). Generated from contracts/core-api/catalog.yaml by `make core-api-gen`; do not edit.", "string", names}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("    ", "  ")
	if err := enc.Encode(def); err != nil {
		return nil, err
	}
	block := "\n    \"coreApiView\": " + strings.TrimRight(buf.String(), "\n")
	loc := schemaBlockRe.FindIndex(schema)
	if loc == nil {
		return nil, fmt.Errorf("%s: no $defs.coreApiView block to regenerate", PluginSchemaFile)
	}
	out := append(append(append([]byte{}, schema[:loc[0]]...), block...), schema[loc[1]:]...)
	if !json.Valid(out) {
		return nil, fmt.Errorf("%s: regenerated file is not valid JSON", PluginSchemaFile)
	}
	return out, nil
}

// Docs returns doc (the content of docs/en/guides/plugin-isolation.md) with the table between DocsBegin and DocsEnd
// regenerated from c.
func (c *Catalog) Docs(doc []byte) ([]byte, error) {
	s := string(doc)
	i, j := strings.Index(s, DocsBegin), strings.Index(s, DocsEnd)
	if i < 0 || j < i {
		return nil, fmt.Errorf("%s: markers of the generated core_api table not found", DocsFile)
	}
	return []byte(s[:i+len(DocsBegin)] + "\n" + c.docsTable() + s[j:]), nil
}

func (c *Catalog) docsTable() string {
	var b strings.Builder
	views, funcs := c.Views(), c.Functions()
	fmt.Fprintf(&b, "\n%d views and %d functions (source: `contracts/core-api/catalog.yaml`; risk levels L1 (lowest) to L3).\n\n",
		len(views), len(funcs))
	b.WriteString("**Views** (all `security_barrier`, revoked from PUBLIC, `SELECT` granted only when listed in `core_read`, rows\n")
	b.WriteString("gated by `core.plugin_may_read('<view>')`):\n\n")
	b.WriteString("| View | Columns | Risk | Personal data | Disabled, tripped or pending plugin | Status |\n|---|---|---|---|---|---|\n")
	for _, o := range views {
		var cols []string
		for _, col := range o.Columns {
			cols = append(cols, col.Name+" "+col.Type)
		}
		state := "rows (data obligations)"
		if o.RequiresActive {
			state = "no rows (needs enabled + active)"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", o.ID, strings.Join(cols, ", "), o.Risk, personal(o), state, o.Lifecycle.Status)
	}
	b.WriteString("\n**Functions** (`SECURITY DEFINER`, `search_path = pg_catalog, pg_temp`, revoked from PUBLIC; `EXECUTE` granted\n")
	b.WriteString("only when the approved manifest gives the capability in *Checks* a non-empty value, and the function checks it again):\n\n")
	b.WriteString("| Function | Returns | Checks | Risk | Disabled, tripped or pending plugin | Status |\n|---|---|---|---|---|---|\n")
	for _, o := range funcs {
		state := "allowed (within the approval)"
		if o.RequiresActive {
			state = "refused (needs enabled + active)"
		}
		checks := "`capabilities." + o.Capability + "`"
		if view, ok := o.ReadView(); ok {
			checks = "`capabilities.core_read` has `" + view + "` (`core.plugin_may_read`)"
			if !o.RequiresActive {
				state = "allowed (data obligation of the view)"
			}
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", o.SQLSignature(), o.ReturnsSQL(), checks, o.Risk, state, o.Lifecycle.Status)
	}
	b.WriteString("\n")
	return b.String()
}

func personal(o Object) string {
	if len(o.PersonalData) == 0 {
		return "none"
	}
	return strings.Join(o.PersonalData, ", ")
}
