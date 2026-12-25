package privacy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

type l1Provider struct {
	exported  uuid.UUID
	anonymize uuid.UUID
	fail      bool
}

func (p *l1Provider) Kind() string { return "notes" }
func (p *l1Provider) ExportPersonalData(_ context.Context, id uuid.UUID) (any, error) {
	p.exported = id
	return []map[string]string{{"text": "hello"}}, nil
}
func (p *l1Provider) AnonymizeUser(_ context.Context, tx pgx.Tx, id uuid.UUID) error {
	if tx == nil {
		return errors.New("no tx")
	}
	if p.fail {
		return errors.New("boom")
	}
	p.anonymize = id
	return nil
}

type l1Mod struct {
	module.Base
	p *l1Provider
}

func (l1Mod) Name() string { return "l1notes" }
func (m l1Mod) Extensions() module.Extensions {
	return module.Extensions{PersonalData: []module.PersonalDataProvider{m.p}, Anonymize: []module.AnonymizeProvider{m.p}}
}

// L1 (D1): GET /me/personal-data includes every module's PersonalDataProvider; :anonymize runs AnonymizeProviders
// in its transaction and a provider error aborts the anonymization.
func TestL_D1_PersonalDataAndAnonymizeProviders(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	prov := &l1Provider{}
	pmod := privacy.New()
	pmod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(audit.New(), pmod).Use(l1Mod{p: prov}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = allowAll{}
		d.Clock = module.ClockFunc(time.Now)
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,'L1','disabled')`, uid, "l1-"+uid.String()[:8]+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, uid) })
	do := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		if method == http.MethodPost {
			var ver int64
			_ = pool.QueryRow(ctx, `SELECT version FROM core.users WHERE id=$1`, uid).Scan(&ver)
			r.Header.Set("If-Match", fmt.Sprintf(`"v%d"`, ver))
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	w := do(http.MethodGet, "/api/v1/me/personal-data", "")
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	var bundle struct {
		Modules map[string]map[string][]map[string]string `json:"modules"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &bundle)
	if prov.exported != uid || bundle.Modules["l1notes"]["notes"][0]["text"] != "hello" {
		t.Fatalf("module data missing: %s", w.Body.String())
	}

	prov.fail = true
	if w := do(http.MethodPost, "/api/v1/users/"+uid.String()+":anonymize", `{"reason":"l1"}`); w.Code < 500 {
		t.Fatalf("failing provider must abort: %d %s", w.Code, w.Body.String())
	}
	var anonAt *time.Time
	_ = pool.QueryRow(ctx, `SELECT anonymized_at FROM core.users WHERE id=$1`, uid).Scan(&anonAt)
	if anonAt != nil {
		t.Fatal("user anonymized although a provider failed")
	}
	prov.fail = false
	if w := do(http.MethodPost, "/api/v1/users/"+uid.String()+":anonymize", `{"reason":"l1"}`); w.Code != 200 {
		t.Fatalf("anonymize: %d %s", w.Code, w.Body.String())
	}
	if prov.anonymize != uid {
		t.Fatal("AnonymizeProvider not called")
	}
}
