// Package corecatalog is the typed registry of the core_api contract: contracts/core-api/catalog.yaml, embedded at
// build time and parsed once. It is the single list of the views and functions a plugin role can reach in schema
// core_api (plan v2 §3.2). pluginiso (provisioning), module.PluginManifest.Validate (core_read names) and the
// generated files (compatibility.yaml, the core_read enum of tools/webkit-plugin/plugin.schema.json, the table in
// docs/guides/plugin-isolation.md) derive from it; the DB contract test of pluginiso checks it against the migrated
// schema. It describes the migrations, it never generates or runs SQL.
package corecatalog

import (
	"bytes"
	_ "embed" // catalog.yaml
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed catalog.yaml
var rawCatalog []byte

// Schema is the PostgreSQL schema of every catalog object.
const Schema = "core_api"

// Object kinds.
const (
	KindView     = "view"
	KindFunction = "function"
)

// Grant modes: how pluginiso.Provision and core.plugin_core_api_apply grant the SQL privilege of an object to a
// plugin role. Every mode is per plugin; nothing in core_api is granted to every plugin role.
const (
	GrantCoreRead   = "core_read"  // SELECT only when the manifest lists the view in core_read; rows only when approved
	GrantCapability = "capability" // EXECUTE only when the manifest and the approval give the function's capability
	// GrantAllPlugins (EXECUTE to every plugin role whatever its manifest) was the mode of the four functions up to
	// catalog PR-04. It is no longer a valid catalog value; Compatible reports a move back to it as breaking.
	GrantAllPlugins = "all_plugins"
)

// FunctionCapabilities are the manifest capabilities a function entry may name (grant: capability). Each maps to a
// field of the manifest (module.Capabilities) and to core.core_api_function_capability in the migrations; a new kind of
// function needs a new entry here, in pluginiso (Grants.HasCapability) and in that SQL function, never a default grant.
// A read function may also name "core_read:<view>" (ReadCapabilityPrefix): it returns the rows of that catalog view,
// EXECUTE follows the approved capabilities.core_read entry of the view (no manifest field of its own), and it gates
// its caller with core.plugin_may_read('<view>') like the view.
var FunctionCapabilities = []string{"audit_actions", "events_publish", "jobs", "notify"}

// ReadCapabilityPrefix is the capability prefix of a read function ("core_read:<view>").
const ReadCapabilityPrefix = "core_read:"

// ReturnsTable is Signature.Returns of a set-returning function (RETURNS TABLE); Signature.Columns lists its columns.
const ReturnsTable = "table"

// Lifecycle statuses (plan v2 §10). A removed object is no longer in the catalog; compatibility.yaml keeps the
// history that makes a removal visible.
const (
	StatusExperimental = "experimental"
	StatusStable       = "stable"
	StatusDeprecated   = "deprecated"
)

// Catalog is the parsed catalog.yaml.
type Catalog struct {
	CatalogVersion int      `yaml:"catalog_version"`
	Schema         string   `yaml:"schema"`
	Objects        []Object `yaml:"objects"`
}

// Object is one view or function of schema core_api.
type Object struct {
	ID             string     `yaml:"id"`
	Kind           string     `yaml:"kind"`
	Version        int        `yaml:"version"`
	Summary        string     `yaml:"summary"`
	Columns        []Column   `yaml:"columns"`   // views
	Signature      *Signature `yaml:"signature"` // functions
	Capability     string     `yaml:"capability"`
	Grant          string     `yaml:"grant"`
	Guard          string     `yaml:"guard"`
	Risk           string     `yaml:"risk"`
	PersonalData   []string   `yaml:"personal_data"`
	Obligation     bool       `yaml:"obligation"`
	RequiresActive bool       `yaml:"requires_active"`
	Lifecycle      Lifecycle  `yaml:"lifecycle"`
	IntroducedIn   string     `yaml:"introduced_in"`
	DefinedIn      string     `yaml:"defined_in"`
}

// Column is a view column; Type is the SQL type as the migrations spell it (timestamptz, citext...).
type Column struct {
	Name string `yaml:"name"`
	Type string `yaml:"type"`
}

// Signature is the argument list and return type of a function. Returns "table" (ReturnsTable) is RETURNS TABLE with
// Columns, in order.
type Signature struct {
	Arguments []Column `yaml:"arguments"`
	Returns   string   `yaml:"returns"`
	Columns   []Column `yaml:"columns,omitempty"`
}

// Lifecycle is the status of an object (plan v2 §10).
type Lifecycle struct {
	Status      string `yaml:"status"`
	Replacement string `yaml:"replacement,omitempty"`
}

var (
	identRe     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	typeRe      = regexp.MustCompile(`^[a-z][a-z0-9_ ]*$`)
	riskRe      = regexp.MustCompile(`^L[0-4]$`)
	migrationRe = regexp.MustCompile(`^[0-9]{12}_[a-z0-9_]+\.sql$`)
)

// PersonalDataKinds is the closed set of personal_data values; catalog.schema.json carries the same enum
// (TestPR03_catalogMatchesItsSchema and TestCoreAPIPersonalDataMatchesSchema keep both in step).
var PersonalDataKinds = []string{"name", "email", "membership"}

// Parse decodes and validates a catalog strictly (unknown keys are errors).
func Parse(raw []byte) (*Catalog, error) {
	var c Catalog
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("core-api catalog: %w", err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Catalog) validate() error {
	var errs []error
	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf("core-api catalog: "+f, a...)) }
	if c.CatalogVersion != 1 {
		bad("catalog_version %d is not supported", c.CatalogVersion)
	}
	if c.Schema != Schema {
		bad("schema %q must be %s", c.Schema, Schema)
	}
	if len(c.Objects) == 0 {
		bad("no objects")
	}
	seen := map[string]bool{}
	for _, o := range c.Objects {
		at := o.ID
		if !identRe.MatchString(o.ID) {
			bad("invalid id %q", o.ID)
		}
		if seen[o.ID] {
			bad("%s: duplicate id", at)
		}
		seen[o.ID] = true
		if o.Version < 1 {
			bad("%s: version must be >= 1", at)
		}
		if strings.TrimSpace(o.Summary) == "" {
			bad("%s: summary is required", at)
		}
		if !riskRe.MatchString(o.Risk) {
			bad("%s: risk %q must be L0..L4", at, o.Risk)
		}
		if !slices.Contains([]string{StatusExperimental, StatusStable, StatusDeprecated}, o.Lifecycle.Status) {
			bad("%s: lifecycle.status %q must be experimental, stable or deprecated", at, o.Lifecycle.Status)
		}
		if o.Lifecycle.Status == StatusDeprecated && o.Lifecycle.Replacement == "" {
			bad("%s: a deprecated object needs lifecycle.replacement", at)
		}
		if o.PersonalData == nil {
			bad("%s: personal_data is required ([] for none)", at)
		}
		seenPD := map[string]bool{}
		for _, pd := range o.PersonalData {
			if !slices.Contains(PersonalDataKinds, pd) {
				bad("%s: personal_data %q must be one of %s", at, pd, strings.Join(PersonalDataKinds, ", "))
			}
			if seenPD[pd] {
				bad("%s: personal_data %q is listed twice", at, pd)
			}
			seenPD[pd] = true
		}
		for _, m := range []string{o.IntroducedIn, o.DefinedIn} {
			if !migrationRe.MatchString(m) {
				bad("%s: %q is not a core migration file name", at, m)
			}
		}
		switch o.Kind {
		case KindView:
			if len(o.Columns) == 0 || o.Signature != nil {
				bad("%s: a view has columns and no signature", at)
			}
			checkCols(bad, at+" columns", o.Columns)
			if o.Capability != "core_read:"+o.ID {
				bad("%s: capability %q must be core_read:%s", at, o.Capability, o.ID)
			}
			if o.Grant != GrantCoreRead || o.Guard != "core.plugin_may_read" {
				bad("%s: a view has grant core_read and guard core.plugin_may_read", at)
			}
			if o.Obligation == o.RequiresActive {
				// core.plugin_may_read: a view outside the obligation list needs the plugin enabled and active
				bad("%s: requires_active must be the opposite of obligation for a view", at)
			}
		case KindFunction:
			if o.Signature == nil || len(o.Columns) != 0 {
				bad("%s: a function has a signature and no columns", at)
				continue
			}
			checkCols(bad, at+" arguments", o.Signature.Arguments)
			if !typeRe.MatchString(o.Signature.Returns) {
				bad("%s: invalid return type %q", at, o.Signature.Returns)
			}
			if (o.Signature.Returns == ReturnsTable) != (len(o.Signature.Columns) > 0) {
				bad("%s: returns table needs signature.columns, and only it", at)
			}
			checkCols(bad, at+" result columns", o.Signature.Columns)
			guard := "core.plugin_caller"
			if view, ok := o.ReadView(); ok {
				guard = "core.plugin_may_read"
				if v, found := c.Lookup(view); !found || v.Kind != KindView {
					bad("%s: capability %q must name a catalog view", at, o.Capability)
				} else if o.RequiresActive == v.Obligation {
					// the function gates with core.plugin_may_read('<view>'): the view's lifecycle
					bad("%s: requires_active must be the opposite of the obligation of view %s", at, view)
				}
			} else if !slices.Contains(FunctionCapabilities, o.Capability) {
				bad("%s: capability %q must name the manifest capability the function checks (%v or %s<view>)", at, o.Capability, FunctionCapabilities, ReadCapabilityPrefix)
			}
			if o.Grant != GrantCapability || o.Guard != guard {
				bad("%s: a function has grant capability and guard %s (never all_plugins)", at, guard)
			}
			if o.Obligation {
				bad("%s: obligation applies to views only", at)
			}
		default:
			bad("%s: kind %q must be view or function", at, o.Kind)
		}
	}
	return errors.Join(errs...)
}

func checkCols(bad func(string, ...any), at string, cols []Column) {
	seen := map[string]bool{}
	for _, c := range cols {
		if !identRe.MatchString(c.Name) || seen[c.Name] {
			bad("%s: invalid or duplicate name %q", at, c.Name)
		}
		seen[c.Name] = true
		if !typeRe.MatchString(c.Type) {
			bad("%s: %s: invalid type %q", at, c.Name, c.Type)
		}
	}
}

var defaultCatalog = mustParse()

func mustParse() *Catalog {
	c, err := Parse(rawCatalog)
	if err != nil { // the embedded file is checked by this package's tests: unreachable in a tested build
		panic(err)
	}
	return c
}

// Default is the embedded catalog. Callers must not modify it.
func Default() *Catalog { return defaultCatalog }

// Raw is the embedded catalog.yaml.
func Raw() []byte { return slices.Clone(rawCatalog) }

// Lookup returns the object id.
func (c *Catalog) Lookup(id string) (Object, bool) {
	for _, o := range c.Objects {
		if o.ID == id {
			return o, true
		}
	}
	return Object{}, false
}

func (c *Catalog) ofKind(kind string) []Object {
	var out []Object
	for _, o := range c.Objects {
		if o.Kind == kind {
			out = append(out, o)
		}
	}
	return out
}

// Views are the views, in catalog order.
func (c *Catalog) Views() []Object { return c.ofKind(KindView) }

// Functions are the functions, in catalog order.
func (c *Catalog) Functions() []Object { return c.ofKind(KindFunction) }

// ViewNames are the ids of the views a manifest may declare in capabilities.core_read, in catalog order.
func ViewNames() []string {
	var out []string
	for _, o := range defaultCatalog.Views() {
		out = append(out, o.ID)
	}
	return out
}

// IsView reports whether name is a core_api view of the catalog (a valid capabilities.core_read entry).
func IsView(name string) bool {
	o, ok := defaultCatalog.Lookup(name)
	return ok && o.Kind == KindView
}

// ReadView is the view of a read function's capability "core_read:<view>".
func (o Object) ReadView() (string, bool) {
	if o.Kind != KindFunction {
		return "", false
	}
	return strings.CutPrefix(o.Capability, ReadCapabilityPrefix)
}

// ReturnsSQL is the return type as PostgreSQL's pg_get_function_result spells it for a RETURNS TABLE function
// ("TABLE(id uuid, ...)", catalog type names), otherwise Signature.Returns.
func (o Object) ReturnsSQL() string {
	if o.Signature == nil {
		return ""
	}
	if o.Signature.Returns != ReturnsTable {
		return o.Signature.Returns
	}
	cols := make([]string, len(o.Signature.Columns))
	for i, c := range o.Signature.Columns {
		cols[i] = c.Name + " " + c.Type
	}
	return "TABLE(" + strings.Join(cols, ", ") + ")"
}

// FunctionSignatures are "core_api.<id>(<type>, ...)" of every catalog function, in catalog order. pluginiso.Provision
// grants EXECUTE on one of them only to a plugin role whose manifest gives its capability (grant: capability).
func FunctionSignatures() []string {
	var out []string
	for _, o := range defaultCatalog.Functions() {
		out = append(out, o.SQLSignature())
	}
	return out
}

// SQLSignature is "core_api.<id>(<type>, <type>, ...)" (functions only), the argument types as catalog.yaml spells
// them.
func (o Object) SQLSignature() string {
	if o.Signature == nil {
		return ""
	}
	types := make([]string, len(o.Signature.Arguments))
	for i, a := range o.Signature.Arguments {
		types[i] = a.Type
	}
	return Schema + "." + o.ID + "(" + strings.Join(types, ", ") + ")"
}
