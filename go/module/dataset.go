package module

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Reporting datasets (R2, docs/en/guides/reporting.md).
//
// A module or plugin declares a dataset with a DatasetSpec (metrics, group-by dimensions, allowlisted typed filters,
// required permissions, row/bucket ceilings) and serves it with a DatasetProvider listed in Extensions.Datasets. The
// core registry (Deps.Datasets in-process, GET /datasets and POST /datasets/{dataset_id}:query over HTTP) validates
// every query against the spec, checks the spec permissions for the CURRENT actor, gates plugin datasets by the plugin
// state and runs the provider under a timeout with panic recovery. The provider itself still narrows rows to what the
// actor may see (scope-aware): the registry cannot know which rows lie in which scope.
//
// Results are aggregated buckets only. Raw rows (one per object) are allowed only when the spec declares
// RowLevelPermission (a stronger permission than Permissions) and the query asks for RowLevel; such rows must still
// never carry secrets, and are never cached.
//
// Most providers build their SQL with go/platform/dataset (Run), which maps metric/dimension/filter names to trusted
// SQL expressions and binds every user value as a parameter.

// DatasetFieldType is the type of a metric, dimension or filter value.
type DatasetFieldType string

const (
	DatasetString  DatasetFieldType = "string"
	DatasetInteger DatasetFieldType = "integer"
	DatasetNumber  DatasetFieldType = "number"
	DatasetBoolean DatasetFieldType = "boolean"
	DatasetDate    DatasetFieldType = "date" // YYYY-MM-DD (UTC day)
	DatasetUUID    DatasetFieldType = "uuid"
)

// DatasetAggregation is how a metric folds the rows of one bucket.
type DatasetAggregation string

const (
	AggCount         DatasetAggregation = "count"
	AggCountDistinct DatasetAggregation = "count_distinct"
	AggSum           DatasetAggregation = "sum"
	AggAvg           DatasetAggregation = "avg"
	AggMin           DatasetAggregation = "min"
	AggMax           DatasetAggregation = "max"
)

// Filter operators of DatasetFilterValue.Op.
const (
	FilterEq  = "eq"
	FilterNe  = "ne"
	FilterIn  = "in"
	FilterGte = "gte"
	FilterLte = "lte"
)

// Ceilings of the registry: a spec asking for more is clamped.
const (
	DatasetDefaultMaxRows = 1000
	DatasetCeilingRows    = 10000
	DatasetDefaultDays    = 30
	DatasetCeilingDays    = 731
	DatasetDefaultTimeout = 5 * time.Second
	DatasetCeilingTimeout = 15 * time.Second
	datasetMaxFilterVals  = 100
)

// DatasetMetric is one aggregated value of a bucket.
type DatasetMetric struct {
	Name        string             `json:"name"`
	Label       I18n               `json:"label"`
	Type        DatasetFieldType   `json:"type"` // integer or number
	Aggregation DatasetAggregation `json:"aggregation"`
}

// DatasetDimension is a group-by column. Values, when set, is the closed set of values (UI hints, filter enum);
// ValueLabels gives the display label of some or all of them (charts, tables), keyed by value.
type DatasetDimension struct {
	Name        string           `json:"name"`
	Label       I18n             `json:"label"`
	Type        DatasetFieldType `json:"type"`
	Values      []string         `json:"values,omitempty"`
	ValueLabels map[string]I18n  `json:"value_labels,omitempty"`
}

// DatasetFilter is an allowlisted filter. Ops defaults to eq, ne and in; Values, when set, is the closed enum every
// filter value must belong to.
type DatasetFilter struct {
	Name   string           `json:"name"`
	Label  I18n             `json:"label"`
	Type   DatasetFieldType `json:"type"`
	Ops    []string         `json:"ops,omitempty"`
	Values []string         `json:"values,omitempty"`
}

// DatasetSpec declares a dataset. ID is "<module>.<name>" (core datasets use "core.").
type DatasetSpec struct {
	ID          string             `json:"id"`
	Title       I18n               `json:"title"`
	Description I18n               `json:"description,omitempty"`
	Metrics     []DatasetMetric    `json:"metrics"`
	Dimensions  []DatasetDimension `json:"dimensions"`
	Filters     []DatasetFilter    `json:"filters"`
	// Permissions are all required. With Scoped the actor may hold them on any scope (the provider narrows the rows
	// to those scopes); otherwise system-wide.
	Permissions []string `json:"permissions"`
	Scoped      bool     `json:"is_scoped"`
	// TimeDimension names the date dimension the query time range (from/to) applies to; "" = no time range.
	TimeDimension string `json:"time_dimension,omitempty"`
	DefaultDays   int    `json:"default_days,omitempty"` // range when the query gives none (default 30)
	MaxDays       int    `json:"max_days,omitempty"`     // widest range accepted (default and ceiling 731)
	MaxRows       int    `json:"max_rows"`               // bucket/row ceiling (default 1000, ceiling 10000)
	// RowLevelPermission, when set, allows RowLevel queries (one row per object) for actors holding it system-wide.
	// It must be a permission not already in Permissions (a stronger one).
	RowLevelPermission string `json:"row_level_permission,omitempty"`
	// Timeout of one query (default 5s, ceiling 15s).
	Timeout time.Duration `json:"-"`
	// NoCache opts the dataset out of the registry's short per-actor result cache (e.g. near-real-time data).
	NoCache bool `json:"-"`
	// DrillDown, when set, lets a chart open the source records behind a bar, slice or row (a page of the app).
	DrillDown *DatasetDrillDown `json:"drill_down,omitempty"`
}

// DatasetDrillDown is the app page listing the records behind one result row. The UI opens Path with Query, each
// Params[i].Param set to the row's value of Params[i].Dimension and, for time-ranged datasets, FromParam/ToParam set
// to the query window (YYYY-MM-DD, UTC; a row's date dimension mapped to them narrows it to that day). A row is only
// drillable when every dimension and filter of its query is mapped (otherwise the page would show more than the row).
type DatasetDrillDown struct {
	Path      string              `json:"path"`
	Query     map[string]string   `json:"query,omitempty"`
	Params    []DatasetDrillParam `json:"params"`
	FromParam string              `json:"from_param,omitempty"`
	ToParam   string              `json:"to_param,omitempty"`
}

// DatasetDrillParam maps a dimension (or the filter of the same name) to a query parameter of the drill-down page.
type DatasetDrillParam struct {
	Param     string `json:"param"`
	Dimension string `json:"dimension"`
}

// DatasetFilterValue is one filter of a query: Field must be a DatasetFilter of the spec and Op one of its Ops.
type DatasetFilterValue struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// DatasetOrder sorts the result by a selected metric or dimension.
type DatasetOrder struct {
	Field string `json:"field"`
	Desc  bool   `json:"is_desc,omitempty"`
}

// DatasetQuery asks for metrics grouped by dimensions over a time range. Values of filters are strings parsed by the
// filter type (integer, number, boolean, date YYYY-MM-DD, uuid).
type DatasetQuery struct {
	Metrics  []string             `json:"metrics,omitempty"`
	GroupBy  []string             `json:"group_by,omitempty"`
	Filters  []DatasetFilterValue `json:"filters,omitempty"`
	From     *time.Time           `json:"start_at,omitempty"` // inclusive
	To       *time.Time           `json:"end_at,omitempty"`   // exclusive
	Limit    int                  `json:"limit,omitempty"`
	OrderBy  []DatasetOrder       `json:"order_by,omitempty"`
	RowLevel bool                 `json:"is_row_level,omitempty"`
}

// DatasetColumn describes one column of a result: Role is "dimension" or "metric".
type DatasetColumn struct {
	Name string           `json:"name"`
	Type DatasetFieldType `json:"type"`
	Role string           `json:"role"`
}

// DatasetResult is the result of one query: Columns are the group-by dimensions then the metrics, in query order;
// each row holds one value per column (string, int64, float64, bool or nil). Truncated is true when more buckets
// than Limit matched.
type DatasetResult struct {
	Columns   []DatasetColumn `json:"columns"`
	Rows      [][]any         `json:"rows"`
	Truncated bool            `json:"is_truncated"`
}

// DatasetProvider serves one dataset. Query receives a query already validated and normalized by the registry
// (Spec.Normalize) and the actor in ctx; it MUST restrict the data to what that actor may see (module.Authz
// ScopeFilter on Scoped datasets) and run on the module's own Deps (a plugin's own pool).
type DatasetProvider interface {
	Dataset() DatasetSpec
	Query(ctx context.Context, q DatasetQuery) (*DatasetResult, error)
}

// DatasetRegistry is the in-process registry (Deps.Datasets): every dataset of every active module, authorized for the
// actor in ctx. A plugin needs capabilities.datasets_read covering the dataset id (exact, "<module>.*" or "*").
type DatasetRegistry interface {
	// Catalog lists the datasets the actor may query (permissions held, plugin active).
	Catalog(ctx context.Context) ([]DatasetSpec, error)
	// Query runs q on dataset id for the actor: ErrNotFound for an unknown or hidden dataset, *PermissionError when
	// the actor lacks a permission, *DatasetQueryError for a query the spec does not allow.
	Query(ctx context.Context, id string, q DatasetQuery) (*DatasetResult, error)
}

// DatasetQueryError is a query the spec does not allow (HTTP 422). Pointer is a JSON pointer into the query body.
type DatasetQueryError struct {
	Pointer string
	Code    string // a core field code: unknown_field | not_in_enum | duplicate | invalid_format | out_of_range
	Message string
}

func (e *DatasetQueryError) Error() string { return "dataset query " + e.Pointer + ": " + e.Message }

var (
	datasetIDRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}\.[a-z][a-z0-9_]{0,62}$`)
	datasetNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	// An in-app path only: no scheme, host, query or "//", so a drill-down link cannot leave the app.
	drillPathRe  = regexp.MustCompile(`^(/[a-z0-9][a-z0-9_-]*)+$`)
	drillParamRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)
)

// Validate checks a spec (called by the registry at startup: an invalid spec is a startup error for a core module and
// marks a plugin failed).
func (s DatasetSpec) Validate() error {
	var errs []error
	bad := func(f string, a ...any) {
		errs = append(errs, fmt.Errorf("dataset %s: "+f, append([]any{s.ID}, a...)...))
	}
	if !datasetIDRe.MatchString(s.ID) {
		bad("id must be <module>.<name> (lowercase, digits, _)")
	}
	if s.Title["en"] == "" || s.Title["vi"] == "" {
		bad("title needs vi and en")
	}
	if len(s.Metrics) == 0 {
		bad("at least one metric is required")
	}
	if len(s.Permissions) == 0 {
		bad("at least one permission is required")
	}
	names := map[string]bool{}
	for _, m := range s.Metrics {
		if !datasetNameRe.MatchString(m.Name) || names[m.Name] {
			bad("invalid or duplicate metric %q", m.Name)
		}
		names[m.Name] = true
		if m.Type != DatasetInteger && m.Type != DatasetNumber {
			bad("metric %s: type must be integer or number", m.Name)
		}
		if !slices.Contains([]DatasetAggregation{AggCount, AggCountDistinct, AggSum, AggAvg, AggMin, AggMax}, m.Aggregation) {
			bad("metric %s: unknown aggregation %q", m.Name, m.Aggregation)
		}
	}
	for _, d := range s.Dimensions {
		if !datasetNameRe.MatchString(d.Name) || names[d.Name] {
			bad("invalid or duplicate dimension %q", d.Name)
		}
		names[d.Name] = true
		if !validFieldType(d.Type) {
			bad("dimension %s: unknown type %q", d.Name, d.Type)
		}
	}
	fnames := map[string]bool{}
	for _, f := range s.Filters {
		if !datasetNameRe.MatchString(f.Name) || fnames[f.Name] {
			bad("invalid or duplicate filter %q", f.Name)
		}
		fnames[f.Name] = true
		if !validFieldType(f.Type) {
			bad("filter %s: unknown type %q", f.Name, f.Type)
		}
		for _, op := range f.Ops {
			if !slices.Contains([]string{FilterEq, FilterNe, FilterIn, FilterGte, FilterLte}, op) {
				bad("filter %s: unknown op %q", f.Name, op)
			}
		}
	}
	if s.TimeDimension != "" {
		ok := false
		for _, d := range s.Dimensions {
			ok = ok || (d.Name == s.TimeDimension && d.Type == DatasetDate)
		}
		if !ok {
			bad("time_dimension %q must be a date dimension", s.TimeDimension)
		}
	}
	if s.MaxRows < 0 || s.DefaultDays < 0 || s.MaxDays < 0 || s.Timeout < 0 {
		bad("limits must not be negative")
	}
	if s.RowLevelPermission != "" && slices.Contains(s.Permissions, s.RowLevelPermission) {
		bad("row_level_permission must be stronger than (not one of) permissions")
	}
	if d := s.DrillDown; d != nil {
		if !drillPathRe.MatchString(d.Path) {
			bad("drill_down.path %q must be an app path like /admin/iam", d.Path)
		}
		for k := range d.Query {
			if !drillParamRe.MatchString(k) {
				bad("drill_down.query: invalid parameter %q", k)
			}
		}
		if len(d.Params) == 0 {
			bad("drill_down.params: at least one is required")
		}
		for _, p := range d.Params {
			if !drillParamRe.MatchString(p.Param) {
				bad("drill_down.params: invalid parameter %q", p.Param)
			}
			if _, ok := s.Dimension(p.Dimension); !ok {
				bad("drill_down.params: %q is not a dimension", p.Dimension)
			}
		}
		for _, p := range []string{d.FromParam, d.ToParam} {
			if p != "" && !drillParamRe.MatchString(p) {
				bad("drill_down: invalid parameter %q", p)
			}
		}
		if (d.FromParam != "" || d.ToParam != "") && s.TimeDimension == "" {
			bad("drill_down.from_param/to_param need a time_dimension")
		}
	}
	return errors.Join(errs...)
}

func validFieldType(t DatasetFieldType) bool {
	return slices.Contains([]DatasetFieldType{DatasetString, DatasetInteger, DatasetNumber, DatasetBoolean, DatasetDate, DatasetUUID}, t)
}

// EffectiveMaxRows is MaxRows with the default and ceiling applied.
func (s DatasetSpec) EffectiveMaxRows() int {
	if s.MaxRows <= 0 {
		return DatasetDefaultMaxRows
	}
	return min(s.MaxRows, DatasetCeilingRows)
}

// EffectiveTimeout is Timeout with the default and ceiling applied.
func (s DatasetSpec) EffectiveTimeout() time.Duration {
	if s.Timeout <= 0 {
		return DatasetDefaultTimeout
	}
	return min(s.Timeout, DatasetCeilingTimeout)
}

func (s DatasetSpec) maxDays() int {
	if s.MaxDays <= 0 {
		return DatasetCeilingDays
	}
	return min(s.MaxDays, DatasetCeilingDays)
}

// Metric returns the metric named name.
func (s DatasetSpec) Metric(name string) (DatasetMetric, bool) {
	for _, m := range s.Metrics {
		if m.Name == name {
			return m, true
		}
	}
	return DatasetMetric{}, false
}

// Dimension returns the dimension named name.
func (s DatasetSpec) Dimension(name string) (DatasetDimension, bool) {
	for _, d := range s.Dimensions {
		if d.Name == name {
			return d, true
		}
	}
	return DatasetDimension{}, false
}

// Filter returns the filter named name.
func (s DatasetSpec) Filter(name string) (DatasetFilter, bool) {
	for _, f := range s.Filters {
		if f.Name == name {
			return f, true
		}
	}
	return DatasetFilter{}, false
}

// Columns returns the result columns of a normalized query: group-by dimensions, then metrics.
func (s DatasetSpec) Columns(q DatasetQuery) []DatasetColumn {
	out := make([]DatasetColumn, 0, len(q.GroupBy)+len(q.Metrics))
	for _, g := range q.GroupBy {
		d, _ := s.Dimension(g)
		out = append(out, DatasetColumn{Name: g, Type: d.Type, Role: "dimension"})
	}
	for _, n := range q.Metrics {
		m, _ := s.Metric(n)
		out = append(out, DatasetColumn{Name: n, Type: m.Type, Role: "metric"})
	}
	return out
}

func qerr(ptr, code, f string, a ...any) error {
	return &DatasetQueryError{Pointer: ptr, Code: code, Message: fmt.Sprintf(f, a...)}
}

// Normalize validates q against the spec and fills the defaults: metrics (all when empty), the time range of a
// TimeDimension dataset (the last DefaultDays days, whole UTC days), Limit (EffectiveMaxRows when 0, error above) and
// the default order (group-by dimensions ascending). now is the current time. Every name must be allowlisted by the
// spec, every filter value must parse as the filter type and belong to its enum. The registry calls it before the
// provider; providers can rely on its output.
func (s DatasetSpec) Normalize(q DatasetQuery, now time.Time) (DatasetQuery, error) {
	out := DatasetQuery{RowLevel: q.RowLevel}
	seen := map[string]bool{}
	if len(q.Metrics) == 0 {
		for _, m := range s.Metrics {
			out.Metrics = append(out.Metrics, m.Name)
			seen[m.Name] = true
		}
	}
	for i, n := range q.Metrics {
		if _, ok := s.Metric(n); !ok {
			return q, qerr(fmt.Sprintf("/metrics/%d", i), "unknown_field", "Unknown metric %q", n)
		}
		if seen[n] {
			return q, qerr(fmt.Sprintf("/metrics/%d", i), "duplicate", "Duplicate metric %q", n)
		}
		seen[n] = true
		out.Metrics = append(out.Metrics, n)
	}
	for i, n := range q.GroupBy {
		if _, ok := s.Dimension(n); !ok {
			return q, qerr(fmt.Sprintf("/group_by/%d", i), "unknown_field", "Unknown dimension %q", n)
		}
		if seen[n] {
			return q, qerr(fmt.Sprintf("/group_by/%d", i), "duplicate", "Duplicate dimension %q", n)
		}
		seen[n] = true
		out.GroupBy = append(out.GroupBy, n)
	}
	if len(q.Filters) > 20 {
		return q, qerr("/filters", "out_of_range", "At most 20 filters")
	}
	for i, f := range q.Filters {
		ptr := fmt.Sprintf("/filters/%d", i)
		spec, ok := s.Filter(f.Field)
		if !ok {
			return q, qerr(ptr+"/field", "unknown_field", "Unknown filter %q", f.Field)
		}
		op := f.Op
		if op == "" {
			op = FilterEq
		}
		ops := spec.Ops
		if len(ops) == 0 {
			ops = []string{FilterEq, FilterNe, FilterIn}
		}
		if !slices.Contains(ops, op) {
			return q, qerr(ptr+"/op", "not_in_enum", "Operator %q is not allowed on %q", op, f.Field)
		}
		if len(f.Values) == 0 || (op != FilterIn && len(f.Values) != 1) {
			return q, qerr(ptr+"/values", "not_in_enum", "Operator %q needs %s", op, map[bool]string{true: "one or more values", false: "exactly one value"}[op == FilterIn])
		}
		if len(f.Values) > datasetMaxFilterVals {
			return q, qerr(ptr+"/values", "out_of_range", "At most %d values", datasetMaxFilterVals)
		}
		vals := make([]string, len(f.Values))
		for j, v := range f.Values {
			nv, err := NormalizeDatasetValue(spec.Type, v)
			if err != nil {
				return q, qerr(fmt.Sprintf("%s/values/%d", ptr, j), "invalid_format", "%v", err)
			}
			if len(spec.Values) > 0 && !slices.Contains(spec.Values, nv) {
				return q, qerr(fmt.Sprintf("%s/values/%d", ptr, j), "not_in_enum", "Value %q is not allowed on %q", v, f.Field)
			}
			vals[j] = nv
		}
		out.Filters = append(out.Filters, DatasetFilterValue{Field: f.Field, Op: op, Values: vals})
	}
	if s.TimeDimension != "" {
		day := func(t time.Time) time.Time {
			t = t.UTC()
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
		to := day(now).AddDate(0, 0, 1)
		if q.To != nil {
			to = q.To.UTC()
		}
		days := s.DefaultDays
		if days <= 0 {
			days = DatasetDefaultDays
		}
		from := day(to.Add(-time.Nanosecond)).AddDate(0, 0, -days+1)
		if q.To == nil {
			from = to.AddDate(0, 0, -days)
		}
		if q.From != nil {
			from = q.From.UTC()
		}
		if !from.Before(to) {
			return q, qerr("/start_at", "out_of_range", "start_at must be before end_at")
		}
		if to.Sub(from) > time.Duration(s.maxDays())*24*time.Hour {
			return q, qerr("/start_at", "out_of_range", "The time range is limited to %d days", s.maxDays())
		}
		out.From, out.To = &from, &to
	} else if q.From != nil || q.To != nil {
		return q, qerr("/start_at", "unknown_field", "This dataset has no time range")
	}
	maxRows := s.EffectiveMaxRows()
	switch {
	case q.Limit < 0 || q.Limit > maxRows:
		return q, qerr("/limit", "out_of_range", "limit must be between 1 and %d", maxRows)
	case q.Limit == 0:
		out.Limit = maxRows
	default:
		out.Limit = q.Limit
	}
	for i, o := range q.OrderBy {
		if !seen[o.Field] {
			return q, qerr(fmt.Sprintf("/order_by/%d/field", i), "unknown_field", "order_by %q must be a selected metric or group_by dimension", o.Field)
		}
	}
	out.OrderBy = slices.Clone(q.OrderBy)
	if len(out.OrderBy) == 0 {
		for _, g := range out.GroupBy {
			out.OrderBy = append(out.OrderBy, DatasetOrder{Field: g})
		}
	}
	if q.RowLevel && s.RowLevelPermission == "" {
		return q, qerr("/is_row_level", "not_in_enum", "This dataset has no row-level output")
	}
	return out, nil
}

// NormalizeDatasetValue parses a filter value as t and returns its canonical text (date YYYY-MM-DD, lowercase uuid,
// decimal number, true/false).
func NormalizeDatasetValue(t DatasetFieldType, v string) (string, error) {
	if len(v) > 200 {
		return "", errors.New("value is too long")
	}
	switch t {
	case DatasetInteger:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return "", fmt.Errorf("%q is not an integer", v)
		}
		return strconv.FormatInt(n, 10), nil
	case DatasetNumber:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return "", fmt.Errorf("%q is not a number", v)
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	case DatasetBoolean:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return "", fmt.Errorf("%q is not a boolean", v)
		}
		return strconv.FormatBool(b), nil
	case DatasetDate:
		d, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return "", fmt.Errorf("%q is not a date (YYYY-MM-DD)", v)
		}
		return d.Format(time.DateOnly), nil
	case DatasetUUID:
		id, err := uuid.Parse(v)
		if err != nil {
			return "", fmt.Errorf("%q is not a UUID", v)
		}
		return id.String(), nil
	default:
		return v, nil
	}
}
