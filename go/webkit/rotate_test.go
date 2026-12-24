package webkit

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/config"
)

// COR-09 (CORE-08): the exit decision of rotate-keys, independent of the database.
func TestCOR09_RotateExitErr(t *testing.T) {
	clean := newRotateReport()
	clean.Found["totp:v1"] = 3
	if clean.HasFailures() || clean.FailedTotal() != 0 {
		t.Fatal("report without failures reports failures")
	}
	if err := rotateExitErr(clean, false); err != nil {
		t.Fatalf("no failures must exit 0: %v", err)
	}
	if err := rotateExitErr(nil, false); err != nil {
		t.Fatalf("nil report: %v", err)
	}
	bad := newRotateReport()
	bad.Failed["totp:v7"] = 1
	bad.Failed["job_seal:v3"] = 2
	bad.Failed["job_seal:v4"] = 0
	if !bad.HasFailures() || bad.FailedTotal() != 3 {
		t.Fatalf("FailedTotal=%d", bad.FailedTotal())
	}
	err := rotateExitErr(bad, false)
	if err == nil || !strings.Contains(err.Error(), "3 rows could not be decrypted") {
		t.Fatalf("failures must exit non-zero: %v", err)
	}
	if err := rotateExitErr(bad, true); err != nil {
		t.Fatalf("--allow-failures must exit 0: %v", err)
	}
}

// COR-09 through the CLI: a TOTP row sealed under a key version the keyring does not hold makes rotate-keys fail
// (dry-run and real run) after printing the report; --allow-failures exits 0. Other packages share the database, so
// the test only relies on its own row being counted (a clean exit-0 run is covered by TestCOR09_RotateExitErr).
func TestCOR09_RotateKeysCLIExitsNonZeroOnUndecryptableRows(t *testing.T) {
	pool := extPool(t)
	ctx := context.Background()
	k := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	ring := "1:" + k(1)
	for _, n := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+n, ring)
	}
	t.Setenv("WEBKIT_DB_URL", testdb.URL(t))

	// A secret sealed under v77, a key version absent from the keyring the command will load.
	const ver = 77
	foreign, err := auth.ParseKeyring("77:" + k(0x77))
	if err != nil {
		t.Fatal(err)
	}
	uid := extUser(t, pool)
	id := uuid.New()
	ct, v, err := foreign.Seal([]byte("TOTPSECRET"), id[:])
	if err != nil || v != ver {
		t.Fatalf("seal: v=%d err=%v", v, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.mfa_factors (id,user_id,type,label,secret_enc,key_version,confirmed_at)
		VALUES ($1,$2,'totp','cor09',$3,$4,now())`, id, uid, ct, ver); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.mfa_factors WHERE id=$1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, uid)
	})

	run := func(args ...string) (string, error) {
		t.Helper()
		cfg, err := config.Load("../../webkit.yaml")
		if err != nil {
			t.Fatal(err)
		}
		app := New(cfg)
		app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout := os.Stdout
		os.Stdout = w
		done := make(chan string)
		go func() { b, _ := io.ReadAll(r); done <- string(b) }()
		err = app.RunCommand(ctx, "rotate-keys", args)
		os.Stdout = stdout
		_ = w.Close()
		return <-done, err
	}

	for _, tc := range []struct {
		args    []string
		wantErr bool
	}{
		{[]string{"--dry-run"}, true},
		{[]string{"--dry-run", "--allow-failures"}, false},
		{nil, true},
		{[]string{"--allow-failures"}, false},
	} {
		out, err := run(tc.args...)
		if !rotateLineHas(out, "totp:v77", "failed=1") {
			t.Errorf("%v: report not printed or row not counted as failed:\n%s", tc.args, out)
		}
		if tc.wantErr && (err == nil || !strings.Contains(err.Error(), "could not be decrypted")) {
			t.Errorf("%v: want non-zero exit, got %v", tc.args, err)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("%v: want exit 0, got %v", tc.args, err)
		}
	}
	// The undecryptable row is left untouched for the operator to investigate.
	var got int
	if err := pool.QueryRow(ctx, `SELECT key_version FROM core.mfa_factors WHERE id=$1`, id).Scan(&got); err != nil || got != ver {
		t.Fatalf("row changed: v=%d err=%v", got, err)
	}
}

// rotateLineHas reports whether one line of the printed report mentions label and want.
func rotateLineHas(out, label, want string) bool {
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == label && strings.Contains(l, want) {
			return true
		}
	}
	return false
}
