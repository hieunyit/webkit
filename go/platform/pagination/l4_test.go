package pagination

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/platform/query"
)

type l4Inner struct {
	ID        uuid.UUID `db:"id" json:"id"`
	CreatedAt time.Time `db:"created_at" json:"created"`
}

// l4Row embeds the sqlc row like a module API type; name has only a json tag (fallback).
type l4Row struct {
	l4Inner
	Name  string `json:"name"`
	Extra string `json:"extra,omitempty"`
}

var l4Schema = query.Schema{
	SortFields:  map[string]string{"name": "r.name", "created_at": "r.created_at", "id": "r.id"},
	DefaultSort: []query.SortTerm{{Field: "created_at", Column: "r.created_at", Desc: true}},
	IDColumn:    "r.id",
}

// L4: RowKey reads sort keys from db (else json) tags through embedded structs; a missing column is an error.
func TestL4_RowKeyFromTags(t *testing.T) {
	now := time.Now()
	row := l4Row{l4Inner: l4Inner{ID: uuid.New(), CreatedAt: now}, Name: "n"}
	l, err := ParseList(httptest.NewRequest("GET", "/x?order_by=name", nil), NewKeysetCodec([]byte("k")), l4Schema)
	if err != nil {
		t.Fatal(err)
	}
	key, err := RowKey[l4Row](append(l.Query.Sorts, query.SortTerm{Field: "created_at", Column: "r.created_at"}))
	if err != nil || key(row, "name") != "n" || key(row, "id") != row.ID || key(row, "created_at") != now {
		t.Fatalf("keys: %v", err)
	}
	if _, err := RowKey[l4Row]([]query.SortTerm{{Field: "x", Column: "r.missing"}}); err == nil {
		t.Fatal("missing column must fail")
	}
}

// L4: ListSource without Key pages with reflected keys; Expand rejects unknown values before querying (400), runs
// each requested hook once on the page, and a hook error fails the request.
func TestL4_ServeListExpandAndDefaultKey(t *testing.T) {
	codec := NewKeysetCodec([]byte("k"))
	base := time.Now()
	all := []l4Row{}
	for i := range 5 {
		all = append(all, l4Row{l4Inner: l4Inner{ID: uuid.New(), CreatedAt: base.Add(-time.Duration(i) * time.Second)}, Name: "n"})
	}
	fetched, calls := 0, 0
	src := ListSource[l4Row]{
		Fetch: func(_ context.Context, where string, args []any, _ string, limit int) ([]l4Row, error) {
			fetched++
			start := 0
			if len(args) > 0 { // keyset: rows strictly after the cursor's created_at (all distinct here)
				c, _ := time.Parse(time.RFC3339Nano, args[0].(string))
				for start < len(all) && !all[start].CreatedAt.Before(c) {
					start++
				}
			}
			return all[start:min(start+limit, len(all))], nil
		},
		Expand: map[string]func(context.Context, []l4Row) error{
			"extra": func(_ context.Context, items []l4Row) error {
				calls++
				for i := range items {
					items[i].Extra = "x"
				}
				return nil
			},
			"fail": func(context.Context, []l4Row) error { return errors.New("hook down") },
		},
	}
	run := func(q string) (Page[l4Row], error) {
		pg, _, err := RunList(httptest.NewRequest("GET", "/x?"+q, nil), codec, l4Schema, src)
		return pg, err
	}
	if _, err := run("expand=secrets"); !apierr.HasCode(err, apierr.CodeInvalidRequest) || fetched != 0 {
		t.Fatalf("unknown expand: %v fetched=%d", err, fetched)
	}
	pg, err := run("page_size=2&expand=extra,extra")
	if err != nil || len(pg.Items) != 2 || pg.Items[1].Extra != "x" || calls != 1 || pg.NextPageToken == "" {
		t.Fatalf("page 1: %v %+v calls=%d", err, pg, calls)
	}
	pg2, err := run("page_size=2&page_token=" + url.QueryEscape(pg.NextPageToken))
	if err != nil || len(pg2.Items) != 2 || pg2.Items[0].ID != all[2].ID || pg2.Items[0].Extra != "" {
		t.Fatalf("page 2 (cursor from reflected keys): %v %+v", err, pg2)
	}
	if _, err := run("expand=fail"); err == nil {
		t.Fatal("hook error must fail the list")
	}
	bad := ListSource[struct{ X int }]{Fetch: func(context.Context, string, []any, string, int) ([]struct{ X int }, error) {
		t.Fatal("must not query with an unusable sort key")
		return nil, nil
	}}
	if _, _, err := RunList(httptest.NewRequest("GET", "/x", nil), codec, l4Schema, bad); !apierr.HasCode(err, apierr.CodeInternal) {
		t.Fatalf("no field for sort column: %v", err)
	}
}
