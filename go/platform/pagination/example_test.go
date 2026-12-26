package pagination_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/query"
)

func ExampleServeList() {
	type item struct {
		ID   string `json:"id" db:"id"`
		Name string `json:"name" db:"name"`
	}
	schema := query.Schema{
		SortFields:  map[string]string{"name": "r.name"},
		DefaultSort: []query.SortTerm{{Field: "name", Column: "r.name"}},
		IDColumn:    "r.id",
	}
	codec := pagination.NewKeysetCodec([]byte("example-key")) // a module uses Deps.Pages
	src := pagination.ListSource[item]{
		Fetch: func(_ context.Context, where string, _ []any, orderBy string, limit int) ([]item, error) {
			fmt.Printf("SELECT ... WHERE %s ORDER BY %s LIMIT %d\n", where, orderBy, limit)
			return []item{{"1", "a"}, {"2", "b"}, {"3", "c"}}[:limit], nil
		},
	}
	w := httptest.NewRecorder()
	pagination.ServeList(w, httptest.NewRequest(http.MethodGet, "/api/v1/items?page_size=2", nil), codec, schema, src)

	var page pagination.Page[item]
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		panic(err)
	}
	fmt.Println(w.Code, len(page.Items), page.NextPageToken != "")
	// Output:
	// SELECT ... WHERE TRUE ORDER BY r.name ASC, r.id ASC LIMIT 3
	// 200 2 true
}

func ExampleSlice() {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/kinds?page_size=2&include_total=true", nil)
	page, err := pagination.Slice(r, "example", []string{"server", "database", "cluster"})
	if err != nil {
		panic(err)
	}
	fmt.Println(page.Items, *page.TotalSize, page.NextPageToken != "")
	// Output: [server database] 3 true
}
