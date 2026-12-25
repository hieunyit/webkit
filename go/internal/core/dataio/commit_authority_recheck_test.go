package dataio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

type switchAuthz struct{ deny map[string]bool }

func (a *switchAuthz) Check(_ context.Context, p string, _ *module.ScopeRef) error {
	if a.deny[p] {
		return module.ErrPermissionDenied
	}
	return nil
}
func (a *switchAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

// EXT M6: :commit re-checks authority (HTTP and job): losing the kind's permission or being locked after the upload
// stops the commit.
func TestEXT_M6_CommitRechecksAuthority(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ik := &fakeImportKind{}
	az := &switchAuthz{deny: map[string]bool{}}
	dmod := dataio.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(dmod).Use(demoMod{ik: ik, ek: &fakeExportKind{}}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = az
		d.Audit = &fakeAudit{}
		d.Clock = module.ClockFunc(time.Now)
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users(id,email,name,status) VALUES($1,$2,'M6','active')`, uid, "m6-"+uid.String()[:8]+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, uid) })
	h := app.Handler()
	do := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid})))
		return w
	}
	upload := func() (uuid.UUID, string) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("kind", "demo.items")
		_ = mw.WriteField("mode", "create_only")
		fw, _ := mw.CreateFormFile("file", "items.csv")
		_, _ = fw.Write([]byte("code,name,amount\nIT1,One,1\n"))
		_ = mw.Close()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/imports", &body)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := do(r)
		var rec dataio.ImportRecord
		_ = json.Unmarshal(w.Body.Bytes(), &rec)
		if err := dmod.Service().ValidateImport(ctx, rec.ID); err != nil {
			t.Fatal(err)
		}
		g := do(httptest.NewRequest(http.MethodGet, "/api/v1/imports/"+rec.ID.String(), nil))
		return rec.ID, g.Header().Get("ETag")
	}
	commit := func(id uuid.UUID, et string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/imports/"+id.String()+":commit", bytes.NewBufferString(`{}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", et)
		return do(r).Code
	}
	// permission revoked after upload
	id, et := upload()
	az.deny["demo:import"] = true
	if c := commit(id, et); c != 403 {
		t.Fatalf("commit after losing permission: %d", c)
	}
	az.deny = map[string]bool{}
	// account locked after upload
	_, _ = pool.Exec(ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, uid)
	if c := commit(id, et); c != 403 {
		t.Fatalf("commit by a locked account: %d", c)
	}
	_, _ = pool.Exec(ctx, `UPDATE core.users SET status='active' WHERE id=$1`, uid)
	if c := commit(id, et); c != 202 {
		t.Fatalf("commit allowed: %d", c)
	}
	// job side: permission lost between :commit and the job run -> import fails, nothing committed
	az.deny["demo:import"] = true
	if err := dmod.Service().CommitImport(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var st string
	_ = pool.QueryRow(ctx, `SELECT status FROM core.imports WHERE id=$1`, id).Scan(&st)
	if st != "failed" || len(ik.committed) != 0 {
		t.Fatalf("job must fail closed: status=%s committed=%d", st, len(ik.committed))
	}
}
