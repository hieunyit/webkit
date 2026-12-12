package dataio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

// TestP_P3a_Import5000Rows: a 5,000-row CSV (every 7th row invalid) is staged with one COPY and validated with one
// batched UPDATE; line numbers (header = line 1) and per-row status/errors stay exactly as before. Logs the timings
// recorded in docs/PERF.md (P3a).
func TestP_P3a_Import5000Rows(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ik := &fakeImportKind{snapHash: "s"}
	dmod := dataio.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(dmod).Use(demoMod{ik: ik, ek: &fakeExportKind{}}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Audit = &fakeAudit{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	h := app.Handler()
	uid := uuid.New()

	const n = dataio.MaxImportRows
	var csvBuf bytes.Buffer
	csvBuf.WriteString("code,name,amount\n")
	for i := 0; i < n; i++ {
		code := fmt.Sprintf("C%05d", i)
		if i%7 == 3 {
			code = "" // ValidateRow -> {"code":"required"}
		}
		fmt.Fprintf(&csvBuf, "%s,Item %d with a reasonably long name,%d\n", code, i, i)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "demo.items")
	_ = mw.WriteField("mode", "create_only")
	fw, _ := mw.CreateFormFile("file", "big.csv")
	_, _ = fw.Write(csvBuf.Bytes())
	_ = mw.Close()

	r := httptest.NewRequest(http.MethodPost, "/api/v1/imports", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
	w := httptest.NewRecorder()
	t0 := time.Now()
	h.ServeHTTP(w, r)
	upload := time.Since(t0)
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST /imports: %d %s", w.Code, w.Body.String())
	}
	var imp dataio.ImportRecord
	_ = json.Unmarshal(w.Body.Bytes(), &imp)

	t1 := time.Now()
	if err := dmod.Service().ValidateImport(ctx, imp.ID); err != nil {
		t.Fatal(err)
	}
	validate := time.Since(t1)

	wantErr := 0
	for i := 0; i < n; i++ {
		if i%7 == 3 {
			wantErr++
		}
	}
	var total, errs, creates, minLine, maxLine int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='error'), count(*) FILTER (WHERE status='create'), min(line), max(line)
		FROM core.import_rows WHERE import_id=$1`, imp.ID).Scan(&total, &errs, &creates, &minLine, &maxLine); err != nil {
		t.Fatal(err)
	}
	if total != n || errs != wantErr || creates != n-wantErr || minLine != 2 || maxLine != n+1 {
		t.Fatalf("rows=%d errors=%d creates=%d lines %d..%d; want %d/%d/%d lines 2..%d", total, errs, creates, minLine, maxLine, n, wantErr, n-wantErr, n+1)
	}
	// row i (0-based) is on CSV line i+2; spot-check one invalid and one valid row keep their data and errors
	var raw, errsJSON, st string
	if err := pool.QueryRow(ctx, `SELECT raw_data::text, errors::text, status FROM core.import_rows WHERE import_id=$1 AND line=$2`, imp.ID, 3+2).Scan(&raw, &errsJSON, &st); err != nil {
		t.Fatal(err)
	}
	if st != "error" || errsJSON != `[{"column": "code", "message": "required"}]` || !bytes.Contains([]byte(raw), []byte(`"Item 3 with`)) {
		t.Fatalf("line 5: status=%s errors=%s raw=%s", st, errsJSON, raw)
	}
	if err := pool.QueryRow(ctx, `SELECT raw_data->>'code', errors::text, status FROM core.import_rows WHERE import_id=$1 AND line=$2`, imp.ID, 4+2).Scan(&raw, &errsJSON, &st); err != nil {
		t.Fatal(err)
	}
	if st != "create" || errsJSON != "[]" || raw != "C00004" {
		t.Fatalf("line 6: status=%s errors=%s code=%s", st, errsJSON, raw)
	}
	t.Logf("P3a %d rows: POST /imports %v, ValidateImport %v", n, upload.Round(time.Millisecond), validate.Round(time.Millisecond))
}
