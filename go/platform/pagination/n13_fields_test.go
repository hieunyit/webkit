package pagination

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/platform/query"
)

type n13Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type n13Row struct {
	ID        uuid.UUID         `json:"id" db:"id"`
	Name      string            `json:"name" db:"name"`
	Size      int64             `json:"size"`
	Labels    map[string]string `json:"labels"`
	CreatedAt time.Time         `json:"created_at" db:"created_at"`
	Owner     *n13Ref           `json:"owner,omitempty"`
}

var n13Allow = []string{"name", "size", "labels.*", "created_at", "owner"}

func n13Expand() map[string]func(context.Context, []n13Row) error {
	return map[string]func(context.Context, []n13Row) error{"owner": func(_ context.Context, items []n13Row) error {
		for i := range items {
			items[i].Owner = &n13Ref{ID: "u1", Name: "Ann"}
		}
		return nil
	}}
}

func n13Item() n13Row {
	return n13Row{ID: uuid.MustParse("0193b5c2-0000-7000-8000-000000000001"), Name: "prod", Size: 9007199254740993,
		Labels: map[string]string{"env": "prod", "team": "a"}, CreatedAt: time.Unix(0, 0).UTC()}
}

func n13One(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	ServeOne(w, httptest.NewRequest("GET", url, nil), n13Item(), One[n13Row]{Fields: n13Allow, Expand: n13Expand()})
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

// #13 A50: sparse fieldsets on a single object: id always, dotted paths into maps, expanded members kept.
func TestN_13_ServeOneFields(t *testing.T) {
	code, m := n13One(t, "/x?fields=name,labels.env&expand=owner")
	if code != 200 {
		t.Fatalf("%d %v", code, m)
	}
	if len(m) != 4 || m["id"] == nil || m["name"] != "prod" || m["owner"] == nil {
		t.Fatalf("projection: %v", m)
	}
	if l, _ := m["labels"].(map[string]any); len(l) != 1 || l["env"] != "prod" {
		t.Fatalf("labels.env: %v", m["labels"])
	}
	if code, m = n13One(t, "/x"); code != 200 || len(m) != 5 || m["owner"] != nil { // no params: whole object, no expand
		t.Fatalf("plain: %d %v", code, m)
	}
	for _, bad := range []string{"/x?fields=secret", "/x?fields=labels", "/x?expand=nope"} {
		if code, m = n13One(t, bad); code != 400 || m["code"] != "invalid_request" {
			t.Errorf("%s: %d %v", bad, code, m)
		}
	}
	// exact numbers survive projection
	w := httptest.NewRecorder()
	ServeOne(w, httptest.NewRequest("GET", "/x?fields=size", nil), n13Item(), One[n13Row]{Fields: n13Allow})
	if want := `{"id":"0193b5c2-0000-7000-8000-000000000001","size":9007199254740993}` + "\n"; w.Body.String() != want {
		t.Fatalf("got %s", w.Body.String())
	}
}

// #13 A50: ServeList validates fields before querying and projects every item; nil allowlist ignores fields.
func TestN_13_ServeListFields(t *testing.T) {
	codec := NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))
	schema := query.Schema{SortFields: map[string]string{"created_at": "created_at", "id": "id"},
		DefaultSort: []query.SortTerm{{Field: "created_at", Column: "created_at", Desc: true}}, IDColumn: "id"}
	fetched := 0
	src := ListSource[n13Row]{
		Fetch: func(context.Context, string, []any, string, int) ([]n13Row, error) {
			fetched++
			return []n13Row{n13Item()}, nil
		},
		Expand: n13Expand(),
		Fields: n13Allow,
	}
	run := func(url string, src ListSource[n13Row]) (int, map[string]any) {
		w := httptest.NewRecorder()
		ServeList(w, httptest.NewRequest("GET", url, nil), codec, schema, src)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	code, m := run("/x?fields=name&expand=owner", src)
	items, _ := m["items"].([]any)
	if code != 200 || len(items) != 1 {
		t.Fatalf("%d %v", code, m)
	}
	if it := items[0].(map[string]any); len(it) != 3 || it["name"] != "prod" || it["owner"] == nil || it["id"] == nil {
		t.Fatalf("item: %v", it)
	}
	before := fetched
	if code, m = run("/x?fields=name,password", src); code != 400 || m["code"] != "invalid_request" || fetched != before {
		t.Fatalf("unknown field: %d %v (fetched %d)", code, m, fetched-before)
	}
	src.Fields = nil
	if code, m = run("/x?fields=whatever", src); code != 200 || len(m["items"].([]any)[0].(map[string]any)) != 5 {
		t.Fatalf("no allowlist: %d %v", code, m)
	}
}

// ProjectItems: hand-built list envelopes (core GET /users) get the same ?fields= semantics.
func TestN_13_ProjectItems(t *testing.T) {
	resp := map[string]any{"items": []n13Row{n13Item()}, "next_page_token": "t"}
	if err := ProjectItems(httptest.NewRequest("GET", "/x?fields=name", nil), resp, n13Allow); err != nil {
		t.Fatal(err)
	}
	it := resp["items"].([]map[string]any)[0]
	if len(it) != 2 || it["name"] != "prod" || it["id"] == nil || resp["next_page_token"] != "t" {
		t.Fatalf("%v", resp)
	}
	if err := ProjectItems(httptest.NewRequest("GET", "/x?fields=nope", nil), nil, n13Allow); err == nil {
		t.Fatal("unknown field must fail")
	}
	resp = map[string]any{"items": []n13Row{n13Item()}}
	if err := ProjectItems(httptest.NewRequest("GET", "/x", nil), resp, n13Allow); err != nil || len(resp["items"].([]n13Row)) != 1 {
		t.Fatalf("no fields: untouched (%v)", err)
	}
}
