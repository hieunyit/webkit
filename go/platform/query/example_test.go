package query_test

import (
	"fmt"
	"net/url"

	"github.com/hieunyit/webkit/go/platform/query"
)

func ExampleSchema_Parse() {
	s := query.Schema{
		Fields:        map[string]query.FieldSpec{"status": {Column: "r.status", Kind: query.KindString, Enum: []string{"active", "archived"}}},
		SearchColumns: []string{"r.name"},
		SortFields:    map[string]string{"name": "r.name"},
		IDColumn:      "r.id",
	}
	res, err := s.Parse(url.Values{"status": {"active"}, "q": {"db"}, "order_by": {"-name"}}, 1)
	if err != nil {
		panic(err)
	}
	fmt.Println(res.WhereSQL)
	fmt.Println(res.OrderBySQL)
	fmt.Println(res.Args)

	_, err = s.Parse(url.Values{"color": {"red"}}, 1)
	fmt.Println(err)
	// Output:
	// r.status = $1 AND (r.name ILIKE $2 ESCAPE '\')
	// r.name DESC, r.id ASC
	// [active %db%]
	// invalid_request: Unsupported filter parameter "color"
}
