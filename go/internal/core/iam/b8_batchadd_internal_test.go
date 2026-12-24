package iam

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/notifyutil"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
	"github.com/hieunyit/webkit/go/platform/db"
)

// b8Audit is an audit service for the batch: InTx entries are deferred by the batch (like the core audit service)
// and kept once flushed in the committed transaction; RecordOutcome entries are the denials.
type b8Audit struct {
	mu        sync.Mutex
	committed []module.AuditEntry
	denied    []module.AuditEntry
}

func (a *b8Audit) InTx(ctx context.Context, _ pgx.Tx, e module.AuditEntry) error {
	if d := auditport.DeferredFrom(ctx); d != nil {
		d.Add(a, auditport.DeferredEntry{Ctx: ctx, Entry: e})
		return nil
	}
	a.mu.Lock()
	a.committed = append(a.committed, e)
	a.mu.Unlock()
	return nil
}

func (a *b8Audit) WriteDeferred(_ pgx.Tx, entries []auditport.DeferredEntry) error {
	a.mu.Lock()
	for _, e := range entries {
		a.committed = append(a.committed, e.Entry)
	}
	a.mu.Unlock()
	return nil
}

func (a *b8Audit) RecordOutcome(_ context.Context, result string, e module.AuditEntry) error {
	e.Result = result
	a.mu.Lock()
	a.denied = append(a.denied, e)
	a.mu.Unlock()
	return nil
}

type b8AllowAll struct{}

func (b8AllowAll) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (b8AllowAll) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

func b8Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool, err := db.Connect(ctx, testdb.URL(t), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	if _, err := sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`); err != nil {
		t.Fatal(err)
	}
	st, err := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	if err != nil {
		t.Fatal(err)
	}
	prov, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prov.Up(ctx); err != nil {
		t.Fatal(err)
	}
	return pool
}

// b8Notifier writes each notification in tx (public.b8_notes), like the core notifier, and fails for user fail.
type b8Notifier struct {
	fail uuid.UUID
	sent int
}

func (n *b8Notifier) Send(ctx context.Context, tx pgx.Tx, m module.Notification) error {
	if m.UserID == n.fail {
		_, err := tx.Exec(ctx, `SELECT 1/0`) // a SQL error: aborts whatever savepoint the send runs in
		return err
	}
	n.sent++
	_, err := tx.Exec(ctx, `INSERT INTO public.b8_notes(user_id) VALUES ($1)`, m.UserID)
	return err
}

// b8Subxacts reads the subtransaction cache of the backend running tx (PostgreSQL 16+).
func b8Subxacts(ctx context.Context, tx pgx.Tx) (n int, overflowed bool, err error) {
	if _, err = tx.Exec(ctx, `SELECT pg_stat_clear_snapshot()`); err != nil {
		return
	}
	err = tx.QueryRow(ctx, `SELECT s.subxact_count, s.subxact_overflowed
		FROM pg_stat_get_backend_idset() b(id), pg_stat_get_backend_subxact(b.id) s
		WHERE pg_stat_get_backend_pid(b.id) = pg_backend_pid()`).Scan(&n, &overflowed)
	return
}

// b8Run is one :batchAdd of ids into group, by actor, with Reapplicable as given. The subtransaction cache is read
// after Finish (its notifications included) or, when the batch fails, in the Apply of the last id.
type b8Run struct {
	reapplicable bool
	notify       *b8Notifier
	applies      map[uuid.UUID]int
	subxacts     int
	overflowed   bool
	finished     bool
	audit        *b8Audit
	rec          *httptest.ResponseRecorder
}

func (b *b8Run) run(t *testing.T, pool *pgxpool.Pool, group, actor uuid.UUID, ids []uuid.UUID) {
	t.Helper()
	b.audit, b.applies = &b8Audit{}, map[uuid.UUID]int{}
	s := &Service{DB: pool, Authz: b8AllowAll{}, Audit: b.audit}
	if b.notify != nil {
		s.Notify = b.notify
	}
	spec := s.batchAddMembersSpec(group, "b8")
	if !spec.Reapplicable {
		t.Fatal("batchAddMembersSpec is not Reapplicable")
	}
	spec.Reapplicable = b.reapplicable
	apply, finish := spec.Apply, spec.Finish
	last := ids[len(ids)-1]
	spec.Apply = func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *batchAddMemberParams) (*module.Change, error) {
		b.applies[id]++
		if id == last {
			var err error
			if b.subxacts, b.overflowed, err = b8Subxacts(ctx, tx); err != nil {
				return nil, err
			}
		}
		return apply(ctx, tx, id, p)
	}
	spec.Finish = func(ctx context.Context, tx pgx.Tx, ok []uuid.UUID, p *batchAddMemberParams) error {
		b.finished = true
		if err := finish(ctx, tx, ok, p); err != nil {
			return err
		}
		var err error
		b.subxacts, b.overflowed, err = b8Subxacts(ctx, tx)
		return err
	}
	rt := chi.NewRouter()
	rt.Post("/api/v1/groups/{group_id}/members:batchAdd", batch.Handler(spec))
	body, _ := json.Marshal(map[string]any{"ids": ids})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/groups/"+group.String()+"/members:batchAdd", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: actor}))
	b.rec = httptest.NewRecorder()
	rt.ServeHTTP(b.rec, req)
}

func (b *b8Run) totalApplies() (n int) {
	for _, c := range b.applies {
		n += c
	}
	return n
}

// b8Outcome is what a run leaves behind: the response (batch_id removed), the group's members, and the audit entries
// (committed business entries and denials), without the per-run batch ids.
func b8Outcome(t *testing.T, pool *pgxpool.Pool, group uuid.UUID, b *b8Run) string {
	t.Helper()
	var resp map[string]any
	if err := json.Unmarshal(b.rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body: %s", b.rec.Body.String())
	}
	delete(resp, "batch_id")
	delete(resp, "trace_id")
	delete(resp, "request_id")
	delete(resp, "instance")
	var members []string
	rows, err := pool.Query(context.Background(), `SELECT user_id::text FROM core.group_members WHERE group_id = $1 ORDER BY user_id`, group)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		members = append(members, m)
	}
	rows.Close()
	entries := func(es []module.AuditEntry) []string {
		out := make([]string, 0, len(es))
		for _, e := range es {
			out = append(out, fmt.Sprintf("%s|%s|%s|%v|%s|%v", e.Action, e.TargetType, e.TargetID, e.Changes["user_id"], e.Result, e.Changes["code"]))
		}
		return out
	}
	out, _ := json.Marshal(map[string]any{"status": b.rec.Code, "resp": resp, "members": members,
		"committed": entries(b.audit.committed), "denied": entries(b.audit.denied), "finished": b.finished})
	return string(out)
}

// B8: :batchAdd is Reapplicable (B7-L). A batch of MaxItems with several failures after successes in the first group
// savepoint (an existing member: the insert fails after a write; a disabled user; the actor itself, refused and
// audited as a denial; unknown ids) has exactly the response, rows, hooks and audit of one savepoint per object, and
// Apply runs once per object (all or nothing: nothing is applied again). Without failures, the batch keeps at most 64
// subtransactions where one savepoint per object overflows the cache, with the same memberships and audit.
func TestB8_BatchAddReapplicable(t *testing.T) {
	pool := b8Pool(t)
	ctx := context.Background()
	ids := make([]uuid.UUID, batch.MaxItems)
	for i := range ids {
		ids[i] = uuid.New()
	}
	slices.SortFunc(ids, func(x, y uuid.UUID) int { return bytes.Compare(x[:], y[:]) })
	// Position 7 fails, so the 48th released savepoint is position 48 and groups start at 49 with ceil(151/12) = 13
	// objects (49-61): 52, 55 and 58 fail in the first one.
	const existing, disabled, self, unknownA, unknownB = 52, 55, 58, 7, 150
	failing := map[int]string{existing: "already_exists", disabled: "not_found_reference", self: "self_action_forbidden",
		unknownA: "not_found_reference", unknownB: "not_found_reference"}
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	for i, id := range ids {
		if i == unknownA || i == unknownB {
			continue
		}
		status := "active"
		if i == disabled {
			status = "disabled"
		}
		if _, err := pool.Exec(ctx, `INSERT INTO core.users(id, email, name, status) VALUES($1,$2,'B8',$3)`,
			id, fmt.Sprintf("b8-%s-%d@test.local", tag, i), status); err != nil {
			t.Fatal(err)
		}
	}
	group := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.groups(id, name) VALUES($1, $2)`, group, "b8-"+tag); err != nil {
		t.Fatal(err)
	}
	// A binding makes the anti-escalation check run: adding oneself is refused (a denial).
	if _, err := pool.Exec(ctx, `INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id)
		SELECT gen_random_uuid(), 'group', $1, id FROM core.roles WHERE code <> 'super_admin' ORDER BY code LIMIT 1`, group); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.group_members(group_id, user_id, source) VALUES($1, $2, 'manual')`, group, ids[existing]); err != nil {
		t.Fatal(err)
	}
	// Six member managers: the summary notification of Finish goes to each of them (one write per notification).
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.b8_notes (user_id uuid NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	mmRole := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.roles(id, code, name) VALUES ($1, $2, 'b8 mm')`, mmRole, "b8mm_"+tag); err != nil {
		t.Fatal(err)
	}
	// A fresh test database has no permission catalog yet (it is synced at app start): add the row as rbac declares it.
	if _, err := pool.Exec(ctx, `INSERT INTO core.permissions(code, module, description)
		VALUES ('member:manage', 'rbac', '{"en": "Manage role bindings and members", "vi": "Quản lý phân quyền và thành viên"}')
		ON CONFLICT (code) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id, permission_code) VALUES ($1, 'member:manage')`, mmRole); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		if _, err := pool.Exec(ctx, `WITH u AS (INSERT INTO core.users(id, email, name, status) VALUES (gen_random_uuid(), $1, 'B8MM', 'active') RETURNING id)
			INSERT INTO core.role_bindings(subject_type, subject_id, role_id) SELECT 'user', id, $2 FROM u`,
			fmt.Sprintf("b8mm-%s-%d@test.local", tag, i), mmRole); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS public.b8_notes`)
		_, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id IN (SELECT subject_id FROM core.role_bindings WHERE role_id = $1)`, mmRole)
		_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE role_id = $1`, mmRole)
		_, _ = pool.Exec(ctx, `DELETE FROM core.roles WHERE id = $1`, mmRole)
		_, _ = pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id = $1`, group)
		_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id = $1`, group)
		_, _ = pool.Exec(ctx, `DELETE FROM core.groups WHERE id = $1`, group)
		_, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id = ANY($1)`, ids)
	})
	actor := ids[self]

	t.Run("failures_after_successes", func(t *testing.T) {
		per, grouped := &b8Run{}, &b8Run{reapplicable: true}
		per.run(t, pool, group, actor, ids)
		want := b8Outcome(t, pool, group, per)
		grouped.run(t, pool, group, actor, ids)
		got := b8Outcome(t, pool, group, grouped)
		if got != want {
			t.Fatalf("reapplicable outcome differs from one savepoint per object:\n got %s\nwant %s", got, want)
		}
		var body struct {
			Code   string `json:"code"`
			Errors []struct {
				ID   uuid.UUID `json:"id"`
				Code string    `json:"code"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(grouped.rec.Body.Bytes(), &body)
		if grouped.rec.Code != http.StatusUnprocessableEntity || len(body.Errors) != len(failing) || grouped.finished {
			t.Fatalf("all_or_nothing: %d %s", grouped.rec.Code, grouped.rec.Body.String())
		}
		for _, e := range body.Errors {
			i := slices.Index(ids, e.ID)
			if c, ok := failing[i]; !ok || c != e.Code {
				t.Errorf("error at %d: %s (want %q)", i, e.Code, c)
			}
		}
		if len(grouped.audit.committed) != 0 || len(grouped.audit.denied) != 1 || grouped.audit.denied[0].TargetID != actor ||
			grouped.audit.denied[0].Changes["code"] != "self_action_forbidden" {
			t.Fatalf("audit: committed %d, denied %+v", len(grouped.audit.committed), grouped.audit.denied)
		}
		for _, r := range []*b8Run{per, grouped} {
			if r.totalApplies() != len(ids) {
				t.Fatalf("reapplicable=%v: Apply ran %d times for %d objects", r.reapplicable, r.totalApplies(), len(ids))
			}
		}
		t.Logf("subtransactions at the last object: per object %d (overflowed %v), reapplicable %d (overflowed %v)",
			per.subxacts, per.overflowed, grouped.subxacts, grouped.overflowed)
		if grouped.overflowed || grouped.subxacts > 64 {
			t.Fatalf("subtransaction cache: %d ids, overflowed %v", grouped.subxacts, grouped.overflowed)
		}
	})

	t.Run("all_succeed", func(t *testing.T) {
		ok := make([]uuid.UUID, 0, len(ids))
		for i, id := range ids {
			if _, f := failing[i]; !f {
				ok = append(ok, id)
			}
		}
		reset := func() {
			if _, err := pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id = $1 AND user_id <> $2`, group, ids[existing]); err != nil {
				t.Fatal(err)
			}
		}
		per, grouped := &b8Run{notify: &b8Notifier{}}, &b8Run{reapplicable: true, notify: &b8Notifier{}}
		per.run(t, pool, group, actor, ok)
		want := b8Outcome(t, pool, group, per)
		reset()
		grouped.run(t, pool, group, actor, ok)
		got := b8Outcome(t, pool, group, grouped)
		t.Logf("subtransactions after Finish (%d notifications): per object %d (overflowed %v), reapplicable %d (overflowed %v)",
			grouped.notify.sent, per.subxacts, per.overflowed, grouped.subxacts, grouped.overflowed)
		if grouped.notify.sent < 6 || grouped.notify.sent != per.notify.sent {
			t.Fatalf("notifications: reapplicable %d, per object %d, want the same, at least 6", grouped.notify.sent, per.notify.sent)
		}
		if got != want {
			t.Fatalf("reapplicable outcome differs from one savepoint per object:\n got %s\nwant %s", got, want)
		}
		if grouped.rec.Code != http.StatusOK || len(grouped.audit.committed) != len(ok) || len(grouped.audit.denied) != 0 {
			t.Fatalf("all ok: %d, %d audit entries, %d denials", grouped.rec.Code, len(grouped.audit.committed), len(grouped.audit.denied))
		}
		if grouped.overflowed || grouped.subxacts > 64 {
			t.Fatalf("subtransaction cache: %d ids, overflowed %v", grouped.subxacts, grouped.overflowed)
		}
		if !per.overflowed {
			t.Logf("one savepoint per object did not overflow the cache (%d ids)", per.subxacts)
		}
	})
}

// b8Blocked waits (up to 3 s) until a backend of this database waits for a row lock, i.e. the request under test is
// blocked behind tx A. It returns false when nothing blocked (the code under test did not wait for A).
func b8Blocked(ctx context.Context, pool *pgxpool.Pool) bool {
	for range 60 {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&n); err == nil && n > 0 {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// b8User inserts an active user and removes it (and its memberships) at the end of the test.
func b8User(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users(id, email, name, status) VALUES($1, $2, 'B8', 'active')`,
		id, "b8u-"+id.String()[:12]+"@test.local"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.group_members WHERE user_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id = $1`, id)
	})
	return id
}

func b8Group(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.groups(id, name) VALUES($1, $2)`, id, "b8g-"+id.String()[:12]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM core.groups WHERE id = $1`, id)
	})
	return id
}

// b8DisableConcurrently runs send while tx A holds user u locked FOR UPDATE (as disableUserIn does) and has set it
// disabled; A commits once send is blocked (or after 3 s), and send's recorder is returned.
func b8DisableConcurrently(t *testing.T, pool *pgxpool.Pool, u uuid.UUID, send func() *httptest.ResponseRecorder) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	ctx := context.Background()
	txA, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	if _, err := txA.Exec(ctx, `SELECT status FROM core.users WHERE id = $1 FOR UPDATE`, u); err != nil {
		t.Fatal(err)
	}
	if _, err := txA.Exec(ctx, `UPDATE core.users SET status = 'disabled' WHERE id = $1`, u); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- send() }()
	blocked := b8Blocked(ctx, pool)
	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return <-done, blocked
}

func b8Members(t *testing.T, pool *pgxpool.Pool, group uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM core.group_members WHERE group_id = $1`, group).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// B8: a group deleted after the request started answers 404 from Lock, before any object: no row, no audit.
func TestB8_BatchAddVanishedGroup(t *testing.T) {
	pool := b8Pool(t)
	u := b8User(t, pool)
	gone := uuid.New() // as if deleted between loadGroup and the batch transaction
	b := &b8Run{reapplicable: true}
	b.run(t, pool, gone, uuid.New(), []uuid.UUID{u})
	if b.rec.Code != http.StatusNotFound || b.totalApplies() != 0 || len(b.audit.committed)+len(b.audit.denied) != 0 {
		t.Fatalf("vanished group: %d %s, %d applies, audit %d/%d", b.rec.Code, b.rec.Body.String(), b.totalApplies(),
			len(b.audit.committed), len(b.audit.denied))
	}
	if n := b8Members(t, pool, gone); n != 0 {
		t.Fatalf("rows written: %d", n)
	}
}

// B8: a disable that holds user u when :batchAdd starts makes the batch wait in Lock; after it commits, u is refused
// (not_found_reference: user disabled) and gets no membership.
func TestB8_BatchAddConcurrentDisable(t *testing.T) {
	pool := b8Pool(t)
	g, u, v, actor := b8Group(t, pool), b8User(t, pool), b8User(t, pool), b8User(t, pool)
	b := &b8Run{reapplicable: true}
	rec, blocked := b8DisableConcurrently(t, pool, u, func() *httptest.ResponseRecorder {
		b.run(t, pool, g, actor, []uuid.UUID{u, v})
		return b.rec
	})
	var body struct {
		Errors []struct {
			ID   uuid.UUID `json:"id"`
			Code string    `json:"code"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if !blocked || rec.Code != http.StatusUnprocessableEntity || len(body.Errors) != 1 || body.Errors[0].ID != u ||
		body.Errors[0].Code != "not_found_reference" {
		t.Fatalf("blocked %v: %d %s", blocked, rec.Code, rec.Body.String())
	}
	if n := b8Members(t, pool, g); n != 0 {
		t.Fatalf("memberships: %d, want 0", n)
	}
}

// B8: POST /groups/{id}/members checks the user in its insert transaction, after locking it: a concurrent disable
// either commits first (the user is refused) or waits; a disabled user never ends up a member.
func TestB8_AddGroupMemberConcurrentDisable(t *testing.T) {
	pool := b8Pool(t)
	g, u, actor := b8Group(t, pool), b8User(t, pool), b8User(t, pool)
	s := &Service{DB: pool, Authz: b8AllowAll{}, Audit: &b8Audit{}}
	rt := chi.NewRouter()
	rt.Post("/api/v1/groups/{group_id}/members", s.handleAddGroupMember)
	rec, blocked := b8DisableConcurrently(t, pool, u, func() *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"user_id": u})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/groups/"+g.String()+"/members", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: actor}))
		w := httptest.NewRecorder()
		rt.ServeHTTP(w, req)
		return w
	})
	if n := b8Members(t, pool, g); n != 0 || rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "not_found_reference") {
		t.Fatalf("blocked %v: %d %s, memberships %d", blocked, rec.Code, rec.Body.String(), n)
	}
	if !blocked {
		t.Fatal("the request did not wait for the concurrent disable")
	}
}

// B8: SendAllBestEffort keeps one savepoint while every send succeeds; a failing send (SQL error) drops only its own
// notification.
func TestB8_SendAllBestEffortIsolatesFailures(t *testing.T) {
	pool := b8Pool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.b8_notes (user_id uuid NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS public.b8_notes`) })
	users := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	ns := make([]module.Notification, len(users))
	for i, u := range users {
		ns[i] = module.Notification{UserID: u, Type: "t"}
	}
	for _, fail := range []uuid.UUID{uuid.Nil, users[2]} {
		if _, err := pool.Exec(ctx, `TRUNCATE public.b8_notes`); err != nil {
			t.Fatal(err)
		}
		var subx int
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			notifyutil.SendAllBestEffort(ctx, nil, &b8Notifier{fail: fail}, tx, ns)
			var err error
			subx, _, err = b8Subxacts(ctx, tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(DISTINCT user_id) FROM public.b8_notes WHERE user_id = ANY($1)`, users).Scan(&n); err != nil {
			t.Fatal(err)
		}
		want := len(users)
		if fail != uuid.Nil {
			want-- // the shared savepoint rolled back; the others were sent again, each under its own savepoint
		}
		if n != want || (fail == uuid.Nil && subx != 1) {
			t.Fatalf("fail %v: %d delivered (want %d), %d subtransactions", fail, n, want, subx)
		}
	}
}
