package dataio_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// tokenAuthz denies what the test says, and what the caller's API token does not list, as the real RBAC does.
type tokenAuthz struct {
	deny map[string]bool
	seen []string // subject types that were checked
}

func (a *tokenAuthz) Check(ctx context.Context, p string, _ *module.ScopeRef) error {
	if act, ok := module.ActorFrom(ctx); ok {
		a.seen = append(a.seen, act.SubjectType)
	}
	if tok, ok := auth.TokenFrom(ctx); a.deny[p] || (ok && tok != nil && !slices.Contains(tok.Permissions, p)) {
		return module.ErrPermissionDenied
	}
	return nil
}
func (a *tokenAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

type countingExport struct {
	fakeExportKind
	writes int
}

func (k *countingExport) Write(ctx context.Context, p map[string]any, emit func([]string) error) error {
	k.writes++
	return k.fakeExportKind.Write(ctx, p, emit)
}

type t1IO struct {
	svc *dataio.Service
	h   http.Handler
	az  *tokenAuthz
	ek  *countingExport
	ik  *fakeImportKind
	uid uuid.UUID
}

func t1Setup(t *testing.T) *t1IO {
	t.Helper()
	pool := testPool(t)
	ctx := context.Background()
	e := &t1IO{az: &tokenAuthz{deny: map[string]bool{}}, ik: &fakeImportKind{}, uid: uuid.New(),
		ek: &countingExport{fakeExportKind: fakeExportKind{rows: [][]string{{"A", "secret-row", "1"}}}}}
	dmod := dataio.New()
	app := webkit.New(&config.Config{}).UseCore(dmod).Use(kindsMod{ik: e.ik, ek: e.ek}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = e.az
		d.Audit = &fakeAudit{}
		d.Clock = module.ClockFunc(time.Now)
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	e.svc, e.h = dmod.Service(), app.Handler()
	e.exec(t, `INSERT INTO core.users(id,email,name,status) VALUES($1,$2,'T1','active')`, e.uid, "t1-"+e.uid.String()[:8]+"@example.com")
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id=$1`, e.uid) })
	return e
}

func (e *t1IO) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := e.svc.DB.Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func (e *t1IO) do(method, path, body string, a module.Actor, tok *auth.TokenInfo) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	ctx := module.WithActor(r.Context(), a)
	if tok != nil {
		ctx = auth.WithToken(ctx, tok)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r.WithContext(ctx))
	return w
}

func (e *t1IO) user() module.Actor { return module.Actor{SubjectType: "user", ID: e.uid} }

func (e *t1IO) export(t *testing.T, a module.Actor, tok *auth.TokenInfo) uuid.UUID {
	t.Helper()
	w := e.do("POST", "/api/v1/exports", `{"kind":"demo.items","format":"csv"}`, a, tok)
	var rec dataio.ExportRecord
	_ = json.Unmarshal(w.Body.Bytes(), &rec)
	if w.Code != 202 || rec.ID == uuid.Nil {
		t.Fatalf("POST /exports: %d %s", w.Code, w.Body)
	}
	return rec.ID
}

func (e *t1IO) status(t *testing.T, table string, id uuid.UUID) (s string) {
	t.Helper()
	if err := e.svc.DB.QueryRow(context.Background(), `SELECT status FROM core.`+table+` WHERE id=$1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// 2.5: the export job re-checks its creator, the token and the permission; nothing is read when one of them is gone.
func TestT_1_ExportRechecksAuthority(t *testing.T) {
	e := t1Setup(t)
	ctx := context.Background()
	tok := &auth.TokenInfo{ID: uuid.New(), OwnerType: "user", OwnerID: e.uid, Permissions: []string{"demo:export"}}
	e.exec(t, `INSERT INTO core.api_tokens(id,owner_type,owner_id,name,token_hash,prefix,permissions,expires_at) VALUES($1,'user',$2,'t1',$3,'t1',$4,now()+interval '1 day')`,
		tok.ID, e.uid, tok.ID[:], tok.Permissions)
	run := func(tok *auth.TokenInfo, before func()) string {
		t.Helper()
		id := e.export(t, e.user(), tok)
		before()
		if err := e.svc.RunExport(ctx, id); err != nil {
			t.Fatal(err)
		}
		return e.status(t, "exports", id)
	}
	nothing := func() {}
	if st := run(nil, nothing); st != "succeeded" || e.ek.writes != 1 {
		t.Fatalf("session export: %s, %d writes", st, e.ek.writes)
	}
	if st := run(tok, nothing); st != "succeeded" || e.ek.writes != 2 {
		t.Fatalf("token export: %s, %d writes", st, e.ek.writes)
	}
	if st := run(nil, func() { e.az.deny["demo:export"] = true }); st != "failed" {
		t.Errorf("permission lost: %s", st)
	}
	e.az.deny = map[string]bool{}
	if st := run(nil, func() { e.exec(t, `UPDATE core.users SET status='locked' WHERE id=$1`, e.uid) }); st != "failed" {
		t.Errorf("creator locked: %s", st)
	}
	e.exec(t, `UPDATE core.users SET status='active' WHERE id=$1`, e.uid)
	if st := run(tok, func() { e.exec(t, `UPDATE core.api_tokens SET revoked_at=now() WHERE id=$1`, tok.ID) }); st != "failed" {
		t.Errorf("token revoked: %s", st)
	}
	if e.ek.writes != 2 {
		t.Errorf("data was read without authority: %d writes", e.ek.writes)
	}
}

// 2.5: a service account's job acts as that service account, not as a user with the same id.
func TestT_1_ServiceAccountExport(t *testing.T) {
	e := t1Setup(t)
	ctx := context.Background()
	sa := uuid.New()
	e.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id,status) VALUES($1,$2,$3,'active')`, sa, "t1-"+sa.String()[:8], e.uid)
	t.Cleanup(func() { _, _ = e.svc.DB.Exec(ctx, `DELETE FROM core.service_accounts WHERE id=$1`, sa) })
	tok := &auth.TokenInfo{ID: uuid.New(), OwnerType: auth.OwnerServiceAccount, OwnerID: sa, Permissions: []string{"demo:export"}}
	e.exec(t, `INSERT INTO core.api_tokens(id,owner_type,owner_id,name,token_hash,prefix,permissions,expires_at) VALUES($1,'service_account',$2,'t1',$3,'t1',$4,now()+interval '1 day')`,
		tok.ID, sa, tok.ID[:], tok.Permissions)
	id := e.export(t, module.Actor{SubjectType: auth.OwnerServiceAccount, ID: sa}, tok)
	e.az.seen = nil
	if err := e.svc.RunExport(ctx, id); err != nil || e.status(t, "exports", id) != "succeeded" {
		t.Fatalf("service account export: %v", err)
	}
	if len(e.az.seen) == 0 || slices.Contains(e.az.seen, "user") {
		t.Fatalf("the job was authorized as %v", e.az.seen)
	}
}

// 2.5: having created the export is not enough to read it.
func TestT_1_ExportDownloadNeedsPermission(t *testing.T) {
	e := t1Setup(t)
	id := e.export(t, e.user(), nil)
	if err := e.svc.RunExport(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/exports/" + id.String()
	weak := &auth.TokenInfo{ID: uuid.New(), OwnerType: "user", OwnerID: e.uid, Permissions: []string{"resource:read"}}
	good := &auth.TokenInfo{ID: uuid.New(), OwnerType: "user", OwnerID: e.uid, Permissions: []string{"demo:export"}}
	see := func(a module.Actor, tok *auth.TokenInfo) (get, file int, listed bool) {
		f := e.do("GET", base+"/file", "", a, tok)
		if f.Code != 200 && strings.Contains(f.Body.String(), "secret-row") {
			t.Error("content in a refusal")
		}
		return e.do("GET", base, "", a, tok).Code, f.Code, strings.Contains(e.do("GET", "/api/v1/exports", "", a, tok).Body.String(), id.String())
	}
	want := func(name string, a module.Actor, tok *auth.TokenInfo, code int) {
		t.Helper()
		if g, f, l := see(a, tok); g != code || f != code || l != (code == 200) {
			t.Errorf("%s: get %d file %d listed %v, want %d", name, g, f, l, code)
		}
	}
	want("creator", e.user(), nil, 200)
	want("token with the permission", e.user(), good, 200)
	want("token without the permission", e.user(), weak, 404)
	want("somebody else", module.Actor{SubjectType: "user", ID: uuid.New()}, nil, 404)
	e.az.deny["demo:export"] = true
	want("creator who lost the permission", e.user(), nil, 404)
}

// 2.5: the same for imports: reading, cancelling and the validation job.
func TestT_1_ImportNeedsPermission(t *testing.T) {
	e := t1Setup(t)
	ctx := context.Background()
	rec := postImport(t, e.h, e.uid)
	path := "/api/v1/imports/" + rec.ID.String()
	weak := &auth.TokenInfo{ID: uuid.New(), OwnerType: "user", OwnerID: e.uid, Permissions: []string{"resource:read"}}
	if w := e.do("GET", path, "", e.user(), nil); w.Code != 200 {
		t.Fatalf("creator: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{path, path + "/rows"} {
		if w := e.do("GET", p, "", e.user(), weak); w.Code != 404 {
			t.Errorf("GET %s with a weak token: %d", p, w.Code)
		}
	}
	e.az.deny["demo:import"] = true
	if err := e.svc.ValidateImport(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if st := e.status(t, "imports", rec.ID); st != "failed" {
		t.Errorf("validation after the permission was lost: %s", st)
	}
	e.az.deny = map[string]bool{}
	rec = postImport(t, e.h, e.uid)
	if err := e.svc.ValidateImport(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if st := e.status(t, "imports", rec.ID); st == "failed" {
		t.Error("a legitimate validation failed")
	}
}
