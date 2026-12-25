package audit_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// oldPartition creates a partition three years back with n events (+ PII) spread over the month.
func oldPartition(t *testing.T, svc *audit.Service, pool *pgxpool.Pool, n int) string {
	t.Helper()
	ctx := context.Background()
	m := time.Now().UTC().AddDate(-3, 0, 0)
	m = time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, time.UTC)
	name := "audit_events_" + m.Format("2006_01")
	drop := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.audit_pii WHERE occurred_at < $1`, m.AddDate(0, 1, 0))
		_, _ = pool.Exec(ctx, fmt.Sprintf(`DO $$ BEGIN IF EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid = to_regclass('core.%s')) THEN
			ALTER TABLE core.audit_events DETACH PARTITION core.%s; END IF; END $$`, name, name))
		_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS core.`+name+` CASCADE`)
	}
	drop()
	t.Cleanup(drop)
	if err := svc.EnsurePartition(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH e AS (INSERT INTO core.audit_events(id, occurred_at, action)
		SELECT gen_random_uuid(), $1::timestamptz + (g * 28.0 / $2) * interval '1 day', 'user.update' FROM generate_series(0, $2 - 1) g RETURNING id, occurred_at)
		INSERT INTO core.audit_pii(audit_event_id, occurred_at, ip) SELECT id, occurred_at, '1.2.3.4' FROM e`, m, n); err != nil {
		t.Fatal(err)
	}
	return name
}

func attached(t *testing.T, pool *pgxpool.Pool, name string) (exists, isPartition bool) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT to_regclass('core.'||$1) IS NOT NULL,
		EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid = to_regclass('core.'||$1))`, name).Scan(&exists, &isPartition); err != nil {
		t.Fatal(err)
	}
	return
}

// TestT_2_RetentionInterruptedRecovers: when the DROP of `partitions --drop` fails (or the run is killed there), the
// detach is rolled back with it. Detached on its own, the partition would no longer be found by the next run and would
// stay on disk forever.
func TestT_2_RetentionInterruptedRecovers(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := newSvc(t, pool)
	name := oldPartition(t, svc, pool, 500)
	if _, err := pool.Exec(ctx, `CREATE VIEW core.t2_blocker AS SELECT id FROM core.`+name); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DROP VIEW IF EXISTS core.t2_blocker`) }()
	if n, err := svc.RunRetention(ctx, pool, 12, true); err == nil || n != 0 {
		t.Fatalf("drop of a partition with a dependent view: n=%d err=%v, want an error", n, err)
	}
	if exists, part := attached(t, pool, name); !exists || !part {
		t.Fatalf("after the failed run: exists=%v attached=%v, want the partition still attached", exists, part)
	}
	if _, err := pool.Exec(ctx, `DROP VIEW core.t2_blocker`); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.RunRetention(ctx, pool, 12, true); err != nil || n != 1 {
		t.Fatalf("next run: n=%d err=%v", n, err)
	}
	if exists, _ := attached(t, pool, name); exists {
		t.Fatal("partition still there after the successful run")
	}
	var pii int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_pii WHERE occurred_at < now() - interval '1 year'`).Scan(&pii); err != nil || pii != 0 {
		t.Fatalf("audit_pii rows left: %d %v", pii, err)
	}
}

// TestT_2_DetachVacuumsFirst: DETACH holds ACCESS EXCLUSIVE on core.audit_events while Postgres looks for audit_pii rows
// of the partition. Retention vacuums both tables before it, which makes that check index-only (measured in
// docs/PERF.md: 2.1M events, 5.0 s -> 0.5 s).
func TestT_2_DetachVacuumsFirst(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := newSvc(t, pool)
	name := oldPartition(t, svc, pool, 2000)
	one, err := db.Connect(ctx, pool.Config().ConnString(), 1) // one session, so its own statistics can be flushed
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	vacuums := func(table string) (n int64) {
		if _, err := one.Exec(ctx, `SELECT pg_stat_force_next_flush()`); err != nil {
			t.Fatal(err)
		}
		if err := one.QueryRow(ctx, `SELECT vacuum_count FROM pg_stat_user_tables WHERE relid = to_regclass('core.'||$1)`, table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	pii := vacuums("audit_pii")
	if n, err := svc.RunRetention(ctx, one, 12, false); err != nil || n != 1 {
		t.Fatalf("retention: n=%d err=%v", n, err)
	}
	if exists, part := attached(t, pool, name); !exists || part {
		t.Fatalf("exists=%v attached=%v, want a standalone table", exists, part)
	}
	if got := vacuums("audit_pii") - pii; got != 1 {
		t.Errorf("audit_pii vacuumed %d times, want 1", got)
	}
	if got := vacuums(name); got != 1 { // not relallvisible: any open transaction in the database would change it
		t.Errorf("partition vacuumed %d times, want 1", got)
	}
}

// TestT_2_ForwardBatchOneQuery: a batch of n audit events is loaded with one statement (it was one per event, each
// probing every partition), lines keep the delivery order, and an event whose row is gone is skipped. An outbox
// payload without occurred_at still works.
func TestT_2_ForwardBatchOneQuery(t *testing.T) {
	base := testPool(t)
	resetAuditTables(t, base)
	ctx := context.Background()
	svc := newSvc(t, base)
	for range 20 {
		seedEvent(t, svc, base)
	}
	tr := &countingTracer{}
	pool, err := db.ConnectWithOptions(ctx, base.Config().ConnString(), db.Options{MaxConns: 2, Tracer: tr})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rows, err := base.Query(ctx, `SELECT id, occurred_at FROM core.audit_events ORDER BY md5(id::text)`)
	if err != nil {
		t.Fatal(err)
	}
	var evs []module.Event
	var want []string
	for rows.Next() {
		var id uuid.UUID
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			t.Fatal(err)
		}
		// nanosecond digits, as time.Now() published them; the column keeps microseconds
		data, _ := json.Marshal(map[string]any{"id": id, "occurred_at": at.Add(321 * time.Nanosecond)})
		evs = append(evs, module.Event{ID: uuid.New(), Data: data})
		want = append(want, id.String())
	}
	rows.Close()
	gone, _ := json.Marshal(map[string]any{"id": uuid.New(), "occurred_at": time.Now()})
	evs = append(evs[:10:10], append([]module.Event{{ID: uuid.New(), Data: gone}}, evs[10:]...)...)

	f, err := audit.NewForwarder(audit.ForwardConfig{Destination: "stdout", BatchSize: 100, Timeout: time.Second, MaxAttempts: 1}, pool)
	if err != nil {
		t.Fatal(err)
	}
	var out syncBuf
	f.SetOutput(&out)
	q0 := tr.queries.Load()
	if err := f.Forward(ctx, evs); err != nil {
		t.Fatal(err)
	}
	if n := tr.queries.Load() - q0; n != 1 {
		t.Errorf("batch of %d events: %d statements, want 1", len(evs), n)
	}
	var got []string
	dec := json.NewDecoder(strings.NewReader(out.String()))
	for dec.More() {
		var l struct {
			Key string `json:"idempotency_key"`
		}
		if err := dec.Decode(&l); err != nil {
			t.Fatal(err)
		}
		got = append(got, l.Key)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("forwarded %d lines in another order than delivered:\n got %v\nwant %v", len(got), got, want)
	}

	out = syncBuf{}
	old, _ := json.Marshal(map[string]any{"id": want[0]})
	if err := f.Forward(ctx, []module.Event{{ID: uuid.New(), Data: old}}); err != nil || out.String() == "" {
		t.Fatalf("payload without occurred_at: %v %q", err, out.String())
	}
}

// moduleAuthz grants audit:read on the scopes of one module only, named "module.kind" as the real ScopeFilter does.
type moduleAuthz struct {
	kind string
	id   uuid.UUID
}

func (a moduleAuthz) Check(_ context.Context, perm string, s *module.ScopeRef) error {
	if s != nil && s.Module+"."+s.Kind == a.kind && s.ID == a.id {
		return nil
	}
	return &module.PermissionError{Permission: perm}
}

func (a moduleAuthz) ScopeFilter(_ context.Context, _, kind string) (module.ScopeSet, error) {
	if kind == a.kind {
		return module.ScopeSet{IDs: []uuid.UUID{a.id}}, nil
	}
	return module.ScopeSet{}, nil
}

type crmMod struct{ module.Base }

func (crmMod) Name() string { return "crm" }
func (crmMod) AuditActions() []module.AuditAction {
	return []module.AuditAction{{Code: "crm.deal.update", Label: module.I18n{"vi": "x", "en": "x"}}}
}
func (crmMod) Extensions() module.Extensions {
	return module.Extensions{Scope: []module.ScopeProvider{fakeScopeProvider{kind: "customer"}}}
}

// EXTERNAL-7 4.6: two modules may use the same scope kind, even with the same id. A grant on inv.customer must not
// show the events of crm.customer.
func TestT_2_ScopedReadKeepsModulesApart(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	id, uid := uuid.New(), uuid.New()
	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).Use(scopeMod{kind: "customer"}, crmMod{}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = moduleAuthz{kind: "inv.customer", id: id}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid})
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		for m, action := range map[string]string{"inv": "inv.item.update", "crm": "crm.deal.update"} {
			if err := mod.Service().InTx(audit.WithScope(actx, &module.ScopeRef{Module: m, Kind: "customer", ID: id}), tx,
				module.AuditEntry{Action: action, TargetType: "x", TargetID: uuid.New()}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/audit-events", nil)
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, r.WithContext(actx))
	var lr audit.ListResult
	if err := json.Unmarshal(w.Body.Bytes(), &lr); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(lr.Items) != 1 || lr.Items[0].Action != "inv.item.update" {
		t.Fatalf("a reader of inv.customer sees %+v, want only the inv event", lr.Items)
	}
}
