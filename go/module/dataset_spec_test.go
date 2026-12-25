package module

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func r2Spec() DatasetSpec {
	return DatasetSpec{
		ID: "inv.resources", Title: I18n{"vi": "Tài nguyên", "en": "Resources"},
		Metrics:     []DatasetMetric{{Name: "count", Type: DatasetInteger, Aggregation: AggCount}},
		Dimensions:  []DatasetDimension{{Name: "day", Type: DatasetDate}, {Name: "kind", Type: DatasetString}},
		Filters:     []DatasetFilter{{Name: "kind", Type: DatasetString, Values: []string{"server", "database"}}, {Name: "n", Type: DatasetInteger, Ops: []string{FilterGte}}},
		Permissions: []string{"resource:read"}, TimeDimension: "day", DefaultDays: 7, MaxDays: 31, MaxRows: 50,
	}
}

func TestR_2_DatasetSpecValidate(t *testing.T) {
	if err := r2Spec().Validate(); err != nil {
		t.Fatal(err)
	}
	bad := r2Spec()
	bad.ID, bad.Metrics, bad.Permissions, bad.TimeDimension = "Bad", nil, nil, "kind"
	err := bad.Validate()
	for _, want := range []string{"id must be", "at least one metric", "at least one permission", "time_dimension"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
	weak := r2Spec()
	weak.RowLevelPermission = "resource:read"
	if err := weak.Validate(); err == nil || !strings.Contains(err.Error(), "row_level_permission") {
		t.Errorf("row-level permission must be stronger: %v", err)
	}

	drill := r2Spec()
	drill.DrillDown = &DatasetDrillDown{Path: "/p/inv/resources", Query: map[string]string{"tab": "list"},
		Params: []DatasetDrillParam{{Param: "kind", Dimension: "kind"}, {Param: "from", Dimension: "day"}}, FromParam: "from", ToParam: "to"}
	if err := drill.Validate(); err != nil {
		t.Fatalf("valid drill-down: %v", err)
	}
	for path, want := range map[string]string{"https://evil.example/x": "drill_down.path", "//evil.example": "drill_down.path",
		"/admin?tab=x": "drill_down.path", "admin": "drill_down.path"} {
		d := r2Spec()
		d.DrillDown = &DatasetDrillDown{Path: path, Params: []DatasetDrillParam{{Param: "kind", Dimension: "kind"}}}
		if err := d.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("path %q: want %q in %v", path, want, err)
		}
	}
	d := r2Spec()
	d.TimeDimension = ""
	d.DrillDown = &DatasetDrillDown{Path: "/x", Params: []DatasetDrillParam{{Param: "Bad", Dimension: "nope"}}, FromParam: "from"}
	err = d.Validate()
	for _, want := range []string{`invalid parameter "Bad"`, `"nope" is not a dimension`, "need a time_dimension"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
	d.DrillDown = &DatasetDrillDown{Path: "/x"}
	if err := d.Validate(); err == nil || !strings.Contains(err.Error(), "at least one is required") {
		t.Errorf("drill-down without params: %v", err)
	}
}

func TestR_2_DatasetNormalize(t *testing.T) {
	s := r2Spec()
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	q, err := s.Normalize(DatasetQuery{GroupBy: []string{"kind"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if q.Limit != 50 || len(q.Metrics) != 1 || q.To.Format(time.DateOnly) != "2026-12-24" || q.From.Format(time.DateOnly) != "2026-12-17" {
		t.Fatalf("defaults: %+v from=%v to=%v", q, q.From, q.To)
	}
	if len(q.OrderBy) != 1 || q.OrderBy[0].Field != "kind" {
		t.Fatalf("default order: %+v", q.OrderBy)
	}
	from := now.AddDate(0, 0, -40)
	cases := []struct {
		q    DatasetQuery
		ptr  string
		code string
	}{
		{DatasetQuery{Metrics: []string{"email"}}, "/metrics/0", "unknown_field"},
		{DatasetQuery{GroupBy: []string{"owner_email"}}, "/group_by/0", "unknown_field"},
		{DatasetQuery{Filters: []DatasetFilterValue{{Field: "owner", Values: []string{"x"}}}}, "/filters/0/field", "unknown_field"},
		{DatasetQuery{Filters: []DatasetFilterValue{{Field: "kind", Values: []string{"cluster"}}}}, "/filters/0/values/0", "not_in_enum"},
		{DatasetQuery{Filters: []DatasetFilterValue{{Field: "kind", Op: FilterGte, Values: []string{"server"}}}}, "/filters/0/op", "not_in_enum"},
		{DatasetQuery{Filters: []DatasetFilterValue{{Field: "n", Op: FilterGte, Values: []string{"1; DROP TABLE x"}}}}, "/filters/0/values/0", "invalid_format"},
		{DatasetQuery{From: &from}, "/start_at", "out_of_range"},
		{DatasetQuery{Limit: 51}, "/limit", "out_of_range"},
		{DatasetQuery{OrderBy: []DatasetOrder{{Field: "kind"}}}, "/order_by/0/field", "unknown_field"},
		{DatasetQuery{RowLevel: true}, "/is_row_level", "not_in_enum"},
	}
	for _, c := range cases {
		_, err := s.Normalize(c.q, now)
		var qe *DatasetQueryError
		if !errors.As(err, &qe) || qe.Pointer != c.ptr || qe.Code != c.code {
			t.Errorf("%+v: got %v, want %s %s", c.q, err, c.ptr, c.code)
		}
	}
}

// TestR_2_ApprovalHashUnchanged: the R2 capability fields are omitted when empty, so a manifest without them keeps
// the approval hash it had before R2 (no forced re-approval on upgrade); a manifest using them hashes them.
func TestR_2_ApprovalHashUnchanged(t *testing.T) {
	c := Capabilities{Routes: []string{"/x"}, Permissions: []string{"x:read"}}
	b, _ := json.Marshal(c.Canonical())
	if strings.Contains(string(b), "datasets") {
		t.Fatalf("empty datasets fields must not be hashed: %s", b)
	}
	with := c
	with.Datasets = []string{"x.items"}
	if with.Hash() == c.Hash() {
		t.Fatal("datasets must change the hash")
	}
	read := c
	read.DatasetsRead = []string{"core.*"}
	if read.Hash() == c.Hash() || read.Hash() == with.Hash() {
		t.Fatal("datasets_read must change the hash")
	}
}

func TestR_2_ManifestDatasets(t *testing.T) {
	m := PluginManifest{ID: "rep", Name: I18n{"vi": "a", "en": "a"}, Version: "1.0.0",
		Capabilities: Capabilities{Datasets: []string{"rep.ok", "other.x"}, DatasetsRead: []string{"*", "core.*", "inventory.resources", "bad id"}}}
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), `"other.x"`) || !strings.Contains(err.Error(), `"bad id"`) || strings.Contains(err.Error(), `"core.*"`) {
		t.Fatalf("got %v", err)
	}
}
