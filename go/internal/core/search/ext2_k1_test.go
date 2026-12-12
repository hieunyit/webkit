package search_test

import (
	"context"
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

// EXT2 R2-S7: global search uses real permissions (user:read/group:read do not exist) and matches %/_ literally.
func TestEXT2_S7_SearchPermissionsAndEscape(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,'Zq7 Person','active')`, id, "zq7-"+id.String()[:8]+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, id) })
	run := func(az module.Authz, q string) string {
		app := webkit.New(&config.Config{}).UseCore(search.New()).SetDeps(func(d *module.Deps) { d.DB = pool; d.Authz = az })
		if err := app.Build(ctx); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "/api/v1/search?q="+q, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	if b := run(permsAuthz{"user:read": true}, "zq7"); strings.Contains(b, id.String()) {
		t.Fatal("user:read is not a real permission and must not open people search")
	}
	if b := run(permsAuthz{"member:manage": true}, "zq7"); !strings.Contains(b, id.String()) {
		t.Fatalf("member:manage (role assigner) finds people: %s", b)
	}
	if b := run(permsAuthz{"user:manage": true}, "%25%25%25"); strings.Contains(b, id.String()) {
		t.Fatalf("wildcards must be literal: %s", b)
	}
}
