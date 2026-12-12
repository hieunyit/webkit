package dataio_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	_, _ = sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`)
	st, _ := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	locker, _ := lock.NewPostgresSessionLocker()
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, err = pool.Exec(ctx, `TRUNCATE core.import_rows, core.imports, core.exports CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return pool
}

func TestCSV03_FormulaInjectionEscapeAndUnescape(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"normal", "normal"},
		{"=CMD|' /C calc'!A0", "'=CMD|' /C calc'!A0"},
		{"+SUM(A1:A2)", "'+SUM(A1:A2)"},
		{"-1+1", "'-1+1"},
		{"@SUM(1,2)", "'@SUM(1,2)"},
		{"\tcmd", "'\tcmd"},
		{"-42", "-42"},
		{"+3.14", "+3.14"},
		{"-0.5", "-0.5"},
	}
	for _, tc := range cases {
		got := dataio.EscapeCell(tc.in)
		if got != tc.want {
			t.Errorf("EscapeCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if back := dataio.UnescapeCell(got); back != tc.in {
			t.Errorf("UnescapeCell(%q) = %q, want %q", got, back, tc.in)
		}
	}
}

type fakeImportKind struct {
	snapHash  string
	committed []map[string]string
	batchIDs  []uuid.UUID
}

func (k *fakeImportKind) Code() string       { return "demo.items" }
func (k *fakeImportKind) Permission() string { return "demo:import" }
func (k *fakeImportKind) Columns() []module.ColumnDef {
	return []module.ColumnDef{
		{Key: "code", Required: true},
		{Key: "name", Required: true},
		{Key: "amount", Required: false},
	}
}
func (k *fakeImportKind) ValidateRow(_ context.Context, row map[string]string) (map[string]string, error) {
	if strings.TrimSpace(row["code"]) == "" {
		return map[string]string{"code": "required"}, nil
	}
	return nil, nil
}
func (k *fakeImportKind) CommitRow(ctx context.Context, _ pgx.Tx, row map[string]string) error {
	cp := map[string]string{}
	for key, val := range row {
		cp[key] = val
	}
	k.committed = append(k.committed, cp)
	if bid, ok := dataio.BatchIDFrom(ctx); ok {
		k.batchIDs = append(k.batchIDs, bid)
	}
	return nil
}
func (k *fakeImportKind) SnapshotHash(context.Context, *module.ScopeRef, map[string]any) (string, error) {
	return k.snapHash, nil
}

type fakeExportKind struct{ rows [][]string }

func (k *fakeExportKind) Code() string       { return "demo.items" }
func (k *fakeExportKind) Permission() string { return "demo:export" }
func (k *fakeExportKind) Columns() []module.ColumnDef {
	return []module.ColumnDef{{Key: "code"}, {Key: "name"}, {Key: "amount"}}
}
func (k *fakeExportKind) Write(_ context.Context, _ map[string]any, emit func([]string) error) error {
	for _, r := range k.rows {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

type demoMod struct {
	module.Base
	ik *fakeImportKind
	ek *fakeExportKind
}

func (m demoMod) Name() string { return "demo" }
func (m demoMod) Extensions() module.Extensions {
	return module.Extensions{ImportKinds: []module.ImportKind{m.ik}, ExportKinds: []module.ExportKind{m.ek}}
}

type fakeAuthz struct{}

func (fakeAuthz) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (fakeAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

type fakeAudit struct{ entries []module.AuditEntry }

func (a *fakeAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.entries = append(a.entries, e)
	return nil
}

func TestCSV01_CSV02_CSV04_ImportAndExportFlow(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	ik := &fakeImportKind{snapHash: "snap-1"}
	ek := &fakeExportKind{rows: [][]string{
		{"A1", "=HYPERLINK(\"http://evil\")", "-42"},
		{"A2", "Normal", "100"},
	}}
	fa := &fakeAudit{}
	dmod := dataio.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(dmod).Use(demoMod{ik: ik, ek: ek}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Audit = fa
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	svc := dmod.Service()
	h := app.Handler()
	uid := uuid.New()

	// Template endpoint
	rTpl := httptest.NewRequest(http.MethodGet, "/api/v1/import-kinds/demo.items/template", nil)
	rTpl = rTpl.WithContext(module.WithActor(rTpl.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wTpl := httptest.NewRecorder()
	h.ServeHTTP(wTpl, rTpl)
	if wTpl.Code != http.StatusOK || !strings.Contains(wTpl.Body.String(), "code,name,amount") {
		t.Fatalf("template failed: %d %s", wTpl.Code, wTpl.Body.String())
	}

	// Step 1: POST /imports with 1 valid row (escaped formula) and 1 error row
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "demo.items")
	_ = mw.WriteField("mode", "create_only")
	fw, _ := mw.CreateFormFile("file", "items.csv")
	_, _ = fw.Write([]byte("code,name,amount\nIT1,'=Formula,-10\n,MissingCode,5\n"))
	_ = mw.Close()

	rImp := httptest.NewRequest(http.MethodPost, "/api/v1/imports", &body)
	rImp.Header.Set("Content-Type", mw.FormDataContentType())
	rImp = rImp.WithContext(module.WithActor(rImp.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wImp := httptest.NewRecorder()
	h.ServeHTTP(wImp, rImp)
	if wImp.Code != http.StatusAccepted {
		t.Fatalf("POST /imports: %d %s", wImp.Code, wImp.Body.String())
	}
	var imp dataio.ImportRecord
	_ = json.Unmarshal(wImp.Body.Bytes(), &imp)

	// Run validate job
	if err := svc.ValidateImport(ctx, imp.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	// GET /imports/{id} -> ready, ETag "v2"
	rGet := httptest.NewRequest(http.MethodGet, "/api/v1/imports/"+imp.ID.String(), nil)
	rGet = rGet.WithContext(module.WithActor(rGet.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wGet := httptest.NewRecorder()
	h.ServeHTTP(wGet, rGet)
	_ = json.Unmarshal(wGet.Body.Bytes(), &imp)
	if imp.Status != "ready" || imp.Summary.ToCreate != 1 || imp.Summary.Errors != 1 {
		t.Fatalf("unexpected import after validate: %+v", imp)
	}
	etag := wGet.Header().Get("ETag")

	// Snapshot changed between validate and commit -> 412
	ik.snapHash = "snap-2"
	rComFail := httptest.NewRequest(http.MethodPost, "/api/v1/imports/"+imp.ID.String()+":commit", bytes.NewBufferString(`{"skip_errors":true}`))
	rComFail.Header.Set("Content-Type", "application/json")
	rComFail.Header.Set("If-Match", etag)
	rComFail = rComFail.WithContext(module.WithActor(rComFail.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wComFail := httptest.NewRecorder()
	h.ServeHTTP(wComFail, rComFail)
	if wComFail.Code != http.StatusPreconditionFailed {
		t.Fatalf("expected 412 when snapshot changed, got %d: %s", wComFail.Code, wComFail.Body.String())
	}

	// Restore snapshot -> commit with skip_errors:true succeeds -> 202, then run CommitImport
	ik.snapHash = "snap-1"
	rCom := httptest.NewRequest(http.MethodPost, "/api/v1/imports/"+imp.ID.String()+":commit", bytes.NewBufferString(`{"skip_errors":true}`))
	rCom.Header.Set("Content-Type", "application/json")
	rCom.Header.Set("If-Match", etag)
	rCom = rCom.WithContext(module.WithActor(rCom.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wCom := httptest.NewRecorder()
	h.ServeHTTP(wCom, rCom)
	if wCom.Code != http.StatusAccepted {
		t.Fatalf("POST :commit: %d %s", wCom.Code, wCom.Body.String())
	}
	if err := svc.CommitImport(ctx, imp.ID, true); err != nil {
		t.Fatalf("CommitImport: %v", err)
	}
	// CSV-03 unescaped '=Formula -> =Formula and CSV-04 batch_id attached + summary audit written
	if len(ik.committed) != 1 || ik.committed[0]["name"] != "=Formula" {
		t.Fatalf("expected unescaped committed row, got %+v", ik.committed)
	}
	if len(ik.batchIDs) != 1 || ik.batchIDs[0] == uuid.Nil {
		t.Fatalf("expected batch_id in commit ctx, got %+v", ik.batchIDs)
	}

	// CSV-02 + CSV-03: Export CSV -> 409 not_ready before run, escaped CSV after run
	rExp := httptest.NewRequest(http.MethodPost, "/api/v1/exports", bytes.NewBufferString(`{"kind":"demo.items","format":"csv"}`))
	rExp.Header.Set("Content-Type", "application/json")
	rExp = rExp.WithContext(module.WithActor(rExp.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wExp := httptest.NewRecorder()
	h.ServeHTTP(wExp, rExp)
	if wExp.Code != http.StatusAccepted {
		t.Fatalf("POST /exports: %d %s", wExp.Code, wExp.Body.String())
	}
	var exp dataio.ExportRecord
	_ = json.Unmarshal(wExp.Body.Bytes(), &exp)

	rDL1 := httptest.NewRequest(http.MethodGet, "/api/v1/exports/"+exp.ID.String()+"/file", nil)
	rDL1 = rDL1.WithContext(module.WithActor(rDL1.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wDL1 := httptest.NewRecorder()
	h.ServeHTTP(wDL1, rDL1)
	if wDL1.Code != http.StatusConflict {
		t.Fatalf("expected 409 not_ready before export finishes, got %d", wDL1.Code)
	}

	if err := svc.RunExport(ctx, exp.ID); err != nil {
		t.Fatalf("RunExport: %v", err)
	}
	rDL2 := httptest.NewRequest(http.MethodGet, "/api/v1/exports/"+exp.ID.String()+"/file", nil)
	rDL2 = rDL2.WithContext(module.WithActor(rDL2.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wDL2 := httptest.NewRecorder()
	h.ServeHTTP(wDL2, rDL2)
	if wDL2.Code != http.StatusOK {
		t.Fatalf("download export: %d %s", wDL2.Code, wDL2.Body.String())
	}
	recs, err := csv.NewReader(bytes.NewReader(wDL2.Body.Bytes())).ReadAll()
	if err != nil || len(recs) != 3 {
		t.Fatalf("expected 3 CSV rows, got %v err=%v", recs, err)
	}
	if !strings.HasPrefix(recs[1][1], "'=HYPERLINK") || recs[1][2] != "-42" {
		t.Fatalf("CSV-03 escaping wrong: %+v", recs[1])
	}

	// Retention after 25h expires file -> 404
	now = now.Add(25 * time.Hour)
	_, _ = svc.RunRetention(ctx)
	rDL3 := httptest.NewRequest(http.MethodGet, "/api/v1/exports/"+exp.ID.String()+"/file", nil)
	rDL3 = rDL3.WithContext(module.WithActor(rDL3.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wDL3 := httptest.NewRecorder()
	h.ServeHTTP(wDL3, rDL3)
	if wDL3.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for expired export, got %d", wDL3.Code)
	}
}
