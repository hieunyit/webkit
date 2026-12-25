package dataio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

const pgLeak = `ERROR: duplicate key value violates unique constraint "users_email_key" (SQLSTATE 23505)`

type leakyImport struct{ fakeImportKind }

func (leakyImport) ValidateRow(context.Context, map[string]string) (map[string]string, error) {
	return nil, errors.New(pgLeak)
}

type leakyExport struct {
	fakeExportKind
	seen *auth.TokenInfo
}

func (k *leakyExport) Write(ctx context.Context, p map[string]any, emit func([]string) error) error {
	k.seen, _ = auth.TokenFrom(ctx)
	return errors.New(pgLeak)
}

func (leakyImport) CommitRow(context.Context, pgx.Tx, map[string]string) error {
	return errors.New(pgLeak)
}

func g5App(t *testing.T, ik module.ImportKind, ek module.ExportKind) (*dataio.Service, http.Handler) {
	t.Helper()
	pool := testPool(t)
	now := time.Now().UTC()
	dmod := dataio.New()
	app := webkit.New(&config.Config{}).UseCore(dmod).Use(kindsMod{ik: ik, ek: ek}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return dmod.Service(), app.Handler()
}

type kindsMod struct {
	module.Base
	ik module.ImportKind
	ek module.ExportKind
}

func (kindsMod) Name() string { return "demo" }
func (m kindsMod) Extensions() module.Extensions {
	return module.Extensions{ImportKinds: []module.ImportKind{m.ik}, ExportKinds: []module.ExportKind{m.ek}}
}

func asUser(r *http.Request, uid uuid.UUID) *http.Request {
	return r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
}

func postImport(t *testing.T, h http.Handler, uid uuid.UUID) dataio.ImportRecord {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "demo.items")
	_ = mw.WriteField("mode", "create_only")
	fw, _ := mw.CreateFormFile("file", "items.csv")
	_, _ = fw.Write([]byte("code,name,amount\nIT1,x,1\n"))
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/imports", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, asUser(r, uid))
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST /imports: %d %s", w.Code, w.Body.String())
	}
	var rec dataio.ImportRecord
	_ = json.Unmarshal(w.Body.Bytes(), &rec)
	return rec
}

// TestSECREV_L3_JobErrorsDoNotLeakDriverText: a failing import/export stores and returns a public error only.
func TestSECREV_L3_JobErrorsDoNotLeakDriverText(t *testing.T) {
	ctx := context.Background()
	svc, h := g5App(t, &leakyImport{}, &leakyExport{})
	uid := uuid.New()

	imp := postImport(t, h, uid)
	if err := svc.ValidateImport(ctx, imp.ID); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/exports", strings.NewReader(`{"kind":"demo.items","format":"csv"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, asUser(r, uid))
	var exp dataio.ExportRecord
	_ = json.Unmarshal(w.Body.Bytes(), &exp)
	if err := svc.RunExport(ctx, exp.ID); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"import": "/api/v1/imports/" + imp.ID.String(), "export": "/api/v1/exports/" + exp.ID.String()} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, asUser(httptest.NewRequest(http.MethodGet, path, nil), uid))
		body := w.Body.String()
		if !strings.Contains(body, `"failed"`) {
			t.Fatalf("%s should have failed: %s", name, body)
		}
		for _, bad := range []string{"constraint", "users_email_key", "SQLSTATE", "duplicate key"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s response leaks %q: %s", name, bad, body)
			}
		}
	}
}

// TestSECREV_L6_JobKeepsAPITokenRestriction: the export job runs with the permissions/scope of the token that created it.
func TestSECREV_L6_JobKeepsAPITokenRestriction(t *testing.T) {
	ctx := context.Background()
	ek := &leakyExport{}
	svc, h := g5App(t, &fakeImportKind{}, ek)
	uid := uuid.New()
	scope := uuid.New()
	tok := &auth.TokenInfo{ID: uuid.New(), OwnerID: uid, Permissions: []string{"demo:export"}, ScopeModule: "demo", ScopeID: &scope}

	// The job re-checks that the token is still live (EXTERNAL-7 #5), so it must exist.
	if _, err := svc.DB.Exec(ctx, `INSERT INTO core.api_tokens(id,owner_type,owner_id,name,token_hash,prefix,permissions,expires_at) VALUES($1,'user',$2,'l6',$3,'l6',$4,now()+interval '1 day')`,
		tok.ID, uid, tok.ID[:], tok.Permissions); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/exports", strings.NewReader(`{"kind":"demo.items","format":"csv"}`))
	r.Header.Set("Content-Type", "application/json")
	r = asUser(r, uid)
	r = r.WithContext(auth.WithToken(r.Context(), tok))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST /exports: %d %s", w.Code, w.Body.String())
	}
	var exp dataio.ExportRecord
	_ = json.Unmarshal(w.Body.Bytes(), &exp)
	_ = svc.RunExport(ctx, exp.ID) // the fake kind fails after recording the context; only the context matters here
	got := ek.seen
	if got == nil || len(got.Permissions) != 1 || got.Permissions[0] != "demo:export" || got.ScopeID == nil || *got.ScopeID != scope || got.ScopeModule != "demo" {
		t.Fatalf("job lost the token restriction: %+v", got)
	}

	// A session-created export carries no token limit.
	ek.seen = nil
	r = httptest.NewRequest(http.MethodPost, "/api/v1/exports", strings.NewReader(`{"kind":"demo.items","format":"csv"}`))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, asUser(r, uid))
	_ = json.Unmarshal(w.Body.Bytes(), &exp)
	_ = svc.RunExport(ctx, exp.ID)
	if ek.seen != nil {
		t.Fatalf("session export must not get a token: %+v", ek.seen)
	}
}
