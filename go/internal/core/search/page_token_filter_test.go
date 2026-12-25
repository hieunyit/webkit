package search_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/search"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/webkit"
)

// Spec 4: a page_token carries a checksum of the filter, so it is refused once the query changes, and a token of the
// search results is not a token of the saved filters.
func TestPageTokenIsBoundToQueryAndCollection(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	actor := uuid.New()
	tok := searchToken()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,$3,'active')`,
		actor, "page-"+tok+"@example.com", "Page "+tok); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.saved_filters WHERE owner_user_id=$1`, actor)
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, actor)
	})
	hits := make([]module.SearchHit, 3)
	for i := range hits {
		hits[i] = module.SearchHit{ID: uuid.New(), Title: "hit", Link: "/r", Score: 0.5}
	}
	app := webkit.New(&config.Config{}).UseCore(search.New()).Use(modWithSearch{
		p: fakeProvider{kind: "resource", hits: hits},
	}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Authz = allowAll{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: actor}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	next := func(path string) string {
		t.Helper()
		w := do(http.MethodGet, path, "")
		var page struct {
			Next string `json:"next_page_token"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Next == "" {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
		}
		return page.Next
	}
	check := func(path, token string, want int) {
		t.Helper()
		if w := do(http.MethodGet, path+"&page_token="+token, ""); w.Code != want {
			t.Errorf("GET %s with the other token: got %d want %d: %s", path, w.Code, want, w.Body.String())
		}
	}

	base := "/api/v1/search?page_size=1&q=" + tok
	searchTok := next(base)
	check(base, searchTok, http.StatusOK)
	check(base+"x", searchTok, http.StatusBadRequest)
	check(base+"&types=resource", searchTok, http.StatusBadRequest)
	check(base+"&scope=global", searchTok, http.StatusBadRequest)

	for _, name := range []string{"one " + tok, "two " + tok} {
		if w := do(http.MethodPost, "/api/v1/me/saved-filters", `{"name":"`+name+`","target":"resources","query":""}`); w.Code != http.StatusCreated {
			t.Fatalf("create saved filter: %d %s", w.Code, w.Body.String())
		}
	}
	filters := "/api/v1/me/saved-filters?page_size=1"
	filterTok := next(filters + "&target=resources")
	check(filters+"&target=resources", filterTok, http.StatusOK)
	check(filters+"&target=other", filterTok, http.StatusBadRequest)
	check(filters+"&target=", filterTok, http.StatusBadRequest)
	check(filters+"&target=", searchTok, http.StatusBadRequest)
	check(base, filterTok, http.StatusBadRequest)
}
