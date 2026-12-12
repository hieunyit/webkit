package privacy_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// O1 C: PUT /privacy-notice enforces the If-Match it declares (412/428) once a notice exists; GET and PUT return the
// "v<version>" ETag.
func TestO_C_PrivacyNoticeIfMatch(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	pmod := privacy.New()
	pmod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(&config.Config{}).UseCore(audit.New(), pmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = allowAll{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	h := app.Handler()
	admin := uuid.New()
	put := func(ifMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/privacy-notice", bytes.NewBufferString(`{"content":"Notice"}`))
		r.Header.Set("Content-Type", "application/json")
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: admin}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	var cur string
	_ = pool.QueryRow(ctx, `SELECT 'v' || coalesce(max(version), 0) FROM core.privacy_notices`).Scan(&cur)
	if cur == "v0" { // first publish: nothing to match
		if w := put(""); w.Code != 200 {
			t.Fatalf("first publish: %d %s", w.Code, w.Body.String())
		}
	}
	if w := put(""); w.Code != 428 {
		t.Fatalf("missing If-Match: %d %s", w.Code, w.Body.String())
	}
	if w := put(`"v999999"`); w.Code != 412 {
		t.Fatalf("stale If-Match: %d %s", w.Code, w.Body.String())
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/privacy-notice", nil)
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: admin}))
	g := httptest.NewRecorder()
	h.ServeHTTP(g, r)
	tag := g.Header().Get("ETag")
	if g.Code != 200 || tag == "" || tag[0] == 'W' {
		t.Fatalf("GET ETag: %d %q", g.Code, tag)
	}
	w := put(tag)
	if w.Code != 200 || w.Header().Get("ETag") == "" || w.Header().Get("ETag") == tag {
		t.Fatalf("publish with current ETag: %d %q %s", w.Code, w.Header().Get("ETag"), w.Body.String())
	}
}
