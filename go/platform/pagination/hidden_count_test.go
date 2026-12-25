package pagination

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// M4 (gap #7): HiddenWhere keeps the caller's filters and negates only the scope conditions (NULL-safe), with the
// same placeholders as CountWhere.
func TestM_7_HiddenWhere(t *testing.T) {
	codec := NewKeysetCodec([]byte("k"))
	l, err := ParseList(httptest.NewRequest("GET", "/x?kind=a&include_hidden_count=true", nil), codec, l1Schema)
	if err != nil || !l.IncludeHiddenCount {
		t.Fatalf("parse: %v %+v", err, l)
	}
	if w, _, ok := l.HiddenWhere(); w != "" || !ok {
		t.Fatalf("no scope condition: %q %v", w, ok)
	}
	l.AndScope(module.ScopeSet{IDs: []uuid.UUID{uuid.New()}}, "scope_id")
	l.And("owner = $3", "me")
	w, args, ok := l.HiddenWhere()
	if !ok || w != "kind = $1 AND (owner = $3) AND NOT COALESCE((scope_id = ANY($2)), FALSE)" || len(args) != 3 {
		t.Fatalf("hidden where: %q %v %v", w, args, ok)
	}
	if cw, _ := l.CountWhere(); cw != "kind = $1 AND (scope_id = ANY($2)) AND (owner = $3)" {
		t.Fatalf("count where changed: %q", cw)
	}

	none, _ := ParseList(httptest.NewRequest("GET", "/x", nil), codec, l1Schema)
	none.AndScope(module.ScopeSet{}, "scope_id")
	if _, _, ok := none.HiddenWhere(); ok {
		t.Fatal("a caller without any scope must not get a count")
	}
	if _, err := ParseList(httptest.NewRequest("GET", "/x?include_hidden_count=maybe", nil), codec, l1Schema); err == nil {
		t.Fatal("non-boolean include_hidden_count accepted")
	}
}

// M4: RunList computes hidden_count only on request, with the Count callback and HiddenWhere; ScopeSet.All answers 0
// without a query, no scope at all omits the field.
func TestM_7_RunListHiddenCount(t *testing.T) {
	codec := NewKeysetCodec([]byte("k"))
	var counted []string
	src := func(set module.ScopeSet) ListSource[l1Row] {
		return ListSource[l1Row]{
			Prepare: func(_ context.Context, l *List) error { l.AndScope(set, "scope_id"); return nil },
			Fetch:   func(context.Context, string, []any, string, int) ([]l1Row, error) { return nil, nil },
			Count: func(_ context.Context, where string, _ []any) (int64, error) {
				counted = append(counted, where)
				return 4, nil
			},
			Key: l1Key,
		}
	}
	run := func(q string, set module.ScopeSet) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		ServeList(w, httptest.NewRequest("GET", "/x?"+q, nil), codec, l1Schema, src(set))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	scoped := module.ScopeSet{IDs: []uuid.UUID{uuid.New()}}
	if m := run("kind=a", scoped); m["hidden_count"] != nil || len(counted) != 0 {
		t.Fatalf("not requested: %v %v", m, counted)
	}
	if m := run("kind=a&include_hidden_count=true", scoped); m["hidden_count"] != float64(4) || len(counted) != 1 || !strings.Contains(counted[0], "NOT COALESCE") {
		t.Fatalf("scoped: %v %v", m, counted)
	}
	counted = nil
	if m := run("include_hidden_count=true", module.ScopeSet{All: true}); m["hidden_count"] != float64(0) || len(counted) != 0 {
		t.Fatalf("all scopes: %v %v", m, counted)
	}
	if m := run("include_hidden_count=true", module.ScopeSet{}); m["hidden_count"] != nil || len(counted) != 0 {
		t.Fatalf("no scope: %v %v", m, counted)
	}
}
