package pagination

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/query"
)

var l1Schema = query.Schema{
	Fields:      map[string]query.FieldSpec{"kind": {Column: "kind", Kind: query.KindString}},
	SortFields:  map[string]string{"name": "name", "created_at": "created_at", "id": "id"},
	DefaultSort: []query.SortTerm{{Field: "created_at", Column: "created_at", Desc: true}},
	IDColumn:    "id",
}

type l1Row struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"created_at"`
}

func l1Key(r l1Row, field string) any {
	switch field {
	case "name":
		return r.Name
	case "created_at":
		return r.CreatedAt
	}
	return r.ID
}

// L1 (D1): ParseList + And/AndScope + Where/CountWhere build consistent placeholders; ListPage signs a cursor that
// ParseList accepts only with the same filters.
func TestL_D1_ListSpecUnit(t *testing.T) {
	codec := NewKeysetCodec([]byte("k"))
	req := httptest.NewRequest("GET", "/x?kind=a&page_size=2", nil)
	l, err := ParseList(req, codec, l1Schema)
	if err != nil {
		t.Fatal(err)
	}
	l.AndScope(module.ScopeSet{IDs: []uuid.UUID{uuid.New()}}, "scope_id")
	l.And("owner = "+l.Arg("me"), nil...)
	where, args, err := l.Where()
	if err != nil || where != "kind = $1 AND (scope_id = ANY($2)) AND (owner = $3)" || len(args) != 3 || l.Limit() != 3 {
		t.Fatalf("%q %v %v", where, args, err)
	}
	now := time.Now()
	rows := []l1Row{{uuid.New(), "a", "a", now}, {uuid.New(), "b", "a", now.Add(-time.Second)}, {uuid.New(), "c", "a", now.Add(-2 * time.Second)}}
	pg := ListPage(l, rows, l1Key, nil)
	if len(pg.Items) != 2 || pg.NextPageToken == "" {
		t.Fatalf("%+v", pg)
	}
	next := httptest.NewRequest("GET", "/x?kind=a&page_size=2&page_token="+url.QueryEscape(pg.NextPageToken), nil)
	l2, err := ParseList(next, codec, l1Schema)
	if err != nil {
		t.Fatal(err)
	}
	where, args, _ = l2.Where()
	if !strings.Contains(where, "created_at <= $2") || len(args) != 3 {
		t.Fatalf("%q %v", where, args)
	}
	if cw, ca := l2.CountWhere(); cw != "kind = $1" || len(ca) != 1 {
		t.Fatalf("count %q %v", cw, ca)
	}
	other := httptest.NewRequest("GET", "/x?kind=b&page_token="+url.QueryEscape(pg.NextPageToken), nil)
	if _, err := ParseList(other, codec, l1Schema); err == nil {
		t.Fatal("token replayed with another filter accepted")
	}
	if _, err := ParseList(req, nil, l1Schema); err == nil {
		t.Fatal("nil codec accepted")
	}
}

// L1 (D1): ServeList pages a real table end to end (timestamptz/uuid cursor values sent back as text).
func TestL_D1_ServeListDB(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE TEMP TABLE IF NOT EXISTS l1_items (id uuid PRIMARY KEY, name text NOT NULL, kind text NOT NULL, created_at timestamptz NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	// temp tables are per connection: pin one connection for the whole test
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, _ = conn.Exec(ctx, `CREATE TEMP TABLE IF NOT EXISTS l1_items (id uuid PRIMARY KEY, name text NOT NULL, kind text NOT NULL, created_at timestamptz NOT NULL)`)
	base := time.Now().UTC().Truncate(time.Microsecond)
	for i := 0; i < 7; i++ {
		ts := base.Add(-time.Duration(i/2) * time.Second) // pairs share created_at: tie-break on id
		if _, err := conn.Exec(ctx, `INSERT INTO l1_items VALUES ($1,$2,'a',$3)`, uuid.New(), fmt.Sprintf("n%d", i), ts); err != nil {
			t.Fatal(err)
		}
	}
	codec := NewKeysetCodec([]byte("k"))
	src := ListSource[l1Row]{
		Fetch: func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]l1Row, error) {
			rows, err := conn.Query(ctx, fmt.Sprintf(`SELECT id,name,kind,created_at FROM l1_items WHERE %s ORDER BY %s LIMIT %d`, where, orderBy, limit), args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			var out []l1Row
			for rows.Next() {
				var r l1Row
				if err := rows.Scan(&r.ID, &r.Name, &r.Kind, &r.CreatedAt); err != nil {
					return nil, err
				}
				out = append(out, r)
			}
			return out, rows.Err()
		},
		Count: func(ctx context.Context, where string, args []any) (n int64, err error) {
			err = conn.QueryRow(ctx, `SELECT count(*) FROM l1_items WHERE `+where, args...).Scan(&n)
			return
		},
		Key: l1Key,
	}
	for _, order := range []string{"", "name", "-created_at"} {
		seen := map[uuid.UUID]bool{}
		tok := ""
		for page := 0; page < 10; page++ {
			q := "/x?kind=a&page_size=3&include_total=true&order_by=" + order + "&page_token=" + url.QueryEscape(tok)
			w := httptest.NewRecorder()
			ServeList(w, httptest.NewRequest("GET", q, nil), codec, l1Schema, src)
			if w.Code != 200 {
				t.Fatalf("%s: %d %s", order, w.Code, w.Body.String())
			}
			var pg Page[l1Row]
			_ = json.Unmarshal(w.Body.Bytes(), &pg)
			if pg.TotalSize == nil || *pg.TotalSize != 7 {
				t.Fatalf("total %v", pg.TotalSize)
			}
			for _, it := range pg.Items {
				if seen[it.ID] {
					t.Fatalf("%s: row repeated across pages", order)
				}
				seen[it.ID] = true
			}
			if tok = pg.NextPageToken; tok == "" {
				break
			}
		}
		if len(seen) != 7 {
			t.Fatalf("order %q: saw %d rows", order, len(seen))
		}
	}
}
