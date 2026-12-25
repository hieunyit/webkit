package dataset

import (
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

func TestR_2_BuildBindsEveryValue(t *testing.T) {
	spec := module.DatasetSpec{
		ID: "inv.resources", Title: module.I18n{"vi": "a", "en": "a"},
		Metrics:     []module.DatasetMetric{{Name: "count", Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions:  []module.DatasetDimension{{Name: "day", Type: module.DatasetDate}, {Name: "kind", Type: module.DatasetString}},
		Filters:     []module.DatasetFilter{{Name: "kind", Type: module.DatasetString}},
		Permissions: []string{"resource:read"}, TimeDimension: "day", MaxRows: 10,
	}
	q, err := spec.Normalize(module.DatasetQuery{
		GroupBy: []string{"day", "kind"},
		Filters: []module.DatasetFilterValue{{Field: "kind", Op: module.FilterIn, Values: []string{"x'); DROP TABLE t; --", "db"}}},
		OrderBy: []module.DatasetOrder{{Field: "count", Desc: true}},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sql, args, err := Build(spec, q, Source{
		From: "inventory.resources r", Where: []string{"r.scope_id = ANY($1)"}, Args: []any{"scopes"},
		Columns: map[string]string{"day": "r.created_at::date", "kind": "r.kind"},
		Metrics: map[string]string{"count": "count(*)"}, Time: "r.created_at",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sql, "DROP") {
		t.Fatalf("user value in SQL text: %s", sql)
	}
	for _, want := range []string{
		`SELECT to_char(s."day", 'YYYY-MM-DD') AS "day", s."kind" AS "kind", s."count" FROM (SELECT r.created_at::date AS "day", r.kind AS "kind", (count(*))::bigint AS "count"`,
		"(r.scope_id = ANY($1)) AND (r.created_at >= $2) AND (r.created_at < $3) AND (r.kind = ANY($4))",
		"GROUP BY 1, 2) s", `ORDER BY s."count" DESC NULLS LAST`, "LIMIT $5",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q in %s", want, sql)
		}
	}
	if len(args) != 5 || args[4] != int64(11) {
		t.Fatalf("args %v (limit+1 fetched to detect truncation)", args)
	}
	if _, _, err := Build(spec, q, Source{From: "t", Columns: map[string]string{"day": "d"}, Metrics: map[string]string{"count": "count(*)"}, Time: "t"}); err == nil {
		t.Fatal("a dimension without SQL must fail")
	}
}

// TestR_2_MinCountHaving (review Low): Source.MinCount drops small buckets with a bound HAVING.
func TestR_2_MinCountHaving(t *testing.T) {
	spec := module.DatasetSpec{ID: "core.x", Title: module.I18n{"vi": "a", "en": "a"},
		Metrics:     []module.DatasetMetric{{Name: "count", Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions:  []module.DatasetDimension{{Name: "kind", Type: module.DatasetString}},
		Permissions: []string{"x:read"}}
	q, _ := spec.Normalize(module.DatasetQuery{GroupBy: []string{"kind"}}, time.Now())
	sql, args, err := Build(spec, q, Source{From: "t", Columns: map[string]string{"kind": "t.kind"}, Metrics: map[string]string{"count": "count(*)"}, MinCount: 5})
	if err != nil || !strings.Contains(sql, "GROUP BY 1 HAVING count(*) >= $1) s") || args[0] != int64(5) {
		t.Fatalf("%v %s %v", err, sql, args)
	}
}
