package pagination

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestQ1_IncludeTotalSkipsCountOnSinglePage: total_size stays exact; when the first page already holds the whole
// result it is the count and count(*) does not run. Past one page (more rows, or any later page) it runs.
func TestQ1_IncludeTotalSkipsCountOnSinglePage(t *testing.T) {
	codec := NewKeysetCodec([]byte("k"))
	base := time.Now()
	all := []l4Row{}
	for i := range 5 {
		all = append(all, l4Row{l4Inner: l4Inner{ID: uuid.New(), CreatedAt: base.Add(-time.Duration(i) * time.Second)}, Name: "n"})
	}
	counts := 0
	src := ListSource[l4Row]{
		Fetch: func(_ context.Context, _ string, args []any, _ string, limit int) ([]l4Row, error) {
			start := 0
			if len(args) > 0 {
				c, _ := time.Parse(time.RFC3339Nano, args[0].(string))
				for start < len(all) && !all[start].CreatedAt.Before(c) {
					start++
				}
			}
			return all[start:min(start+limit, len(all))], nil
		},
		Count: func(context.Context, string, []any) (int64, error) { counts++; return int64(len(all)), nil },
	}
	run := func(q string) Page[l4Row] {
		pg, _, err := RunList(httptest.NewRequest("GET", "/x?"+q, nil), codec, l4Schema, src)
		if err != nil {
			t.Fatal(err)
		}
		return pg
	}
	if pg := run("page_size=10&include_total=true"); pg.TotalSize == nil || *pg.TotalSize != 5 || counts != 0 {
		t.Fatalf("single page: total=%v counts=%d", pg.TotalSize, counts)
	}
	if pg := run("page_size=5&include_total=true"); pg.TotalSize == nil || *pg.TotalSize != 5 || counts != 0 || pg.NextPageToken != "" {
		t.Fatalf("exactly one full page: total=%v counts=%d", pg.TotalSize, counts)
	}
	pg := run("page_size=2&include_total=true")
	if pg.TotalSize == nil || *pg.TotalSize != 5 || counts != 1 {
		t.Fatalf("first of several pages: total=%v counts=%d", pg.TotalSize, counts)
	}
	if pg2 := run("page_size=2&include_total=true&page_token=" + url.QueryEscape(pg.NextPageToken)); pg2.TotalSize == nil || *pg2.TotalSize != 5 || counts != 2 {
		t.Fatalf("later page: total=%v counts=%d", pg2.TotalSize, counts)
	}
	if pg := run("page_size=10"); pg.TotalSize != nil || counts != 2 {
		t.Fatalf("no include_total: total=%v counts=%d", pg.TotalSize, counts)
	}
}
