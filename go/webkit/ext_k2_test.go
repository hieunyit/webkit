package webkit

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/jackc/pgx/v5/stdlib"
)

// TestEXT_W3_LoggerRedactsAndHonoursLevel: New() builds the SEC-11 redacting logger and observability.log_level.
func TestEXT_W3_LoggerRedactsAndHonoursLevel(t *testing.T) {
	var buf bytes.Buffer
	cfg := &config.Config{}
	cfg.Observability.LogLevel = "warn"
	l := newLogger(&buf, cfg)
	l.Info("hidden by level")
	l.Warn("login", "password", "hunter2", "api_token", "wk_abc", "user", "ok")
	out := buf.String()
	if strings.Contains(out, "hidden by level") {
		t.Fatal("log_level=warn must drop info")
	}
	if strings.Contains(out, "hunter2") || strings.Contains(out, "wk_abc") {
		t.Fatalf("secrets leaked: %s", out)
	}
	if !strings.Contains(out, `"user":"ok"`) {
		t.Fatalf("non-secret attr lost: %s", out)
	}
	if New(cfg).Logger() == nil {
		t.Fatal("New must set a logger")
	}
}

type extRunMod struct {
	module.Base
	order *[]string
	delay time.Duration
}

func (extRunMod) Name() string { return "extrun" }
func (m extRunMod) Run(ctx context.Context) error {
	<-ctx.Done()
	time.Sleep(m.delay) // a worker finishing its current unit after cancel
	*m.order = append(*m.order, "run-done")
	return nil
}
func (m extRunMod) Close(context.Context) error { *m.order = append(*m.order, "close"); return nil }

// TestEXT_W5_D1_ServeWaitsForRunnersThenCloses: Serve returns only after every Runner stopped, and Closer hooks
// (D1) run after that.
func TestEXT_W5_D1_ServeWaitsForRunnersThenCloses(t *testing.T) {
	var order []string
	cfg := &config.Config{}
	cfg.HTTP.Addr = "127.0.0.1:0"
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	app.Use(extRunMod{order: &order, delay: 300 * time.Millisecond})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	if err := app.Serve(ctx); err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "run-done" || order[1] != "close" {
		t.Fatalf("order=%v", order)
	}
}

// TestEXT_W2_NoticeGateWired: the gate is in the serve chain, passes when no notice exists, and answers 403
// privacy_notice_required for an unacknowledged user once a notice is published.
func TestEXT_W2_NoticeGateWired(t *testing.T) {
	src, err := os.ReadFile("serve.go")
	if err != nil || !strings.Contains(string(src), "RequireNoticeMiddleware()") {
		t.Fatal("serve.go must register privacy RequireNoticeMiddleware")
	}
	pool := extPool(t)
	ctx := context.Background()
	uid := extUser(t, pool)
	_, _ = pool.Exec(ctx, `TRUNCATE core.privacy_acknowledgements, core.privacy_notices CASCADE`)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `TRUNCATE core.privacy_acknowledgements, core.privacy_notices CASCADE`)
	})
	m := privacy.New()
	svc := m.Service()
	svc.DB, svc.NoticeEnabled = pool, true
	h := svc.RequireNoticeMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	call := func(path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	svc.ResetNoticeCache()
	if c := call("/api/v1/users"); c != 204 {
		t.Fatalf("no notice yet must not block: %d", c)
	}
	_, _ = pool.Exec(ctx, `INSERT INTO core.privacy_notices (version, content) VALUES (1,'x')`)
	svc.ResetNoticeCache()
	if c := call("/api/v1/users"); c != 403 {
		t.Fatalf("unacknowledged must be 403: %d", c)
	}
	if c := call("/api/v1/me/privacy-notice:acknowledge"); c != 204 {
		t.Fatalf("acknowledge must pass: %d", c)
	}
	_, _ = pool.Exec(ctx, `INSERT INTO core.privacy_acknowledgements (user_id, notice_version) VALUES ($1,1)`, uid)
	if c := call("/api/v1/users"); c != 204 {
		t.Fatalf("acknowledged must pass: %d", c)
	}
}

// TestEXT_S4_PGLimiterSharedAcrossPods: two limiter instances (two pods) share one counter through Postgres.
func TestEXT_S4_PGLimiterSharedAcrossPods(t *testing.T) {
	pool := extPool(t)
	ctx := context.Background()
	key := uuid.NewString()
	podA := &lazyPGLimiter{pool: func() *pgxpool.Pool { return pool }, fallback: ratelimit.NewMemoryLimiter(), log: slog.Default()}
	podB := &lazyPGLimiter{pool: func() *pgxpool.Pool { return pool }, fallback: ratelimit.NewMemoryLimiter(), log: slog.Default()}
	for i, l := range []*lazyPGLimiter{podA, podB, podA} {
		d, err := l.Allow(ctx, "ext_s4", key, 2, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if want := i < 2; d.Allowed != want {
			t.Fatalf("request %d allowed=%v want %v", i+1, d.Allowed, want)
		}
	}
}

// TestEXT_OPS06_RotateKeys: TOTP secrets and sealed job payloads under an old key move to the current key in
// batches; dry-run writes nothing; a second run is a no-op; old-key rows stay readable throughout.
func TestEXT_OPS06_RotateKeys(t *testing.T) {
	pool := extPool(t)
	ctx := context.Background()
	k := func(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	oldRing, _ := auth.ParseKeyring("1:" + k(1))
	newRing, _ := auth.ParseKeyring("1:" + k(1) + ",2:" + k(2))
	oldJob, _ := keys.Parse("1:" + k(3))
	newJob, _ := keys.Parse("1:" + k(3) + ",2:" + k(4))
	_, _ = pool.Exec(ctx, `DELETE FROM core.mfa_factors WHERE label='ext-ops06'`)
	_, _ = pool.Exec(ctx, `DELETE FROM core.jobs WHERE name IN ('ext.ops06','ext.ops06_foreign')`)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.jobs WHERE name='ext.ops06'`) })
	uid := extUser(t, pool)
	// P6: the database is shared with other packages, whose rows (sealed jobs, TOTP secrets under other test keys)
	// this keyring cannot open. They are not this test's rows: take them as a baseline and only check that rotating
	// adds no failure of its own (the flake was a foreign sealed job counted in rep.Failed).
	foreign, _ := keys.Parse("1:" + k(9)) // another package's key: a row this keyring cannot open
	fs, _ := foreign.Seal(sealPurposeEmail, []byte(`{"subject":"other"}`))
	if _, err := pool.Exec(ctx, `INSERT INTO core.jobs (id,name,payload,status,finished_at) VALUES ($1,'ext.ops06_foreign',jsonb_build_object('sealed',$2::text),'succeeded',now())`, uuid.New(), fs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.jobs WHERE name='ext.ops06_foreign'`) })
	base, err := RotateKeys(ctx, pool, RotateKeysInput{TOTP: newRing, JobSeal: newJob, DryRun: true, Batch: 50})
	if err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	for i := 0; i < 5; i++ {
		id := uuid.New()
		ids = append(ids, id)
		ct, ver, _ := oldRing.Seal([]byte("TOTPSECRET"), id[:])
		if _, err := pool.Exec(ctx, `INSERT INTO core.mfa_factors (id,user_id,type,label,secret_enc,key_version,confirmed_at) VALUES ($1,$2,'totp','ext-ops06',$3,$4,now())`, id, uid, ct, ver); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		s, _ := oldJob.Seal(sealPurposeEmail, []byte(`{"subject":"s"}`))
		if _, err := pool.Exec(ctx, `INSERT INTO core.jobs (id,name,payload,status,finished_at) VALUES ($1,'ext.ops06',jsonb_build_object('sealed',$2::text),'succeeded',now())`, uuid.New(), s); err != nil {
			t.Fatal(err)
		}
	}
	in := RotateKeysInput{TOTP: newRing, JobSeal: newJob, DryRun: true, Batch: 2}
	rep, err := RotateKeys(ctx, pool, in)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Found["totp:v1"] < 5 || rep.Found["job_seal:v1"] < 3 || rep.Rotated["totp:v1"] != 0 {
		t.Fatalf("dry-run report %+v", rep)
	}
	var v1 int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.mfa_factors WHERE label='ext-ops06' AND key_version=1`).Scan(&v1)
	if v1 != 5 {
		t.Fatal("dry-run wrote")
	}
	in.DryRun = false
	rep, err = RotateKeys(ctx, pool, in)
	if err != nil || rep.Rotated["totp:v1"] < 5 || rep.Rotated["job_seal:v1"] < 3 || !maps.Equal(rep.Failed, base.Failed) {
		t.Fatalf("rotate report %+v (foreign failures before: %v) err=%v", rep, base.Failed, err)
	}
	// rotated rows open with the new keyring (and the old one still lists v1 for rollback)
	var ct []byte
	var ver int
	_ = pool.QueryRow(ctx, `SELECT secret_enc, key_version FROM core.mfa_factors WHERE id=$1`, ids[0]).Scan(&ct, &ver)
	if p, err := newRing.Open(ct, ver, ids[0][:]); err != nil || string(p) != "TOTPSECRET" || ver != 2 {
		t.Fatalf("rotated secret: ver=%d err=%v", ver, err)
	}
	var sealed string
	_ = pool.QueryRow(ctx, `SELECT payload->>'sealed' FROM core.jobs WHERE name='ext.ops06' LIMIT 1`).Scan(&sealed)
	if !strings.HasPrefix(sealed, "2.") {
		t.Fatalf("job payload not rotated: %s", sealed[:3])
	}
	if p, err := newJob.Open(sealPurposeEmail, sealed); err != nil || string(p) != `{"subject":"s"}` {
		t.Fatalf("rotated payload: %v", err)
	}
	rep, _ = RotateKeys(ctx, pool, in)
	if rep.Rotated["totp:v1"] != 0 || rep.Rotated["job_seal:v1"] != 0 {
		t.Fatalf("second run must be a no-op: %+v", rep)
	}
	_ = atomic.Int32{}
}

func extPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	pool, err := db.Connect(context.Background(), dsn, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()
	if err := migrations.Up(context.Background(), sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	return pool
}

func extUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO core.users (id, email, name) VALUES ($1, $2, 'T')`, id, id.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	return id
}
