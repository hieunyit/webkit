package privacy_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

type switchAudit struct{ err error }

func (a *switchAudit) InTx(context.Context, pgx.Tx, module.AuditEntry) error { return a.err }

// CQ-03: the personal data export fails closed, with a 500 and none of the bundle, when its audit entry cannot be
// written.
func TestCQ03_PersonalDataExportFailsClosedWithoutAudit(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	uid := uuid.New()
	email := "cq03-" + uid.String() + "@example.com"
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,'CQ','active')`, uid, email); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, uid) })

	rec := &switchAudit{err: errors.New("audit store down")}
	app := webkit.New(&config.Config{}).UseCore(privacy.New()).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz, d.Audit = pool, db.Tx{Pool: pool}, allowAll{}, rec
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	get := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/me/personal-data", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}

	w := get()
	body := w.Body.String()
	if w.Code != http.StatusInternalServerError || !strings.Contains(body, `"internal"`) {
		t.Fatalf("audit down: %d %s", w.Code, body)
	}
	if strings.Contains(body, email) || strings.Contains(body, "audit store down") || w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("audit down leaked: %s %v", body, w.Header())
	}

	rec.err = nil
	if w := get(); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), email) {
		t.Fatalf("audit up: %d %s", w.Code, w.Body.String())
	}

	// Without any audit writer the export is refused too.
	app = webkit.New(&config.Config{}).UseCore(privacy.New()).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz = pool, db.Tx{Pool: pool}, allowAll{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	if w := get(); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), email) {
		t.Fatalf("no audit writer: %d %s", w.Code, w.Body.String())
	}
}
