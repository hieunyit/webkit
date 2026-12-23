package auth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Review of human_tx (6731ddc, c4076cc): denied callers leave no proof rows, the cleanup drains every expired proof,
// the SQL locks block a revocation but not an FK insert or a session touch, REPEATABLE READ is refused, a database
// denial is ErrPermissionDenied, and grant/deny are audited after the request.

const htxPlugin = "zzhtx"

type htxAuthz struct{ allow bool }

func (a htxAuthz) Check(_ context.Context, perm string, _ *module.ScopeRef) error {
	if a.allow {
		return nil
	}
	return &module.PermissionError{Permission: perm}
}
func (htxAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

type htxAudit struct {
	mu      sync.Mutex
	entries []module.AuditEntry
}

func (a *htxAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

func (a *htxAudit) RecordOutcome(_ context.Context, result string, e module.AuditEntry) error {
	e.Result = result
	return a.InTx(context.Background(), nil, e)
}

func (a *htxAudit) actions() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]string{}
	for _, e := range a.entries {
		out[e.Action] = e.Result
	}
	return out
}

type htxEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	plugin  *pgx.Conn
	s       *Service
	audit   *htxAudit
	user    uuid.UUID
	role    uuid.UUID
	hash    []byte
	perm    string
	elevate *time.Time
}

func newHTXEnv(t *testing.T) *htxEnv {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 8)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	_ = sdb.Close()
	e := &htxEnv{t: t, pool: pool, audit: &htxAudit{}, perm: htxPlugin + "_item:write"}
	pw := "htx-review-plugin-password-0123456789"
	clean := func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM core.human_tx_proofs WHERE plugin_id = '` + htxPlugin + `'`,
			`DELETE FROM core.role_bindings WHERE role_id IN (SELECT id FROM core.roles WHERE code = 'zzhtx_role')`,
			`DELETE FROM core.roles WHERE code = 'zzhtx_role'`, `DELETE FROM core.permissions WHERE module = '` + htxPlugin + `'`,
			`DELETE FROM core.plugin_grants WHERE plugin_id = '` + htxPlugin + `'`, `DELETE FROM core.plugins WHERE id = '` + htxPlugin + `'`,
			`DROP SCHEMA IF EXISTS ` + htxPlugin + ` CASCADE`, `DROP SCHEMA IF EXISTS ` + htxPlugin + `_api CASCADE`} {
			_, _ = pool.Exec(c, q)
		}
		var exists bool
		_ = pool.QueryRow(c, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, pluginiso.RoleName(htxPlugin)).Scan(&exists)
		if exists {
			_, _ = pool.Exec(c, `DROP OWNED BY `+pluginiso.RoleName(htxPlugin))
			_, _ = pool.Exec(c, `DROP ROLE `+pluginiso.RoleName(htxPlugin))
		}
	}
	clean()
	t.Cleanup(clean)
	m := &module.PluginManifest{ID: htxPlugin, Capabilities: module.Capabilities{HumanTx: true}}
	if err := pluginiso.Provision(ctx, pool, pluginiso.GrantsFor(m, nil, 2), pw); err != nil {
		t.Fatal(err)
	}
	approval, _ := json.Marshal(map[string]any{"human_tx": true})
	e.exec(`INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash, approved_capabilities)
		VALUES ($1, true, 'active', '1.0.0', 'x', $2)`, htxPlugin, approval)
	if err := pluginiso.ApplyCoreAPI(ctx, pool, ""); err != nil {
		t.Fatal(err)
	}
	e.user = uuid.New()
	e.exec(`INSERT INTO core.users (id, email, name, status) VALUES ($1, $2, 'T', 'active')`, e.user, e.user.String()+"@example.com")
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id = $1`, e.user) })
	e.exec(`INSERT INTO core.permissions (code, module) VALUES ($1, $2)`, e.perm, htxPlugin)
	if err := pool.QueryRow(ctx, `INSERT INTO core.roles (code, name) VALUES ('zzhtx_role', 'zzhtx role') RETURNING id`).Scan(&e.role); err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO core.role_permissions (role_id, permission_code) VALUES ($1, $2)`, e.role, e.perm)
	e.hash = make([]byte, 32)
	_, _ = rand.Read(e.hash)
	e.exec(`INSERT INTO core.sessions (id_hash, user_id, state, expires_at) VALUES ($1, $2, 'active', now() + interval '1 hour')`, e.hash, e.user)
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.User, cfg.Password = pluginiso.RoleName(htxPlugin), pw
	if e.plugin, err = pgx.ConnectConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.plugin.Close(context.Background()) })
	e.s = &Service{DB: pool, Audit: e.audit, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: module.ClockFunc(time.Now),
		Cfg: Config{IdleTimeout: 30 * time.Minute}}
	return e
}

func (e *htxEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

func (e *htxEnv) grant() {
	e.exec(`INSERT INTO core.role_bindings (subject_type, subject_id, role_id) VALUES ('user', $1, $2)`, e.user, e.role)
}

func (e *htxEnv) ctx() context.Context {
	ctx := actorctx.With(context.Background(), module.Actor{SubjectType: "user", ID: e.user, SessionID: uuidFromHash(e.hash)})
	ctx = context.WithValue(ctx, sessionKey, &Session{IDHash: e.hash, UserID: e.user, State: StateActive, ElevatedUntil: e.elevate})
	ctx = context.WithValue(ctx, requestKey, requestInfo{method: "POST", path: "/plugins/zzhtx/items", human: &humanAuditLog{}, ctx: ctx})
	return module.WithPluginRequest(actorctx.WithPlugin(ctx, htxPlugin), htxPlugin)
}

// require runs RequireInTx in a plugin transaction at isolation iso, then rolls it back or commits it.
func (e *htxEnv) require(ctx context.Context, authz module.Authz, iso pgx.TxIsoLevel, commit bool) (module.HumanRef, error) {
	e.t.Helper()
	tx, err := e.plugin.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
	if err != nil {
		e.t.Fatal(err)
	}
	ref, err := e.s.HumanForPlugin(htxPlugin, authz).RequireInTx(ctx, tx, module.HumanIntent{Permission: e.perm})
	if commit && err == nil {
		if cerr := tx.Commit(ctx); cerr != nil {
			e.t.Fatal(cerr)
		}
	} else {
		_ = tx.Rollback(ctx)
	}
	return ref, err
}

func (e *htxEnv) proofs() int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*)::int FROM core.human_tx_proofs WHERE plugin_id = $1`, htxPlugin).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// Finding 1: a caller without the permission (rejected in Go) or one the database rejects leaves no proof row.
func TestHumanTxReview_DeniedCallsLeaveNoProofs(t *testing.T) {
	e := newHTXEnv(t)
	for i := 0; i < 20; i++ {
		if _, err := e.require(e.ctx(), htxAuthz{allow: false}, pgx.ReadCommitted, false); !errors.Is(err, module.ErrPermissionDenied) {
			t.Fatalf("Go-denied call %d: %v", i, err)
		}
		// the host check passes, the database finds no binding: denied there, and the proof is removed
		if _, err := e.require(e.ctx(), htxAuthz{allow: true}, pgx.ReadCommitted, false); !errors.Is(err, module.ErrPermissionDenied) {
			t.Fatalf("DB-denied call %d: %v", i, err)
		}
	}
	if n := e.proofs(); n != 0 {
		t.Fatalf("denied calls left %d proof rows, want 0", n)
	}
	e.grant()
	ctx := e.ctx()
	ref, err := e.require(ctx, htxAuthz{allow: true}, pgx.ReadCommitted, true)
	if err != nil || ref.UserID != e.user {
		t.Fatalf("granted call: %+v %v", ref, err)
	}
	if n := e.proofs(); n != 0 {
		t.Fatalf("a consumed proof remained: %d", n)
	}
}

// Finding 1: the cleanup removes every expired proof in one run, in bounded batches.
func TestHumanTxReview_CleanupDrainsAllExpired(t *testing.T) {
	e := newHTXEnv(t)
	e.exec(`INSERT INTO core.human_tx_proofs (id, plugin_id, transaction_id, user_id, session_id_hash, permission, require_elevated, expires_at)
		SELECT gen_random_uuid(), $1, g, $2, $3, $4, false, clock_timestamp() - interval '1 minute' FROM generate_series(1, 2500) g`,
		htxPlugin, e.user, e.hash, e.perm)
	e.exec(`INSERT INTO core.human_tx_proofs (id, plugin_id, transaction_id, user_id, session_id_hash, permission, require_elevated, expires_at)
		VALUES (gen_random_uuid(), $1, 1, $2, $3, $4, false, clock_timestamp() + interval '1 hour')`, htxPlugin, e.user, e.hash, e.perm)
	n, err := e.s.CleanupHumanProofs(context.Background())
	if err != nil || n < 2500 {
		t.Fatalf("cleanup removed %d (%v), want at least 2500", n, err)
	}
	if left := e.proofs(); left != 1 {
		t.Fatalf("%d proofs left, want only the live one", left)
	}
}

func lockTimeout(t *testing.T, c *pgxpool.Conn, f func(tx pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '200ms'`); err != nil {
		t.Fatal(err)
	}
	return f(tx)
}

func isLockTimeout(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "55P03"
}

// Finding 2: while the plugin transaction holds the authorization, a session revocation and a user status change
// wait (lock_timeout fires), while an FK insert referencing the user and a session touch do not.
func TestHumanTxReview_LocksBlockRevocationOnly(t *testing.T) {
	e := newHTXEnv(t)
	e.grant()
	ctx := e.ctx()
	tx, err := e.plugin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := e.s.HumanForPlugin(htxPlugin, htxAuthz{allow: true}).RequireInTx(ctx, tx, module.HumanIntent{Permission: e.perm}); err != nil {
		t.Fatal(err)
	}
	c, err := e.pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	bg := context.Background()
	other := make([]byte, 32)
	_, _ = rand.Read(other)
	if err := lockTimeout(t, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `INSERT INTO core.sessions (id_hash, user_id, state, expires_at) VALUES ($1, $2, 'active', now() + interval '1 hour')`, other, e.user)
		return err
	}); err != nil {
		t.Fatalf("FK insert referencing the user was blocked: %v", err)
	}
	if err := lockTimeout(t, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `UPDATE core.sessions SET last_seen_at = now() WHERE id_hash = $1`, e.hash)
		return err
	}); err != nil {
		t.Fatalf("session touch was blocked: %v", err)
	}
	if err := lockTimeout(t, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `DELETE FROM core.sessions WHERE id_hash = $1`, e.hash)
		return err
	}); !isLockTimeout(err) {
		t.Fatalf("session revocation did not wait: %v", err)
	}
	if err := lockTimeout(t, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `UPDATE core.users SET status = 'disabled' WHERE id = $1`, e.user)
		return err
	}); !isLockTimeout(err) {
		t.Fatalf("user deactivation did not wait: %v", err)
	}
	if err := lockTimeout(t, c, func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `DELETE FROM core.role_bindings WHERE subject_id = $1`, e.user)
		return err
	}); !isLockTimeout(err) {
		t.Fatalf("role binding revocation did not wait: %v", err)
	}
}

// Finding 2: a revocation committed before the check denies it.
func TestHumanTxReview_RevokedSessionDenied(t *testing.T) {
	e := newHTXEnv(t)
	e.grant()
	e.exec(`DELETE FROM core.sessions WHERE id_hash = $1`, e.hash)
	if _, err := e.require(e.ctx(), htxAuthz{allow: true}, pgx.ReadCommitted, false); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("revoked session: %v", err)
	}
	if n := e.proofs(); n != 0 {
		t.Fatalf("denied call left %d proofs", n)
	}
}

// Finding 3: REPEATABLE READ / SERIALIZABLE are refused before any proof is written, with a clear error.
func TestHumanTxReview_SnapshotIsolationRefused(t *testing.T) {
	e := newHTXEnv(t)
	e.grant()
	for _, iso := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		_, err := e.require(e.ctx(), htxAuthz{allow: true}, iso, false)
		if !errors.Is(err, ErrHumanTxIsolation) {
			t.Fatalf("%s: %v, want ErrHumanTxIsolation", iso, err)
		}
	}
	if n := e.proofs(); n != 0 {
		t.Fatalf("refused calls left %d proofs", n)
	}
}

// Finding 4: a database denial (42501) is module.ErrPermissionDenied, not a raw *pgconn.PgError.
func TestHumanTxReview_DBDenialIsPermissionDenied(t *testing.T) {
	e := newHTXEnv(t)
	_, err := e.require(e.ctx(), htxAuthz{allow: true}, pgx.ReadCommitted, false)
	var pe *pgconn.PgError
	if !errors.Is(err, module.ErrPermissionDenied) || errors.As(err, &pe) {
		t.Fatalf("got %T %v, want module.ErrPermissionDenied without the PgError", err, err)
	}
}

// Finding 5: grant and denial are audited once the request is over (never inside the plugin transaction).
func TestHumanTxReview_Audited(t *testing.T) {
	e := newHTXEnv(t)
	ctx := e.ctx()
	if _, err := e.require(ctx, htxAuthz{allow: false}, pgx.ReadCommitted, false); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatal(err)
	}
	if got := e.audit.actions(); len(got) != 0 {
		t.Fatalf("audit written during the request: %v", got)
	}
	e.s.flushHumanAudit(ctx)
	if got := e.audit.actions(); got[AuditHumanTxDenied] != "denied" {
		t.Fatalf("denial not audited: %v", got)
	}
	e.grant()
	ctx = e.ctx()
	if _, err := e.require(ctx, htxAuthz{allow: true}, pgx.ReadCommitted, true); err != nil {
		t.Fatal(err)
	}
	e.s.flushHumanAudit(ctx)
	if got := e.audit.actions(); got[AuditHumanTxAuthorized] != "success" {
		t.Fatalf("grant not audited: %v", got)
	}
	for _, en := range e.audit.entries {
		if en.Changes["permission"] != e.perm || en.Changes["plugin"] != htxPlugin {
			t.Fatalf("audit changes %v", en.Changes)
		}
	}
}
