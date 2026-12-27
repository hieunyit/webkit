// Package corecatalog is the typed registry of the core_api contract: contracts/core-api/catalog.yaml, embedded at
// build time and parsed once. It is the single list of the views and functions a plugin role can reach in schema
// core_api (plan v2 §3.2). pluginiso (provisioning), module.PluginManifest.Validate (core_read names) and the
// generated files (compatibility.yaml, the core_read enum of tools/webkit-plugin/plugin.schema.json, the table in
// docs/en/guides/plugin-isolation.md) derive from it; the DB contract test of pluginiso checks it against the migrated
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
// field of the manifest (module.Capabilities) and to core.core_api_function_grants in the migrations; a new kind of
// function needs a new entry here, in pluginiso (Grants.HasCapability) and in that SQL function, never a default grant.
// A read function may also name "core_read:<view>" (ReadCapabilityPrefix): it returns the rows of that catalog view,
// EXECUTE follows the approved capabilities.core_read entry of the view (no manifest field of its own), and it gates
// its caller with core.plugin_may_read('<view>') like the view.
var FunctionCapabilities = []string{"audit_actions", "events_publish", "human_tx", "machine_tx", "jobs", "notify"}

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
	// Datasets are the core datasets a plugin may query through Deps.Datasets (capabilities.datasets_read, plan v2 A8).
	// They are not SQL objects of schema core_api: the DB contract, compatibility.yaml and the grants never see them.
	Datasets []Dataset `yaml:"datasets"`
	// LogicalCapabilities name a business need independently of the SQL object behind it (plan v2 A7).
	LogicalCapabilities []Logical `yaml:"logical_capabilities"`
}

// KindDataset is Dataset.Kind.
const KindDataset = "dataset"

// DatasetsReadPrefix is the capability prefix of a dataset entry ("datasets_read:<id>").
const DatasetsReadPrefix = "datasets_read:"

// Dataset is one core dataset (go/internal/core/reporting/core_datasets.go). Permissions and Scoped mirror the
// provider's DatasetSpec (a test in package reporting keeps them equal); the registry enforces them for the current
// actor on every query, whatever the plugin's datasets_read says.
type Dataset struct {
	ID           string    `yaml:"id"`
	Kind         string    `yaml:"kind"`
	Version      int       `yaml:"version"`
	Summary      string    `yaml:"summary"`
	Capability   string    `yaml:"capability"`  // datasets_read:<id>
	Permissions  []string  `yaml:"permissions"` // the current actor needs all of them (module.DatasetSpec.Permissions)
	Scoped       bool      `yaml:"scoped"`      // the provider narrows rows to the actor's scopes (core.audit_daily)
	Risk         string    `yaml:"risk"`
	PersonalData []string  `yaml:"personal_data"`
	Lifecycle    Lifecycle `yaml:"lifecycle"`
}

// Logical is a logical capability (plan v2 A7): an alias that maps to current catalog objects. It never grants more
// than the objects it maps to (see ResolveLogical); a change of MapsTo changes the effective set, so manifests that
// use it need approval again.
type Logical struct {
	ID        string    `yaml:"id"`
	Summary   string    `yaml:"summary"`
	Scope     string    `yaml:"scope"` // what data it covers and what it does not, in words, for the approver
	MapsTo    MapsTo    `yaml:"maps_to"`
	Lifecycle Lifecycle `yaml:"lifecycle"`
}

// MapsTo is the implementation of a logical capability: core_api views (capabilities.core_read; the read functions
// granted with a view come along, nothing else) and core datasets (capabilities.datasets_read).
type MapsTo struct {
	CoreRead     []string `yaml:"core_read"`
	DatasetsRead []string `yaml:"datasets_read"`
}

// Effective is the explicit capability set a logical capability stands for.
type Effective struct {
	CoreRead      []string // views
	ReadFunctions []string // read functions granted with those views (informational: they follow the views)
	DatasetsRead  []string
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
	datasetIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
	logicalIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){2,}$`)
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
		validatePersonalData(at, o.PersonalData, bad)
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
	c.validateDatasets(bad)
	c.validateLogical(bad)
	return errors.Join(errs...)
}

func validatePersonalData(at string, kinds []string, bad func(string, ...any)) {
	if kinds == nil {
		bad("%s: personal_data is required ([] for none)", at)
	}
	seenPD := map[string]bool{}
	for _, pd := range kinds {
		if !slices.Contains(PersonalDataKinds, pd) {
			bad("%s: personal_data %q must be one of %s", at, pd, strings.Join(PersonalDataKinds, ", "))
		}
		if seenPD[pd] {
			bad("%s: personal_data %q is listed twice", at, pd)
		}
		seenPD[pd] = true
	}
}

func (c *Catalog) validateDatasets(bad func(string, ...any)) {
	seen := map[string]bool{}
	for _, d := range c.Datasets {
		at := d.ID
		if !datasetIDRe.MatchString(d.ID) || seen[d.ID] {
			bad("dataset %q: invalid or duplicate id", at)
		}
		seen[d.ID] = true
		if d.Kind != KindDataset || d.Version < 1 || strings.TrimSpace(d.Summary) == "" {
			bad("%s: kind dataset, version >= 1 and a summary are required", at)
		}
		if d.Capability != DatasetsReadPrefix+d.ID {
			bad("%s: capability %q must be %s%s", at, d.Capability, DatasetsReadPrefix, d.ID)
		}
		if len(d.Permissions) == 0 {
			bad("%s: permissions is required: a dataset without a required actor permission would be readable by anyone", at)
		}
		if !riskRe.MatchString(d.Risk) {
			bad("%s: risk %q must be L0..L4", at, d.Risk)
		}
		validatePersonalData(at, d.PersonalData, bad)
		if !slices.Contains([]string{StatusExperimental, StatusStable, StatusDeprecated}, d.Lifecycle.Status) ||
			(d.Lifecycle.Status == StatusDeprecated && d.Lifecycle.Replacement == "") {
			bad("%s: invalid lifecycle", at)
		}
	}
}

func (c *Catalog) validateLogical(bad func(string, ...any)) {
	seen := map[string]bool{}
	for _, l := range c.LogicalCapabilities {
		at := l.ID
		if !logicalIDRe.MatchString(l.ID) || seen[l.ID] {
			bad("logical capability %q: invalid or duplicate id (<area>.<topic>.<verb>)", at)
		}
		seen[l.ID] = true
		if _, isObject := c.Lookup(l.ID); isObject {
			bad("%s: a logical capability never shares a name with a core_api object", at)
		}
		if strings.TrimSpace(l.Summary) == "" || strings.TrimSpace(l.Scope) == "" {
			bad("%s: summary and scope are required (the approver reads the scope)", at)
		}
		if len(l.MapsTo.CoreRead)+len(l.MapsTo.DatasetsRead) == 0 {
			bad("%s: maps_to grants nothing", at)
		}
		if l.Lifecycle.Status == StatusDeprecated && l.Lifecycle.Replacement == "" {
			bad("%s: a deprecated logical capability needs lifecycle.replacement", at)
		}
		for _, v := range l.MapsTo.CoreRead {
			if o, ok := c.Lookup(v); !ok || o.Kind != KindView {
				bad("%s: maps_to.core_read %q is not a core_api view of the catalog", at, v)
			} else if o.Risk > MaxBundleRisk {
				bad("%s: maps_to.core_read %q is risk %s: L3+ is never behind a logical capability", at, v, o.Risk)
			}
		}
		for _, d := range l.MapsTo.DatasetsRead {
			if _, ok := c.LookupDataset(d); !ok {
				bad("%s: maps_to.datasets_read %q is not a dataset of the catalog", at, d)
			}
		}
	}
}

// LookupDataset returns the dataset id.
func (c *Catalog) LookupDataset(id string) (Dataset, bool) {
	for _, d := range c.Datasets {
		if d.ID == id {
			return d, true
		}
	}
	return Dataset{}, false
}

// LookupLogical returns the logical capability id.
func (c *Catalog) LookupLogical(id string) (Logical, bool) {
	for _, l := range c.LogicalCapabilities {
		if l.ID == id {
			return l, true
		}
	}
	return Logical{}, false
}

// ResolveLogical is the explicit capability set of logical capability id: exactly its maps_to (views, with the read
// functions the catalog grants with them, and datasets), sorted. It adds nothing else: an alias never grants more
// than the objects it maps to, and the datasets still need the current actor's permissions on every query. The
// approval hash is computed over this expansion (as for profiles), so a mapping that widens the data changes it.
func (c *Catalog) ResolveLogical(id string) (Effective, error) {
	l, ok := c.LookupLogical(id)
	if !ok {
		return Effective{}, fmt.Errorf("unknown logical capability %q", id)
	}
	e := Effective{CoreRead: slices.Clone(l.MapsTo.CoreRead), DatasetsRead: slices.Clone(l.MapsTo.DatasetsRead)}
	for _, v := range e.CoreRead {
		for _, f := range c.Functions() {
			if view, read := f.ReadView(); read && view == v {
				e.ReadFunctions = append(e.ReadFunctions, f.ID)
			}
		}
	}
	slices.Sort(e.CoreRead)
	slices.Sort(e.ReadFunctions)
	slices.Sort(e.DatasetsRead)
	return e, nil
}

// LogicalRisk is the highest risk of what l maps to (views, their read functions, datasets).
func (c *Catalog) LogicalRisk(l Logical) string {
	risk := "L0"
	for _, v := range l.MapsTo.CoreRead {
		if o, ok := c.Lookup(v); ok && o.Risk > risk {
			risk = o.Risk
		}
	}
	for _, d := range l.MapsTo.DatasetsRead {
		if o, ok := c.LookupDataset(d); ok && o.Risk > risk {
			risk = o.Risk
		}
	}
	return risk
}

// DatasetIDs are the ids of the catalog datasets, in catalog order.
func DatasetIDs() []string {
	var out []string
	for _, d := range defaultCatalog.Datasets {
		out = append(out, d.ID)
	}
	return out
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
