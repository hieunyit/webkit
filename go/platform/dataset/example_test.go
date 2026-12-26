package dataset_test

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/dataset"
)

func ExampleBuild() {
	spec := module.DatasetSpec{
		ID:          "items.stock",
		Title:       module.I18n{"vi": "Kho", "en": "Stock"},
		Permissions: []string{"item:read"},
		Scoped:      true,
		Metrics:     []module.DatasetMetric{{Name: "count", Label: module.I18n{"vi": "Số", "en": "Count"}, Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions:  []module.DatasetDimension{{Name: "kind", Label: module.I18n{"vi": "Loại", "en": "Kind"}, Type: module.DatasetString}},
		Filters:     []module.DatasetFilter{},
	}
	q, err := spec.Normalize(module.DatasetQuery{GroupBy: []string{"kind"}, Limit: 10}, time.Now())
	if err != nil {
		panic(err)
	}
	sql, args, err := dataset.Build(spec, q, dataset.Source{
		From:    "items.items r",
		Where:   []string{"r.scope_id = ANY($1)"}, // from module.Authz.ScopeFilter
		Args:    []any{[]uuid.UUID{}},
		Columns: map[string]string{"kind": "r.kind"},
		Metrics: map[string]string{"count": "count(*)"},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(sql)
	fmt.Println(len(args), args[1])
	// Output:
	// SELECT s."kind" AS "kind", s."count" FROM (SELECT r.kind AS "kind", (count(*))::bigint AS "count" FROM items.items r WHERE (r.scope_id = ANY($1)) GROUP BY 1) s ORDER BY s."kind" ASC NULLS LAST LIMIT $2
	// 2 11
}
