package corecatalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// Files generated from catalog.yaml + profiles.yaml (PR-06), next to those of generate.go: `make core-api-gen` writes
// them, `go test ./contracts/core-api` fails when one is stale.
const (
	// CLICatalogFile is what `webkit-plugin` knows of the contract without the Go module: the expansion of every
	// profile version (also the record that freezes released versions) and the risk of every core_read view.
	CLICatalogFile = "tools/webkit-plugin/capability-catalog.json"
	// WebCatalogFile gives the admin approval UI the risk and personal data of every core_read value (G13).
	WebCatalogFile = "web/packages/webkit-app/src/pages/admin/plugins/coreApiCatalog.gen.ts"
)

// cliCatalog is the content of CLICatalogFile.
type cliCatalog struct {
	Comment      string               `json:"_comment"`
	CoreRead     map[string]cliObject `json:"core_read"`
	Capabilities map[string]cliObject `json:"capabilities"`
	// DatasetsRead describes every core dataset (capabilities.datasets_read values), A8.
	DatasetsRead map[string]cliDataset `json:"datasets_read"`
	// Logical is the expansion of every logical capability (A7), frozen like a profile version.
	Logical     map[string]cliLogical  `json:"logical_capabilities"`
	Profiles    map[string]cliProfile  `json:"profiles"`
	Unsupported map[string]string      `json:"unsupported"`
	Bundles     map[string]cliBundleID `json:"bundles"`
	// Functions describes every core_api function (`webkit-plugin capabilities describe <function>`).
	Functions map[string]cliFunction `json:"functions"`
}

type cliObject struct {
	Risk         string   `json:"risk"`
	PersonalData []string `json:"personal_data"`
	Object       string   `json:"object,omitempty"` // capabilities: the core_api function that checks it
	Status       string   `json:"status"`
	Summary      string   `json:"summary,omitempty"`
	Columns      []string `json:"columns,omitempty"`   // core_read: the view's columns
	Functions    []string `json:"functions,omitempty"` // core_read: the read functions granted with the view
}

// cliFunction is one core_api function as `webkit-plugin capabilities describe` shows it.
type cliFunction struct {
	Capability   string   `json:"capability"`
	Risk         string   `json:"risk"`
	PersonalData []string `json:"personal_data"`
	Status       string   `json:"status"`
	Summary      string   `json:"summary"`
}

type cliDataset struct {
	Risk         string   `json:"risk"`
	PersonalData []string `json:"personal_data"`
	Permissions  []string `json:"permissions"`
	Scoped       bool     `json:"scoped"`
	Status       string   `json:"status"`
	Summary      string   `json:"summary"`
}

// cliLogical is a logical capability and the explicit capabilities it stands for (Catalog.ResolveLogical).
type cliLogical struct {
	Summary      string   `json:"summary"`
	Scope        string   `json:"scope"`
	Risk         string   `json:"risk"`
	Status       string   `json:"status"`
	CoreRead     []string `json:"core_read,omitempty"`
	Functions    []string `json:"functions,omitempty"` // read functions granted with the views (informational)
	DatasetsRead []string `json:"datasets_read,omitempty"`
}

type cliProfile struct {
	Summary string               `json:"summary"`
	MaxRisk string               `json:"max_risk"`
	Bundles map[string]cliGrants `json:"bundles"`
}

// cliGrants is the expansion of one bundle, in the field names of plugin.yaml.
type cliGrants struct {
	CoreRead     []string `json:"core_read,omitempty"`
	Notify       bool     `json:"notify,omitempty"`
	DatasetsRead []string `json:"datasets_read,omitempty"`
}

type cliBundleID struct {
	Summary string `json:"summary"`
	Risk    string `json:"risk"`
}

func (s *ProfileSet) cliCatalog(c *Catalog) cliCatalog {
	out := cliCatalog{
		Comment:      "Code generated from contracts/core-api/catalog.yaml and profiles.yaml by `make core-api-gen`; DO NOT EDIT.",
		CoreRead:     map[string]cliObject{},
		Capabilities: map[string]cliObject{},
		DatasetsRead: map[string]cliDataset{},
		Logical:      map[string]cliLogical{},
		Profiles:     map[string]cliProfile{},
		Unsupported:  map[string]string{},
		Bundles:      map[string]cliBundleID{},
		Functions:    map[string]cliFunction{},
	}
	readFns := map[string][]string{}
	for _, o := range c.Functions() {
		out.Functions[o.ID] = cliFunction{Capability: o.Capability, Risk: o.Risk, PersonalData: nonNilStrings(o.PersonalData),
			Status: o.Lifecycle.Status, Summary: o.Summary}
		if view, read := o.ReadView(); read {
			readFns[view] = append(readFns[view], o.ID)
		}
	}
	for _, o := range c.Views() {
		cols := make([]string, len(o.Columns))
		for i, col := range o.Columns {
			cols[i] = col.Name
		}
		out.CoreRead[o.ID] = cliObject{Risk: o.Risk, PersonalData: nonNilStrings(o.PersonalData), Status: o.Lifecycle.Status,
			Summary: o.Summary, Columns: cols, Functions: readFns[o.ID]}
	}
	for _, o := range c.Functions() {
		if _, read := o.ReadView(); read {
			continue // a read function goes with its view: its risk is the one of capabilities.core_read
		}
		out.Capabilities[o.Capability] = cliObject{Risk: o.Risk, PersonalData: nonNilStrings(o.PersonalData), Object: o.ID, Status: o.Lifecycle.Status,
			Summary: o.Summary}
	}
	for _, d := range c.Datasets {
		out.DatasetsRead[d.ID] = cliDataset{Risk: d.Risk, PersonalData: nonNilStrings(d.PersonalData), Permissions: d.Permissions,
			Scoped: d.Scoped, Status: d.Lifecycle.Status, Summary: d.Summary}
	}
	for _, l := range c.LogicalCapabilities {
		e, _ := c.ResolveLogical(l.ID) // validated: cannot fail
		out.Logical[l.ID] = cliLogical{Summary: l.Summary, Scope: l.Scope, Risk: c.LogicalRisk(l), Status: l.Lifecycle.Status,
			CoreRead: e.CoreRead, Functions: e.ReadFunctions, DatasetsRead: e.DatasetsRead}
	}
	for _, p := range s.Profiles {
		cp := cliProfile{Summary: p.Summary, MaxRisk: p.MaxRisk, Bundles: map[string]cliGrants{}}
		for _, b := range p.Bundles {
			cp.Bundles[b.ID] = cliGrants{CoreRead: b.CoreRead, Notify: b.Notify, DatasetsRead: b.DatasetsRead}
			out.Bundles[b.ID] = cliBundleID{Summary: b.Summary, Risk: b.Risk(c)}
		}
		out.Profiles[p.Ref()] = cp
	}
	for k, v := range s.Unsupported {
		out.Unsupported[k] = v
	}
	return out
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// CLICatalog is the content of CLICatalogFile (deterministic: struct field order, sorted map keys, 2-space indent).
func (s *ProfileSet) CLICatalog(c *Catalog) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(s.cliCatalog(c)) // maps of plain values: cannot fail
	return buf.Bytes()
}

// ProfilesFrozen lists the released profile versions of the committed CLICatalogFile (old) whose expansion s changes
// or drops (nil when none): a profile version never gains or loses rights (plan v2 §2.2, §10).
func (s *ProfileSet) ProfilesFrozen(c *Catalog, old []byte) ([]string, error) {
	if len(old) == 0 {
		return nil, nil
	}
	var prev struct {
		Profiles map[string]cliProfile `json:"profiles"`
		Logical  map[string]cliLogical `json:"logical_capabilities"`
	}
	if err := json.Unmarshal(old, &prev); err != nil {
		return nil, fmt.Errorf("%s: %w", CLICatalogFile, err)
	}
	cur := s.cliCatalog(c).Profiles
	var out []string
	for ref, p := range prev.Profiles {
		n, ok := cur[ref]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("profile %s removed: manifests that name it would stop parsing", ref))
		case !reflect.DeepEqual(normGrants(p.Bundles), normGrants(n.Bundles)):
			out = append(out, fmt.Sprintf("profile %s changes its bundles: a released profile version never changes, add a new version", ref))
		}
	}
	// a logical capability's expansion is released too: a changed mapping may widen the data a manifest is approved
	// for, so it is recorded only deliberately (and the manifests that use it are approved again)
	curL := s.cliCatalog(c).Logical
	for id, l := range prev.Logical {
		n, ok := curL[id]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("logical capability %s removed: deprecate it first (lifecycle.status: deprecated) and keep it resolvable for two minor releases", id))
		case !reflect.DeepEqual([3][]string{l.CoreRead, l.Functions, l.DatasetsRead}, [3][]string{n.CoreRead, n.Functions, n.DatasetsRead}):
			out = append(out, fmt.Sprintf("logical capability %s changes what it maps to: manifests using it must be approved again", id))
		}
	}
	sort.Strings(out)
	return out, nil
}

func normGrants(m map[string]cliGrants) map[string]string {
	out := map[string]string{}
	for k, g := range m {
		out[k] = Bundle{CoreRead: g.CoreRead, Notify: g.Notify, DatasetsRead: g.DatasetsRead}.grantKey()
	}
	return out
}

// WebCatalog is the content of WebCatalogFile.
func (c *Catalog) WebCatalog() []byte {
	var b strings.Builder
	b.WriteString("// Code generated from contracts/core-api/catalog.yaml by `make core-api-gen`; DO NOT EDIT.\n")
	b.WriteString("// Risk (plan v2 §3.3) and personal data of the core_api objects behind plugin capabilities, for the approval UI.\n\n")
	b.WriteString("export type CoreApiRisk = 'L0' | 'L1' | 'L2' | 'L3' | 'L4';\n\n")
	b.WriteString("export interface CoreApiObjectInfo {\n  risk: CoreApiRisk;\n  personalData: readonly string[];\n}\n\n")
	b.WriteString("/** capabilities.core_read: one entry per core_api view. */\n")
	b.WriteString("export const CORE_READ_CATALOG: Readonly<Record<string, CoreApiObjectInfo>> = {\n")
	for _, o := range c.Views() {
		fmt.Fprintf(&b, "  %s: { risk: '%s', personalData: [%s] },\n", o.ID, o.Risk, tsStrings(o.PersonalData))
	}
	b.WriteString("};\n\n")
	b.WriteString("/** capabilities.datasets_read: one entry per core dataset (the current actor's permission is checked on every query). */\n")
	b.WriteString("export const DATASETS_READ_CATALOG: Readonly<Record<string, CoreApiObjectInfo>> = {\n")
	for _, d := range c.Datasets {
		fmt.Fprintf(&b, "  '%s': { risk: '%s', personalData: [%s] },\n", d.ID, d.Risk, tsStrings(d.PersonalData))
	}
	b.WriteString("};\n\n")
	b.WriteString("/** Capabilities checked by a core_api function (capabilities.<key>), with the risk of that function. */\n")
	b.WriteString("export const CAPABILITY_FUNCTION_CATALOG: Readonly<Record<string, CoreApiObjectInfo>> = {\n")
	for _, o := range c.Functions() {
		if _, read := o.ReadView(); read {
			continue // keyed by core_read view in CORE_READ_CATALOG
		}
		fmt.Fprintf(&b, "  %s: { risk: '%s', personalData: [%s] },\n", o.Capability, o.Risk, tsStrings(o.PersonalData))
	}
	b.WriteString("};\n")
	return []byte(b.String())
}

func tsStrings(v []string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = "'" + s + "'"
	}
	return strings.Join(q, ", ")
}

var profileSchemaBlockRe = regexp.MustCompile(`(?s)\n    "capabilityProfile": \{\n.*?\n    \}`)

// PluginSchemaProfiles returns schema with $defs.capabilityProfile (the enum of plugin.yaml `profile`) regenerated
// from s. capabilities.use is a pattern, not an enum: an unknown or unsupported bundle is explained by the expansion
// (profiles.mjs, module.ParseManifest), which knows what to write instead.
func (s *ProfileSet) PluginSchemaProfiles(schema []byte) ([]byte, error) {
	def := struct {
		Description string   `json:"description"`
		Type        string   `json:"type"`
		Enum        []string `json:"enum"`
	}{"A capability profile <id>@<version> (contracts/core-api/profiles.yaml). Generated by `make core-api-gen`; do not edit.", "string", s.Refs()}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("    ", "  ")
	if err := enc.Encode(def); err != nil {
		return nil, err
	}
	block := "\n    \"capabilityProfile\": " + strings.TrimRight(buf.String(), "\n")
	loc := profileSchemaBlockRe.FindIndex(schema)
	if loc == nil {
		return nil, fmt.Errorf("%s: no $defs.capabilityProfile block to regenerate", PluginSchemaFile)
	}
	out := append(append(append([]byte{}, schema[:loc[0]]...), block...), schema[loc[1]:]...)
	if !json.Valid(out) {
		return nil, fmt.Errorf("%s: regenerated file is not valid JSON", PluginSchemaFile)
	}
	return out, nil
}
