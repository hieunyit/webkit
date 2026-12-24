package dataio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// CQ-04: stored JSONB that no longer has the expected shape is damaged data. A job must fail with a recorded error
// and never run with empty parameters (an export with an empty filter returns every row).
type decodeEnv struct {
	pool *pgxpool.Pool
	svc  *dataio.Service
	h    http.Handler
	ik   *fakeImportKind
	uid  uuid.UUID
}

// newDecodeEnv builds the module on a clean database; middleware is usually contract.Middleware(t).
func newDecodeEnv(t *testing.T, middleware ...webkit.Middleware) *decodeEnv {
	t.Helper()
	if middleware == nil {
		middleware = []webkit.Middleware{contract.Middleware(t)}
	}
	pool := testPool(t)
	ik := &fakeImportKind{snapHash: "s"}
	dmod := dataio.New()
	app := webkit.New(&config.Config{}).Middleware(middleware...).UseCore(dmod).
		Use(demoMod{ik: ik, ek: &fakeExportKind{rows: [][]string{{"A1", "a", "1"}}}}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Audit = &fakeAudit{}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &decodeEnv{pool: pool, svc: dmod.Service(), h: app.Handler(), ik: ik, uid: uuid.New()}
}

func (e *decodeEnv) do(r *http.Request) *httptest.ResponseRecorder {
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.uid}))
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *decodeEnv) newImport(t *testing.T) uuid.UUID {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "demo.items")
	_ = mw.WriteField("mode", "create_only")
	fw, _ := mw.CreateFormFile("file", "items.csv")
	_, _ = fw.Write([]byte("code,name,amount\nIT1,one,1\n"))
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/imports", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := e.do(r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST /imports: %d %s", w.Code, w.Body.String())
	}
	var rec dataio.ImportRecord
	if err := json.Unmarshal(w.Body.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	return rec.ID
}

func (e *decodeEnv) commitRequest(t *testing.T, id uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	get := e.do(httptest.NewRequest(http.MethodGet, "/api/v1/imports/"+id.String(), nil))
	r := httptest.NewRequest(http.MethodPost, "/api/v1/imports/"+id.String()+":commit", nil)
	r.Header.Set("If-Match", get.Header().Get("ETag"))
	return e.do(r)
}

func (e *decodeEnv) exec(t *testing.T, sql string, id uuid.UUID) {
	t.Helper()
	tag, err := e.pool.Exec(context.Background(), sql, id)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("corrupt: %v (%d rows)", err, tag.RowsAffected())
	}
}

func (e *decodeEnv) assertFailed(t *testing.T, table string, id uuid.UUID, detail string) {
	t.Helper()
	var status, code, got string
	if err := e.pool.QueryRow(context.Background(), `SELECT status, coalesce(last_error->>'code',''), coalesce(last_error->>'detail','')
		FROM core.`+table+` WHERE id=$1`, id).Scan(&status, &code, &got); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || code != "internal" || got != detail {
		t.Fatalf("%s: status=%s code=%s detail=%q, want failed/internal/%q", table, status, code, got, detail)
	}
}

const (
	badParams  = `UPDATE core.imports SET params='[1]' WHERE id=$1`
	badRowData = `UPDATE core.import_rows SET raw_data='{"code":7}' WHERE import_id=$1`
)

func TestImportValidateFailsOnDamagedStoredJSON(t *testing.T) {
	for name, c := range map[string]struct{ sql, detail string }{
		"params":   {badParams, "stored import parameters are unreadable"},
		"raw_data": {badRowData, "stored data of row 2 is unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDecodeEnv(t)
			id := e.newImport(t)
			e.exec(t, c.sql, id)
			if err := e.svc.ValidateImport(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			e.assertFailed(t, "imports", id, c.detail)
		})
	}
}

func TestImportCommitFailsOnDamagedStoredJSON(t *testing.T) {
	for name, c := range map[string]struct{ sql, detail string }{
		"params":   {badParams, "stored import parameters are unreadable"},
		"raw_data": {badRowData, "stored data of row 2 is unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDecodeEnv(t)
			ctx := context.Background()
			id := e.newImport(t)
			if err := e.svc.ValidateImport(ctx, id); err != nil {
				t.Fatal(err)
			}
			if w := e.commitRequest(t, id); w.Code != http.StatusAccepted {
				t.Fatalf("commit: %d %s", w.Code, w.Body.String())
			}
			e.exec(t, c.sql, id)
			if err := e.svc.CommitImport(ctx, id, false); err != nil {
				t.Fatal(err)
			}
			if len(e.ik.committed) != 0 {
				t.Fatalf("rows committed from damaged data: %+v", e.ik.committed)
			}
			e.assertFailed(t, "imports", id, c.detail)
		})
	}
}

// The commit request reads params for the snapshot pre-check: damaged params answer 500 and queue nothing.
func TestImportCommitRequestRejectsDamagedParams(t *testing.T) {
	e := newDecodeEnv(t)
	id := e.newImport(t)
	if err := e.svc.ValidateImport(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	e.exec(t, badParams, id)
	w := e.commitRequest(t, id)
	if w.Code != http.StatusInternalServerError || !bytes.Contains(w.Body.Bytes(), []byte(`"internal"`)) {
		t.Fatalf("commit: %d %s", w.Code, w.Body.String())
	}
	var status string
	if err := e.pool.QueryRow(context.Background(), `SELECT status FROM core.imports WHERE id=$1`, id).Scan(&status); err != nil || status != "ready" {
		t.Fatalf("status=%s err=%v", status, err)
	}
}

func TestExportFailsOnDamagedFilter(t *testing.T) {
	e := newDecodeEnv(t)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/exports", bytes.NewBufferString(`{"kind":"demo.items","format":"csv"}`))
	r.Header.Set("Content-Type", "application/json")
	w := e.do(r)
	var exp dataio.ExportRecord
	if err := json.Unmarshal(w.Body.Bytes(), &exp); err != nil || w.Code != http.StatusAccepted {
		t.Fatalf("POST /exports: %d %s", w.Code, w.Body.String())
	}
	e.exec(t, `UPDATE core.exports SET filter='"status=active"' WHERE id=$1`, exp.ID)
	if err := e.svc.RunExport(context.Background(), exp.ID); err != nil {
		t.Fatal(err)
	}
	e.assertFailed(t, "exports", exp.ID, "stored export filter is unreadable")
}

// A stored JSON null is what "params=null" on upload writes: it still means no parameters.
func TestImportNullParamsStillValidates(t *testing.T) {
	e := newDecodeEnv(t)
	id := e.newImport(t)
	e.exec(t, `UPDATE core.imports SET params='null' WHERE id=$1`, id)
	if err := e.svc.ValidateImport(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := e.pool.QueryRow(context.Background(), `SELECT status FROM core.imports WHERE id=$1`, id).Scan(&status); err != nil || status != "ready" {
		t.Fatalf("status=%s err=%v", status, err)
	}
}

// Row changes/errors are display only: the list still answers, with the damaged field empty. B7-I: under the contract
// check, changes and errors (required by ImportRow) are always present.
func TestImportRowsListToleratesDamagedDisplayJSON(t *testing.T) {
	e := newDecodeEnv(t)
	failures := func() float64 {
		var m dto.Metric
		if err := metrics.BestEffortFailures.WithLabelValues(metrics.OpImportRowDecode).Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetCounter().GetValue()
	}
	before := failures()
	id := e.newImport(t)
	e.exec(t, `UPDATE core.import_rows SET changes='{"a":1}', errors='"x"' WHERE import_id=$1`, id)
	w := e.do(httptest.NewRequest(http.MethodGet, "/api/v1/imports/"+id.String()+"/rows", nil))
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"line":2`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"changes":[],"errors":[]`)) {
		t.Fatalf("rows: %d %s", w.Code, w.Body.String())
	}
	if got := failures() - before; got != 2 {
		t.Fatalf("decode failures counted = %v, want 2", got)
	}
	// a fresh import: rows without changes or errors still carry both arrays
	id = e.newImport(t)
	w = e.do(httptest.NewRequest(http.MethodGet, "/api/v1/imports/"+id.String()+"/rows", nil))
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"changes":[],"errors":[]`)) {
		t.Fatalf("rows: %d %s", w.Code, w.Body.String())
	}
}
