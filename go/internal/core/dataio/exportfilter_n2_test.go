package dataio_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// strictExportKind accepts only the "status" filter key (ValidateFilter, as core.users does).
type strictExportKind struct{ fakeExportKind }

func (*strictExportKind) ValidateFilter(f map[string]any) error {
	for k := range f {
		if k != "status" {
			return apierr.Validation(apierr.Field("/filter/"+k, "unknown_field", "Unsupported filter: "+k))
		}
	}
	return nil
}

// TestN_extra_A_ExportRejectsUnknownFilter: POST /exports answers 422 for a filter key the kind cannot apply
// (instead of exporting every row), and accepts the supported ones.
func TestN_extra_A_ExportRejectsUnknownFilter(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ek := &strictExportKind{}
	uid := testkit.NewUser(t, pool)
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(dataio.New()).Use(strictMod{ek: ek}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Audit = &fakeAudit{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/exports", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	if w := post(`{"kind":"demo.strict","format":"csv","filter":{"group_id":"x"}}`); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "/filter/group_id") {
		t.Fatalf("unknown filter: %d %s", w.Code, w.Body.String())
	}
	if w := post(`{"kind":"demo.strict","format":"csv","filter":{"status":"active"}}`); w.Code != http.StatusAccepted {
		t.Fatalf("supported filter: %d %s", w.Code, w.Body.String())
	}
}

type strictMod struct {
	module.Base
	ek *strictExportKind
}

func (strictMod) Name() string { return "demo" }
func (m strictMod) Extensions() module.Extensions {
	return module.Extensions{ExportKinds: []module.ExportKind{m.ek}}
}
func (*strictExportKind) Code() string { return "demo.strict" }
