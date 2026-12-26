package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/crud"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/validate"
)

// Limits of a definition.
const (
	maxSources  = 12
	maxRangeDay = 366
	listLimit   = 500

	maxDashboardFilters      = 10  // fields of a dashboard-wide filter
	maxDashboardFilterValues = 20  // values per field (the dataset limit of an "in" filter)
	maxDashboardFilterValue  = 200 // characters of one value
)

var charts = []string{"table", "bar", "line", "area", "donut", "kpi"}

// WidgetLayout positions and sizes one dashboard card on a 12-column grid.
type WidgetLayout struct {
	Col int `json:"col"`
	Row int `json:"row"`
	W   int `json:"w"`
	H   int `json:"h"`
}

// Source is one dataset query + optional widget layout/visual settings of a report/dashboard.
type Source struct {
	DatasetID    string              `json:"dataset_id"`
	Query        module.DatasetQuery `json:"query"`
	Title        string              `json:"title,omitempty"`
	Chart        string              `json:"chart,omitempty"`
	Layout       *WidgetLayout       `json:"layout,omitempty"`
	ColumnWidths map[string]int      `json:"column_widths,omitempty"`
	// HasPreviousPeriod also runs the query on the window of the same length just before the current one (time-ranged
	// datasets only), so the widget can show the change against the previous period.
	HasPreviousPeriod bool `json:"has_previous_period,omitempty"`
}

// DashboardFilter narrows every source whose dataset declares a filter of that name (eq for one value, in for more).
// Sources without such a filter are run unchanged and list the field in ignored_filters.
type DashboardFilter struct {
	Field  string   `json:"field"`
	Values []string `json:"values"`
}

// Definition is what a report shows: default chart plus 1-12 dashboard widgets/sources. RangeDays, when set,
// replaces the time range of every source with the last RangeDays UTC days at run time.
type Definition struct {
	Chart     string   `json:"chart"`
	RangeDays int      `json:"range_days,omitempty"`
	Sources   []Source `json:"sources"`
}

// Report is a saved report.
type Report struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	OwnerUserID *uuid.UUID `json:"owner_user_id"`
	IsShared    bool       `json:"is_shared"`
	IsBuiltin   bool       `json:"is_builtin"`
	IsMine      bool       `json:"is_mine"`
	Definition  Definition `json:"definition"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// SourceResult is the outcome of one source: the result, or the error the registry gave for this viewer.
type SourceResult struct {
	DatasetID string      `json:"dataset_id"`
	Title     module.I18n `json:"title,omitempty"`
	*module.DatasetResult
	// StartAt/EndAt is the time window the result covers (time-ranged datasets).
	StartAt        *time.Time      `json:"start_at,omitempty"`
	EndAt          *time.Time      `json:"end_at,omitempty"`
	Previous       *PreviousResult `json:"previous,omitempty"`
	IgnoredFilters []string        `json:"ignored_filters,omitempty"`
	Error          *SourceError    `json:"error,omitempty"`
}

// PreviousResult is the same query on the window just before the current one (has_previous_period).
type PreviousResult struct {
	StartAt time.Time `json:"start_at"`
	EndAt   time.Time `json:"end_at"`
	*module.DatasetResult
}

// SourceError is a source the viewer cannot see or the provider could not answer.
type SourceError struct {
	Code               string `json:"code"` // permission_denied | not_found | validation_failed | unavailable
	RequiredPermission string `json:"required_permission,omitempty"`
	Detail             string `json:"detail,omitempty"`
}

// RunResult is the body of GET /reports/{id}/results and POST /reports:preview.
type RunResult struct {
	ReportID *uuid.UUID     `json:"report_id,omitempty"`
	Chart    string         `json:"chart"`
	Sources  []SourceResult `json:"sources"`
}

func actorID(ctx context.Context) (uuid.UUID, error) {
	a, ok := module.ActorFrom(ctx)
	if !ok || a.ID == uuid.Nil {
		return uuid.Nil, apierr.Unauthenticated()
	}
	return a.ID, nil
}

// ---- datasets ----

// catalog is the registry's catalog for the viewer (already narrowed to capabilities.datasets_read).
func (m *Module) catalog(ctx context.Context) (map[string]module.DatasetSpec, []module.DatasetSpec, error) {
	if m.deps.Datasets == nil {
		return nil, nil, apierr.Unavailable(5).WithDetail("Dataset registry not available")
	}
	specs, err := m.deps.Datasets.Catalog(ctx)
	if err != nil {
		return nil, nil, err
	}
	by := make(map[string]module.DatasetSpec, len(specs))
	for _, s := range specs {
		by[s.ID] = s
	}
	return by, specs, nil
}

func (m *Module) handleDatasets(w http.ResponseWriter, r *http.Request) {
	_, specs, err := m.catalog(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	type info struct { // the shape of the core GET /datasets item
		module.DatasetSpec
		Module    string `json:"module"`
		MaxRows   int    `json:"max_rows"`
		TimeoutMS int64  `json:"timeout_ms"`
	}
	items := make([]info, 0, len(specs))
	for _, s := range specs {
		if s.Metrics == nil {
			s.Metrics = []module.DatasetMetric{}
		}
		if s.Dimensions == nil {
			s.Dimensions = []module.DatasetDimension{}
		}
		if s.Filters == nil {
			s.Filters = []module.DatasetFilter{}
		}
		mod, _, _ := strings.Cut(s.ID, ".")
		items = append(items, info{DatasetSpec: s, Module: mod, MaxRows: s.EffectiveMaxRows(), TimeoutMS: s.EffectiveTimeout().Milliseconds()})
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "reports", items, "datasets")
}

// ---- validation ----

// validateDefinition checks a definition against the viewer's catalog: chart, 1-4 sources, every dataset visible to
// the viewer and every query valid for its spec (allowlisted names, typed filters, limits). Errors point into body.
func (m *Module) validateDefinition(ctx context.Context, d Definition, ptr string) error {
	var errs []apierr.FieldError
	if !slices.Contains(charts, d.Chart) {
		errs = append(errs, apierr.Field(ptr+"/chart", "not_in_enum", "chart must be table, bar, line, area, donut or kpi"))
	}
	if d.RangeDays < 0 || d.RangeDays > maxRangeDay {
		errs = append(errs, apierr.Field(ptr+"/range_days", "out_of_range", fmt.Sprintf("range_days must be between 0 and %d", maxRangeDay)))
	}
	if len(d.Sources) == 0 || len(d.Sources) > maxSources {
		errs = append(errs, apierr.Field(ptr+"/sources", "out_of_range", fmt.Sprintf("A report has 1 to %d sources", maxSources)))
	}
	if len(errs) > 0 {
		return apierr.Validation(errs...)
	}
	by, _, err := m.catalog(ctx)
	if err != nil {
		return err
	}
	for i, s := range d.Sources {
		sp := fmt.Sprintf("%s/sources/%d", ptr, i)
		if len([]rune(s.Title)) > 120 {
			errs = append(errs, apierr.Field(sp+"/title", "too_long", "Widget title must be at most 120 characters"))
		}
		if s.Chart != "" && !slices.Contains(charts, s.Chart) {
			errs = append(errs, apierr.Field(sp+"/chart", "not_in_enum", "widget chart must be table, bar, line, area, donut or kpi"))
		}
		if s.Layout != nil {
			errs = append(errs, validateWidgetLayout(sp+"/layout", *s.Layout)...)
		}
		for col, width := range s.ColumnWidths {
			if width < 60 || width > 900 {
				errs = append(errs, apierr.Field(sp+"/column_widths/"+col, "out_of_range", "column width must be between 60 and 900"))
			}
		}
		spec, ok := by[s.DatasetID]
		if !ok {
			errs = append(errs, apierr.Field(sp+"/dataset_id", "not_found_reference", "Unknown dataset or not visible to you"))
			continue
		}
		if s.HasPreviousPeriod && spec.TimeDimension == "" {
			errs = append(errs, apierr.Field(sp+"/has_previous_period", apierr.FieldNotAllowedType, "Only a dataset with a time range can be compared with the previous period"))
		}
		if _, err := spec.Normalize(m.withRange(d, s.Query, spec), m.now()); err != nil {
			var qe *module.DatasetQueryError
			if errors.As(err, &qe) {
				errs = append(errs, apierr.Field(sp+"/query"+qe.Pointer, qe.Code, qe.Message))
				continue
			}
			return err
		}
	}
	if len(errs) > 0 {
		return apierr.Validation(errs...)
	}
	return nil
}

func validateWidgetLayout(ptr string, l WidgetLayout) []apierr.FieldError {
	var errs []apierr.FieldError
	if l.Col < 1 || l.Col > 12 {
		errs = append(errs, apierr.Field(ptr+"/col", "out_of_range", "col must be between 1 and 12"))
	}
	if l.Row < 1 || l.Row > 100 {
		errs = append(errs, apierr.Field(ptr+"/row", "out_of_range", "row must be between 1 and 100"))
	}
	if l.W < 2 || l.W > 12 {
		errs = append(errs, apierr.Field(ptr+"/w", "out_of_range", "w must be between 2 and 12"))
	}
	if l.H < 1 || l.H > 8 {
		errs = append(errs, apierr.Field(ptr+"/h", "out_of_range", "h must be between 1 and 8"))
	}
	if l.Col+l.W-1 > 12 {
		errs = append(errs, apierr.Field(ptr+"/w", "out_of_range", "col + w - 1 must be <= 12"))
	}
	return errs
}

// withRange applies RangeDays to a source query of a time-ranged dataset.
func (m *Module) withRange(d Definition, q module.DatasetQuery, spec module.DatasetSpec) module.DatasetQuery {
	if d.RangeDays <= 0 || spec.TimeDimension == "" {
		return q
	}
	now := m.now()
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	start := end.AddDate(0, 0, -d.RangeDays)
	q.From, q.To = &start, &end
	return q
}

// ---- run ----

// run queries every source through the registry as the viewer. A source error never fails the whole report.
// filters (already checked by validateFilters) narrow the sources whose dataset declares them.
func (m *Module) run(ctx context.Context, d Definition, filters []DashboardFilter) ([]SourceResult, error) {
	by, _, err := m.catalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SourceResult, len(d.Sources))
	// Match the registry's two slots per actor. A worker owns its result index and
	// runs that source's comparison only after the primary query succeeds.
	jobs := make(chan int, len(d.Sources))
	for i := range d.Sources {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(2, len(d.Sources)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				s := d.Sources[i]
				spec, visible := by[s.DatasetID]
				out[i] = m.runSource(ctx, d, s, spec, visible, filters)
			}
		})
	}
	wg.Wait()
	return out, ctx.Err()
}

func (m *Module) runSource(ctx context.Context, d Definition, s Source, spec module.DatasetSpec, visible bool, filters []DashboardFilter) (sr SourceResult) {
	// HTTP recovery cannot catch a panic in a worker. The registry already
	// isolates provider panics, but a failing adapter must also stay local.
	defer func() {
		if v := recover(); v != nil {
			m.log.ErrorContext(ctx, "report source panicked", "dataset", s.DatasetID, "panic", v)
			sr = SourceResult{DatasetID: s.DatasetID, Error: &SourceError{Code: "unavailable"}}
		}
	}()
	sr.DatasetID = s.DatasetID
	q := s.Query
	var from, to *time.Time
	if visible {
		sr.Title = spec.Title
		q = m.withRange(d, q, spec)
		q, sr.IgnoredFilters = applyFilters(q, spec, filters)
		if spec.TimeDimension != "" {
			// The window the registry will use: the explicit range, or the dataset default ending today.
			if nq, err := spec.Normalize(q, m.now()); err == nil {
				from, to = nq.From, nq.To
				sr.StartAt, sr.EndAt = from, to
			}
		}
	}
	res, err := m.deps.Datasets.Query(ctx, s.DatasetID, q)
	if err != nil {
		sr.Error = m.sourceError(ctx, s.DatasetID, err)
		return sr
	}
	sr.DatasetResult = res
	if s.HasPreviousPeriod && from != nil && to != nil {
		sr.Previous = m.previous(ctx, s.DatasetID, q, *from, *to)
	}
	return sr
}

// previous runs q on [from - (to - from), from). A failure only drops the comparison, never the source.
func (m *Module) previous(ctx context.Context, datasetID string, q module.DatasetQuery, from, to time.Time) *PreviousResult {
	start, end := from.Add(-to.Sub(from)), from
	q.From, q.To = &start, &end
	res, err := m.deps.Datasets.Query(ctx, datasetID, q)
	if err != nil {
		m.log.WarnContext(ctx, "report previous period failed", "dataset", datasetID, "err", err.Error())
		return nil
	}
	return &PreviousResult{StartAt: start, EndAt: end, DatasetResult: res}
}

// applyFilters adds the dashboard filters the dataset declares (with an allowed operator) to a copy of q, and
// returns the fields it could not apply.
func applyFilters(q module.DatasetQuery, spec module.DatasetSpec, filters []DashboardFilter) (module.DatasetQuery, []string) {
	if len(filters) == 0 {
		return q, nil
	}
	var ignored []string
	q.Filters = slices.Clone(q.Filters)
	for _, f := range filters {
		op, ok := filterOp(spec, f)
		if !ok {
			ignored = append(ignored, f.Field)
			continue
		}
		q.Filters = append(q.Filters, module.DatasetFilterValue{Field: f.Field, Op: op, Values: slices.Clone(f.Values)})
	}
	return q, ignored
}

// filterOp is the operator a dashboard filter takes on a dataset: eq for one value (in when eq is not allowed), in
// for several; false when the dataset has no such filter or allows neither.
func filterOp(spec module.DatasetSpec, f DashboardFilter) (string, bool) {
	fs, ok := spec.Filter(f.Field)
	if !ok {
		return "", false
	}
	ops := fs.Ops
	if len(ops) == 0 {
		ops = []string{module.FilterEq, module.FilterNe, module.FilterIn}
	}
	if len(f.Values) == 1 && slices.Contains(ops, module.FilterEq) {
		return module.FilterEq, true
	}
	if slices.Contains(ops, module.FilterIn) {
		return module.FilterIn, true
	}
	return "", false
}

// validateFilters checks the shape of dashboard filters and that at least one visible source can apply each one;
// a value the dataset refuses shows up as that source's validation_failed error.
func (m *Module) validateFilters(ctx context.Context, d Definition, filters []DashboardFilter, param string) error {
	if len(filters) == 0 {
		return nil
	}
	if len(filters) > maxDashboardFilters {
		return apierr.Validation(filterErr(param, apierr.FieldOutOfRange, fmt.Sprintf("At most %d dashboard filters", maxDashboardFilters)))
	}
	by, _, err := m.catalog(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, f := range filters {
		if f.Field == "" || seen[f.Field] {
			return apierr.Validation(filterErr(param, apierr.FieldDuplicate, "Each filter field must be given once"))
		}
		seen[f.Field] = true
		if len(f.Values) == 0 || len(f.Values) > maxDashboardFilterValues {
			return apierr.Validation(filterErr(param, apierr.FieldOutOfRange, fmt.Sprintf("A filter has 1 to %d values", maxDashboardFilterValues)))
		}
		for _, v := range f.Values {
			if v == "" || len([]rune(v)) > maxDashboardFilterValue {
				return apierr.Validation(filterErr(param, apierr.FieldInvalidFormat, fmt.Sprintf("A filter value has 1 to %d characters", maxDashboardFilterValue)))
			}
		}
		usable := false
		for _, s := range d.Sources {
			if spec, ok := by[s.DatasetID]; ok {
				if _, ok := filterOp(spec, f); ok {
					usable = true
					break
				}
			}
		}
		if !usable {
			return apierr.Validation(filterErr(param, apierr.FieldNotFoundReference, fmt.Sprintf("No source of this dashboard can be filtered by %q", f.Field)))
		}
	}
	return nil
}

// filterErr points a dashboard filter error at the body (JSON pointer, preview) or the query parameter (run).
func filterErr(where, code, msg string) apierr.FieldError {
	if strings.HasPrefix(where, "/") {
		return apierr.Field(where, code, msg)
	}
	return apierr.Param(where, code, msg)
}

// parseFilterParams reads repeated filter=<field>:<value> query parameters; values of one field are merged.
func parseFilterParams(raw []string) ([]DashboardFilter, error) {
	var out []DashboardFilter
	idx := map[string]int{}
	for _, p := range raw {
		field, value, ok := strings.Cut(p, ":")
		if !ok || field == "" || value == "" {
			return nil, apierr.Validation(apierr.Param("filter", apierr.FieldInvalidFormat, "filter must be <field>:<value>"))
		}
		if i, ok := idx[field]; ok {
			out[i].Values = append(out[i].Values, value)
			continue
		}
		idx[field] = len(out)
		out = append(out, DashboardFilter{Field: field, Values: []string{value}})
	}
	return out, nil
}

func (m *Module) sourceError(ctx context.Context, id string, err error) *SourceError {
	var pe *module.PermissionError
	var qe *module.DatasetQueryError
	switch {
	case errors.As(err, &pe):
		return &SourceError{Code: "permission_denied", RequiredPermission: pe.Permission}
	case errors.Is(err, module.ErrNotFound):
		return &SourceError{Code: "not_found"}
	case errors.As(err, &qe):
		return &SourceError{Code: "validation_failed", Detail: qe.Pointer + ": " + qe.Message}
	}
	if e, ok := apierr.As(err); ok && e.Code == "unavailable" {
		return &SourceError{Code: "unavailable", Detail: "The dataset query timed out or the server is busy"}
	}
	m.log.ErrorContext(ctx, "report source failed", "dataset", id, "err", err.Error())
	return &SourceError{Code: "unavailable"}
}

func (m *Module) handlePreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Definition Definition        `json:"definition"`
		Filters    []DashboardFilter `json:"filters"`
	}
	if err := validate.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.validateDefinition(r.Context(), body.Definition, "/definition"); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.validateFilters(r.Context(), body.Definition, body.Filters, "/filters"); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	srcs, err := m.run(r.Context(), body.Definition, body.Filters)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, RunResult{Chart: body.Definition.Chart, Sources: srcs})
}

func (m *Module) handleRun(w http.ResponseWriter, r *http.Request) {
	rep, err := m.visible(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	def := rep.Definition
	if rawDays := strings.TrimSpace(r.URL.Query().Get("range_days")); rawDays != "" {
		days, convErr := strconv.Atoi(rawDays)
		if convErr != nil || days < 1 || days > maxRangeDay {
			httpx.Fail(w, r, apierr.Validation(apierr.Param("range_days", apierr.FieldOutOfRange, fmt.Sprintf("range_days must be between 1 and %d", maxRangeDay))))
			return
		}
		def.RangeDays = days
	}
	filters, err := parseFilterParams(r.URL.Query()["filter"])
	if err == nil {
		err = m.validateFilters(r.Context(), def, filters, "filter")
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	srcs, err := m.run(r.Context(), def, filters)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, RunResult{ReportID: &rep.ID, Chart: def.Chart, Sources: srcs})
}

// ---- storage ----

const reportCols = `id, name, description, owner_user_id, is_shared, definition, version, created_at, updated_at`

func scanReport(row pgx.Row, me uuid.UUID) (Report, error) {
	var rep Report
	var def []byte
	err := row.Scan(&rep.ID, &rep.Name, &rep.Description, &rep.OwnerUserID, &rep.IsShared, &def, &rep.Version, &rep.CreatedAt, &rep.UpdatedAt)
	if err != nil {
		return rep, err
	}
	if err := json.Unmarshal(def, &rep.Definition); err != nil {
		return rep, err
	}
	if rep.Definition.Sources == nil {
		rep.Definition.Sources = []Source{}
	}
	rep.IsBuiltin = rep.OwnerUserID == nil
	rep.IsMine = rep.OwnerUserID != nil && *rep.OwnerUserID == me
	return rep, nil
}

func reportID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "report_id"))
	if err != nil {
		return uuid.Nil, apierr.NotFound()
	}
	return id, nil
}

// visible loads a report the caller may see (own, shared or built-in); any other id is 404.
func (m *Module) visible(r *http.Request) (Report, error) {
	me, err := actorID(r.Context())
	if err != nil {
		return Report{}, err
	}
	id, err := reportID(r)
	if err != nil {
		return Report{}, err
	}
	rep, err := scanReport(m.deps.DB.QueryRow(r.Context(), `SELECT `+reportCols+` FROM core.reports
		WHERE id = $1 AND (owner_user_id = $2 OR owner_user_id IS NULL OR is_shared)`, id, me), me)
	return rep, db.NotFound(err)
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	me, err := actorID(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rows, err := m.deps.DB.Query(r.Context(), `SELECT `+reportCols+` FROM (
			(SELECT * FROM core.reports WHERE owner_user_id = $1 ORDER BY updated_at DESC, id LIMIT $2)
			UNION
			(SELECT * FROM core.reports WHERE (is_shared OR owner_user_id IS NULL) ORDER BY updated_at DESC, id LIMIT $2)
		) r ORDER BY (owner_user_id = $1) DESC NULLS LAST, updated_at DESC, id LIMIT $2`, me, listLimit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Report, error) { return scanReport(row, me) })
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pagination.WriteSlice(w, r, "reports", items, "reports")
}

func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	rep, err := m.visible(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, rep.Version)
	httpx.JSON(w, http.StatusOK, rep)
}

type createBody struct {
	Name        string     `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Description string     `json:"description" validate:"trim,runes=0..500" code:"invalid_format" msg:"Description must be at most 500 characters"`
	IsShared    bool       `json:"is_shared"`
	Definition  Definition `json:"definition"`
}

func change(action string, rep Report, diff map[string]any) *module.Change {
	if diff == nil {
		return nil
	}
	return &module.Change{Audit: module.AuditEntry{Action: "reports." + action, TargetType: "report", TargetID: rep.ID, Changes: diff}}
}

func (m *Module) handleCreate(w http.ResponseWriter, r *http.Request) {
	me, err := actorID(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body createBody
	if err := validate.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.validateDefinition(r.Context(), body.Definition, "/definition"); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	def, _ := json.Marshal(body.Definition)
	now := m.now()
	rep, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Report, *module.Change, error) {
		rep, err := scanReport(tx.QueryRow(r.Context(), `INSERT INTO core.reports (id, name, description, owner_user_id, is_shared, definition, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $7) RETURNING `+reportCols, db.NewID(), body.Name, body.Description, me, body.IsShared, def, now), me)
		return rep, change("create", rep, map[string]any{"name": rep.Name, "description": rep.Description, "is_shared": rep.IsShared, "chart": rep.Definition.Chart}), err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, rep.Version)
	w.Header().Set("Location", "/api/v1/reports/"+rep.ID.String())
	httpx.JSON(w, http.StatusCreated, rep)
}

// editable is a report the caller owns; a built-in or someone else's shared report is 403, an invisible one 404.
func (m *Module) editable(ctx context.Context, tx pgx.Tx, id, me uuid.UUID) (Report, error) {
	rep, err := scanReport(tx.QueryRow(ctx, `SELECT `+reportCols+` FROM core.reports
		WHERE id = $1 AND (owner_user_id = $2 OR owner_user_id IS NULL OR is_shared) FOR UPDATE`, id, me), me)
	if err != nil {
		return rep, db.NotFound(err)
	}
	if !rep.IsMine {
		return rep, apierr.PermissionDenied("reports:write").WithDetail("Only the owner can change this report")
	}
	return rep, nil
}

type reportRow struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	IsShared    bool       `json:"is_shared"`
	Definition  Definition `json:"definition"`
}

func (m *Module) handlePatch(w http.ResponseWriter, r *http.Request) {
	me, err := actorID(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := reportID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var patch struct {
		Name        *string     `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
		Description *string     `json:"description" validate:"trim,runes=0..500" code:"invalid_format" msg:"Description must be at most 500 characters"`
		IsShared    *bool       `json:"is_shared"`
		Definition  *Definition `json:"definition"`
	}
	if err := validate.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if patch.Definition != nil {
		if err := m.validateDefinition(r.Context(), *patch.Definition, "/definition"); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	rows := crud.Rows[Report]{
		Version: func(x Report) int64 { return x.Version },
		Lock:    func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Report, error) { return m.editable(ctx, tx, id, me) },
		Store: func(ctx context.Context, tx pgx.Tx, next Report) (Report, error) {
			def, _ := json.Marshal(next.Definition)
			rep, err := scanReport(tx.QueryRow(ctx, `UPDATE core.reports SET name = $3, description = $4, is_shared = $5,
				definition = $6, updated_at = $7, version = version + 1 WHERE id = $1 AND version = $2 RETURNING `+reportCols,
				next.ID, next.Version, next.Name, next.Description, next.IsShared, def, m.now()), me)
			if db.IsNoRows(err) {
				return rep, apierr.ETagMismatch()
			}
			return rep, err
		},
	}
	rep, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Report, *module.Change, error) {
		rep, diff, err := rows.Update(r, tx, id, func(next *Report) error {
			row := reportRow{Name: next.Name, Description: next.Description, IsShared: next.IsShared, Definition: next.Definition}
			if err := crud.Apply(&row, &patch); err != nil {
				return err
			}
			next.Name, next.Description, next.IsShared, next.Definition = row.Name, row.Description, row.IsShared, row.Definition
			return nil
		}, "name", "description", "is_shared", "definition")
		if diff != nil {
			if _, ok := diff["definition"]; ok {
				delete(diff, "definition")
				diff["chart"] = rep.Definition.Chart
			}
		}
		return rep, change("update", rep, diff), err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, rep.Version)
	httpx.JSON(w, http.StatusOK, rep)
}

func (m *Module) handleDelete(w http.ResponseWriter, r *http.Request) {
	me, err := actorID(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := reportID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	_, err = module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Report, *module.Change, error) {
		rep, err := scanReport(tx.QueryRow(r.Context(), `SELECT `+reportCols+` FROM core.reports
			WHERE id = $1 AND (owner_user_id = $2 OR owner_user_id IS NULL OR is_shared) FOR UPDATE`, id, me), me)
		if err != nil {
			return rep, nil, db.NotFound(err)
		}
		if rep.IsBuiltin {
			if m.deps.Authz == nil || m.deps.Authz.Check(r.Context(), "reports:manage", nil) != nil {
				return rep, nil, apierr.PermissionDenied("reports:manage").WithDetail("Deleting a built-in report removes it for every user")
			}
		} else if !rep.IsMine {
			return rep, nil, apierr.PermissionDenied("reports:write").WithDetail("Only the owner can delete this report")
		}
		if err := etag.CheckIfMatch(r, rep.Version); err != nil {
			return rep, nil, err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM core.reports WHERE id = $1`, id); err != nil {
			return rep, nil, err
		}
		return rep, change("delete", rep, map[string]any{"name": rep.Name, "is_shared": rep.IsShared}), nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
