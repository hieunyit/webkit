package search_test

import (
	"context"
	"errors"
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

// readOnlyAuthz grants only the listed permissions.
type permsAuthz map[string]bool

func (a permsAuthz) Check(_ context.Context, p string, _ *module.ScopeRef) error {
	if a[p] {
		return nil
	}
	return errors.New("denied")
}
func (permsAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

// TestSECREV_L5_EmailNotMatchedWithoutPermission: a caller who cannot see emails cannot probe them through search.
func TestSECREV_L5_EmailNotMatchedWithoutPermission(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,'zq5probe-secret@example.com','Plain Name','active')`, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, id) })

	run := func(az module.Authz) string {
		app := webkit.New(&config.Config{}).UseCore(search.New()).SetDeps(func(d *module.Deps) { d.DB = pool; d.Authz = az })
		if err := app.Build(ctx); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=zq5probe-secret", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("search: %d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	// EXT2 R2-S7: user:read does not exist; role assigners (member:manage) search without emails.
	if body := run(permsAuthz{"member:manage": true}); strings.Contains(body, id.String()) {
		t.Fatalf("email oracle: user matched by hidden email: %s", body)
	}
	if body := run(permsAuthz{"user:manage": true}); !strings.Contains(body, id.String()) {
		t.Fatalf("manager should still find the user by email: %s", body)
	}
}
