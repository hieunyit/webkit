package audit_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// ---- #3 AUD-05: forwarder ----

type fwdEnv struct {
	pool *pgxpool.Pool
	svc  *audit.Service
	jobs *jobs.Service
	now  *atomic.Pointer[time.Time]
}

func loadCfg(t *testing.T, yaml string) *config.Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(p)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	return c
}

func newForwardEnv(t *testing.T, auditYAML string) *fwdEnv {
	t.Helper()
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM core.event_deliveries; DELETE FROM core.outbox_events`); err != nil {
		t.Fatal(err)
	}
	now := &atomic.Pointer[time.Time]{}
	t0 := time.Now().UTC()
	now.Store(&t0)
	cfg := loadCfg(t, "app:\n  deploy_env: development\naudit:\n"+auditYAML)
	am, jm := audit.New(), jobs.New()
	app := webkit.New(cfg).UseCore(am, jm).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
		d.Clock = module.ClockFunc(func() time.Time { return *now.Load() })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	jm.Service().BaseBackoff = time.Second
	return &fwdEnv{pool: pool, svc: am.Service(), jobs: jm.Service(), now: now}
}

func (e *fwdEnv) record(t *testing.T, n int) []uuid.UUID {
	t.Helper()
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.9.8.7"})
	ctx = audit.WithActorInfo(ctx, "Alice", "alice@example.test")
	for i := 0; i < n; i++ {
		if err := db.WithTx(ctx, e.pool, func(tx pgx.Tx) error {
			return e.svc.InTx(ctx, tx, module.AuditEntry{Action: "group.created", TargetType: "group", TargetID: uuid.New(), Changes: map[string]any{"name": "g"}})
		}); err != nil {
			t.Fatalf("record: %v", err)
		}
	}
	var ids []uuid.UUID
	rows, _ := e.pool.Query(context.Background(), `SELECT id FROM core.audit_events ORDER BY occurred_at`)
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	return ids
}

func (e *fwdEnv) deliveries(t *testing.T, status string) int {
	t.Helper()
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.event_deliveries WHERE subscription='audit.forward' AND status=$1`, status).Scan(&n)
	return n
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// stdout: one batch delivers every pending event as JSON lines (schema, idempotency key, no PII by default).
func TestM_3_ForwardStdoutBatchAtLeastOnce(t *testing.T) {
	e := newForwardEnv(t, "  forward: stdout\n  forward_batch_size: 50\n")
	f := e.svc.Forwarder()
	if f == nil {
		t.Fatal("forwarder not installed for audit.forward=stdout")
	}
	var out syncBuf
	f.SetOutput(&out)
	ids := e.record(t, 3)
	if st, err := e.svc.ForwardStats(context.Background()); err != nil || st.Pending != 3 {
		t.Fatalf("stats before: %+v %v", st, err)
	}
	if worked, err := e.jobs.DispatchEventsOnce(context.Background()); !worked || err != nil {
		t.Fatalf("dispatch: %v %v", worked, err)
	}
	if n := e.deliveries(t, "delivered"); n != 3 {
		t.Fatalf("one dispatch must deliver the whole batch: delivered=%d", n)
	}
	sc := bufio.NewScanner(strings.NewReader(out.String()))
	seen := map[string]bool{}
	for sc.Scan() {
		var line struct {
			Schema         string         `json:"schema"`
			Source         string         `json:"source"`
			IdempotencyKey string         `json:"idempotency_key"`
			Event          map[string]any `json:"event"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		if line.Schema != audit.ForwardSchema || line.Source != "webkit" || line.Event["id"] != line.IdempotencyKey {
			t.Fatalf("line shape: %s", sc.Text())
		}
		if strings.Contains(sc.Text(), "10.9.8.7") || strings.Contains(sc.Text(), "alice@example.test") {
			t.Fatalf("PII forwarded without audit.forward_include_pii: %s", sc.Text())
		}
		seen[line.IdempotencyKey] = true
	}
	for _, id := range ids {
		if !seen[id.String()] {
			t.Fatalf("event %s not forwarded; out=%s", id, out.String())
		}
	}
	if st, _ := e.svc.ForwardStats(context.Background()); st.Pending != 0 {
		t.Fatalf("stats after: %+v", st)
	}
}

func TestM_3_ForwardIncludePII(t *testing.T) {
	e := newForwardEnv(t, "  forward: stdout\n  forward_include_pii: true\n")
	var out syncBuf
	e.svc.Forwarder().SetOutput(&out)
	e.record(t, 1)
	if _, err := e.jobs.DispatchEventsOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "10.9.8.7") || !strings.Contains(out.String(), "alice@example.test") {
		t.Fatalf("audit_pii missing with forward_include_pii=true: %s", out.String())
	}
}

// http: retried on 5xx inside the call, auth header from the secret env var, idempotency key header.
func TestM_3_ForwardHTTPRetryAuth(t *testing.T) {
	var calls atomic.Int32
	var gotAuth, gotKey, gotCT atomic.Value
	var body syncBuf
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		gotAuth.Store(r.Header.Get("Authorization"))
		gotKey.Store(r.Header.Get("Idempotency-Key"))
		gotCT.Store(r.Header.Get("Content-Type"))
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		_, _ = body.Write(b.Bytes())
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	t.Setenv("WEBKIT_AUDIT_FORWARD_AUTH", "Bearer s3cret")
	e := newForwardEnv(t, "  forward: "+srv.URL+"\n  forward_timeout: 2s\n")
	ids := e.record(t, 2)
	before := counterValue(metrics.AuditForwardFailures.WithLabelValues("http_5xx"))
	if _, err := e.jobs.DispatchEventsOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 || e.deliveries(t, "delivered") != 2 {
		t.Fatalf("calls=%d delivered=%d", calls.Load(), e.deliveries(t, "delivered"))
	}
	if gotAuth.Load() != "Bearer s3cret" || gotKey.Load() == "" || gotCT.Load() != "application/x-ndjson" {
		t.Fatalf("headers: auth=%v key=%v ct=%v", gotAuth.Load(), gotKey.Load(), gotCT.Load())
	}
	for _, id := range ids {
		if !strings.Contains(body.String(), `"idempotency_key":"`+id.String()+`"`) {
			t.Fatalf("event %s missing from body %s", id, body.String())
		}
	}
	if d := counterValue(metrics.AuditForwardFailures.WithLabelValues("http_5xx")) - before; d != 2 {
		t.Fatalf("http_5xx failures counted %v, want 2", d)
	}
}

// A destination that keeps refusing: the delivery is retried with backoff, then dead-lettered after max attempts.
func TestM_3_ForwardDeadLetter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest) // 4xx: no in-call retry
	}))
	defer srv.Close()
	e := newForwardEnv(t, "  forward: "+srv.URL+"\n  forward_max_attempts: 2\n")
	e.record(t, 1)
	ctx := context.Background()
	if _, err := e.jobs.DispatchEventsOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if e.deliveries(t, "pending") != 1 || calls.Load() != 1 {
		t.Fatalf("after attempt 1: pending=%d calls=%d", e.deliveries(t, "pending"), calls.Load())
	}
	later := e.now.Load().Add(time.Minute)
	e.now.Store(&later)
	if _, err := e.jobs.DispatchEventsOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if e.deliveries(t, "failed") != 1 {
		t.Fatalf("not dead-lettered after max attempts: failed=%d pending=%d", e.deliveries(t, "failed"), e.deliveries(t, "pending"))
	}
	if st, _ := e.svc.ForwardStats(ctx); st.DeadLetter != 1 || st.Pending != 0 {
		t.Fatalf("stats: %+v", st)
	}
}

func TestM_3_ForwardConfigValidation(t *testing.T) {
	for _, bad := range []string{"  forward: fluent-bit:24224\n", "  forward: stdout\n  forward_batch_size: 0\n", "  forward: https://\n"} {
		c := loadCfg(t, "audit:\n"+bad)
		if _, err := audit.ForwardConfigFrom(c); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	c := loadCfg(t, "audit:\n  forward: https://siem.example/ingest\n")
	fc, err := audit.ForwardConfigFrom(c)
	if err != nil || fc.BatchSize != 100 || !fc.TLSVerify || fc.IncludePII || fc.MaxAttempts != 10 || fc.AuthHeader != "Authorization" {
		t.Fatalf("defaults: %+v %v", fc, err)
	}
}

// ---- #6 AUD-04/SEC-11: allowlist redaction ----

func TestM_6_RedactChangesAllowlist(t *testing.T) {
	in := map[string]any{
		"name": "n", "notes": "free text", "password": "x",
		"before": map[string]any{"name": "a", "secret_note": "s", "internal": 1},
		"after":  map[string]any{"name": "b", "internal": 2},
	}
	out, _ := audit.RedactChanges(in, []string{"name"}, true)
	b, _ := json.Marshal(out)
	if string(b) != `{"after":{"name":"b"},"before":{"name":"a"},"name":"n"}` {
		t.Fatalf("registered allowlist: %s", b)
	}
	// AuditEntry-level nested values of allowed fields stay, minus denylisted keys
	out, _ = audit.RedactChanges(map[string]any{"scope": map[string]any{"id": "1", "api_key": "k"}}, []string{"scope"}, true)
	if b, _ := json.Marshal(out); string(b) != `{"scope":{"id":"1"}}` {
		t.Fatalf("nested allowed: %s", b)
	}
	// registered with no field: nothing recorded
	if out, _ := audit.RedactChanges(map[string]any{"to": "a@b.c"}, []string{}, true); len(out) != 0 {
		t.Fatalf("empty allowlist kept %v", out)
	}
}

func TestM_6_RedactChangesDefault(t *testing.T) {
	type sub struct {
		A string `json:"a"`
	}
	in := map[string]any{
		"count": 3, "ids": []string{"a", "b"}, "token": "t",
		"profile": map[string]any{"bio": "free"},               // free-form object: dropped
		"list":    []any{map[string]any{"x": 1}},               // list of objects: dropped
		"obj":     sub{A: "1"},                                 // struct -> object: dropped
		"status":  map[string]any{"before": "a", "after": "b"}, // pair of scalars: kept
		"before":  map[string]any{"name": "x", "meta": map[string]any{"k": "v"}},
	}
	out, dropped := audit.RedactChanges(in, nil, false)
	b, _ := json.Marshal(out)
	if !dropped || string(b) != `{"before":{"name":"x"},"count":3,"ids":["a","b"],"status":{"after":"b","before":"a"}}` {
		t.Fatalf("default: dropped=%v %s", dropped, b)
	}
}

// InTx applies the module-declared allowlist, the entry override and the core allowlists.
func TestM_6_InTxAppliesAllowlists(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	am := audit.New()
	mod := allowMod{}
	app := webkit.New(&config.Config{}).UseCore(am).Use(mod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := am.Service()
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	write := func(e module.AuditEntry) string {
		t.Helper()
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return svc.InTx(ctx, tx, e) }); err != nil {
			t.Fatal(err)
		}
		var ch string
		_ = pool.QueryRow(context.Background(), `SELECT changes::text FROM core.audit_events WHERE action=$1 ORDER BY occurred_at DESC LIMIT 1`, e.Action).Scan(&ch)
		return ch
	}
	if ch := write(module.AuditEntry{Action: "thing.update", Changes: map[string]any{"title": "t", "body": "private"}}); ch != `{"title": "t"}` {
		t.Fatalf("module allowlist: %s", ch)
	}
	if ch := write(module.AuditEntry{Action: "thing.update", Fields: []string{"body"}, Changes: map[string]any{"title": "t", "body": "b"}}); ch != `{"body": "b"}` {
		t.Fatalf("entry override: %s", ch)
	}
	if ch := write(module.AuditEntry{Action: "settings.test_email", Changes: map[string]any{"to": "admin@example.test"}}); ch != `{}` {
		t.Fatalf("core allowlist settings.test_email: %s", ch)
	}
	if ch := write(module.AuditEntry{Action: "user.updated", Changes: map[string]any{"name": "N", "email": "e@x.y", "password_hash": "h"}}); ch != `{"name": "N"}` {
		t.Fatalf("core allowlist user.updated: %s", ch)
	}
}

type allowMod struct{ module.Base }

func (allowMod) Name() string { return "thing" }
func (allowMod) AuditActions() []module.AuditAction {
	return []module.AuditAction{module.Action("thing.update", "Sửa", "Update").WithFields("title")}
}

// ---- security events counter (for M2 alerts) ----

func TestM_1_SecurityEventsCounter(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	svc := newSvc(t, pool)
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	cases := []struct {
		e     module.AuditEntry
		label string
	}{
		{module.AuditEntry{Action: "role_binding.created", Changes: map[string]any{"role_code": "super_admin"}}, "rbac.super_admin_granted"},
		{module.AuditEntry{Action: "sso.break_glass"}, "sso.break_glass"},
		{module.AuditEntry{Action: "user.mfa_reset"}, "mfa.reset"},
		{module.AuditEntry{Action: "auth.mfa_factor_removed"}, "mfa.disabled"},
		{module.AuditEntry{Action: "security.bulk_read"}, "security.bulk_read"},
		{module.AuditEntry{Action: "dataio.export.create"}, "export.created"},
		{module.AuditEntry{Action: "dataio.export.download"}, "export.downloaded"},
	}
	for _, c := range cases {
		before := counterValue(metrics.SecurityEvents.WithLabelValues(c.label))
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return svc.InTx(ctx, tx, c.e) }); err != nil {
			t.Fatal(err)
		}
		if d := counterValue(metrics.SecurityEvents.WithLabelValues(c.label)) - before; d != 1 {
			t.Errorf("%s: %s counted %v", c.e.Action, c.label, d)
		}
	}
	// a non-super-admin grant is not a security event
	before := counterValue(metrics.SecurityEvents.WithLabelValues("rbac.super_admin_granted"))
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return svc.InTx(ctx, tx, module.AuditEntry{Action: "role_binding.created", Changes: map[string]any{"role_code": "owner"}})
	})
	if counterValue(metrics.SecurityEvents.WithLabelValues("rbac.super_admin_granted")) != before {
		t.Error("owner grant counted as super admin grant")
	}
}

func counterValue(c prometheus.Counter) float64 {
	var m dto.Metric
	if err := c.Write(&m); err != nil || m.Counter == nil {
		return 0
	}
	return m.Counter.GetValue()
}
