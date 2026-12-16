package iam_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/iam"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/migrations"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

type auditSpy struct {
	mu      sync.Mutex
	entries []module.AuditEntry
	denied  []module.AuditEntry // M1: RecordOutcome(denied) / RecordDenied, kept apart from entries
}

func (a *auditSpy) InTx(ctx context.Context, _ pgx.Tx, e module.AuditEntry) error {
	if id, ok := batch.ID(ctx); ok && e.BatchID == uuid.Nil { // J1: what the audit core reads from ctx
		e.BatchID = id
	}
	a.mu.Lock()
	a.entries = append(a.entries, e)
	a.mu.Unlock()
	return nil
}

func (a *auditSpy) count(action string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, e := range a.entries {
		if e.Action == action {
			n++
		}
	}
	return n
}

type fakeOwnership struct {
	mu    sync.Mutex
	owned map[uuid.UUID]int
}

func (o *fakeOwnership) Kind() string { return "resource" }
func (o *fakeOwnership) CountOwned(_ context.Context, userID uuid.UUID) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.owned[userID], nil
}
func (o *fakeOwnership) Transfer(_ context.Context, _ pgx.Tx, from, to uuid.UUID) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := o.owned[from]
	if n > 0 {
		o.owned[to] += n
		delete(o.owned, from)
	}
	return n, nil
}

type fakeScope struct {
	items map[uuid.UUID]module.ScopeInfo
}

func (s *fakeScope) Kind() string       { return "customer" }
func (s *fakeScope) Label() module.I18n { return module.I18n{"vi": "Khách hàng", "en": "Customer"} }
func (s *fakeScope) Get(_ context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	v, ok := s.items[id]
	if !ok {
		return nil, module.ErrNotFound
	}
	c := v
	return &c, nil
}
func (s *fakeScope) List(_ context.Context, _ string, _ int) ([]module.ScopeInfo, error) {
	return nil, nil
}
func (s *fakeScope) Condition(col string, ids []uuid.UUID, argStart int) (string, []any) {
	return fmt.Sprintf("%s = ANY($%d)", col, argStart), []any{ids}
}

type extModule struct {
	module.Base
	own   module.OwnershipProvider
	scope module.ScopeProvider
}

func (m extModule) Name() string { return "inventory" }
func (m extModule) Permissions() []module.Permission {
	return []module.Permission{
		{Code: "resource:read", Description: module.I18n{"vi": "Xem", "en": "Read"}, DefaultRoles: []string{rbac.RoleOwner, rbac.RoleEditor, rbac.RoleViewer}},
	}
}
func (m extModule) Extensions() module.Extensions {
	return module.Extensions{Ownership: []module.OwnershipProvider{m.own}, Scope: []module.ScopeProvider{m.scope}}
}

type testAuthOps struct {
	base     iam.AuthOps
	elevated bool
	sent     []string
	mu       sync.Mutex
}

func (a *testAuthOps) RequireElevated(_ context.Context) error {
	if !a.elevated {
		return apierr.New("reauthentication_required")
	}
	return nil
}
func (a *testAuthOps) IssueInvitation(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	tok := auth.RandomToken(32)
	_, _ = tx.Exec(ctx, `UPDATE core.invitations SET revoked_at=now() WHERE user_id=$1 AND used_at IS NULL AND revoked_at IS NULL`, userID)
	_, err := tx.Exec(ctx, `INSERT INTO core.invitations(user_id,token_hash,expires_at) VALUES($1,$2,$3)`, userID, auth.HashToken(tok), time.Now().Add(72*time.Hour))
	return tok, err
}
func (a *testAuthOps) SendLink(_ context.Context, to, tmpl, _, _ string) error {
	a.mu.Lock()
	a.sent = append(a.sent, tmpl+":"+to)
	a.mu.Unlock()
	return nil
}
func (a *testAuthOps) ResetMFA(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	_, _ = tx.Exec(ctx, `DELETE FROM core.mfa_factors WHERE user_id=$1`, userID)
	_, _ = tx.Exec(ctx, `DELETE FROM core.sessions WHERE user_id=$1`, userID)
	tok := auth.RandomToken(32)
	_, err := tx.Exec(ctx, `INSERT INTO core.password_resets(user_id,kind,token_hash,expires_at) VALUES($1,'reactivate',$2,$3)`, userID, auth.HashToken(tok), time.Now().Add(24*time.Hour))
	return tok, err
}
func (a *testAuthOps) IssuePasswordReset(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	tok := auth.RandomToken(32)
	_, err := tx.Exec(ctx, `INSERT INTO core.password_resets(user_id,kind,token_hash,expires_at) VALUES($1,'reset',$2,$3)`, userID, auth.HashToken(tok), time.Now().Add(30*time.Minute))
	return tok, err
}
func (a *testAuthOps) RevokeUserSessions(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (int64, error) {
	ct, err := tx.Exec(ctx, `DELETE FROM core.sessions WHERE user_id=$1`, userID)
	return ct.RowsAffected(), err
}
func (a *testAuthOps) VoidOneTimeTokens(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	for _, q := range []string{`UPDATE core.invitations SET revoked_at=now() WHERE user_id=$1 AND used_at IS NULL AND revoked_at IS NULL`,
		`DELETE FROM core.password_resets WHERE user_id=$1 AND used_at IS NULL`, `DELETE FROM core.email_changes WHERE user_id=$1 AND used_at IS NULL`} {
		if _, err := tx.Exec(ctx, q, userID); err != nil {
			return err
		}
	}
	return nil
}
func (a *testAuthOps) RevokeOwnerTokens(ctx context.Context, tx pgx.Tx, ownerType string, ownerID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE core.api_tokens SET revoked_at=now() WHERE owner_type=$1 AND owner_id=$2 AND revoked_at IS NULL`, ownerType, ownerID)
	return err
}
func (a *testAuthOps) IssueServiceAccountToken(ctx context.Context, tx pgx.Tx, p auth.IssueTokenParams) (string, *auth.APIToken, error) {
	raw := "wkt_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if p.Permissions == nil {
		p.Permissions = []string{}
	}
	if p.ExpiresAt.IsZero() {
		p.ExpiresAt = time.Now().AddDate(0, 0, 30)
		if p.NotAfter != nil && p.NotAfter.Before(p.ExpiresAt) {
			p.ExpiresAt = *p.NotAfter
		}
	}
	t := &auth.APIToken{OwnerType: auth.OwnerServiceAccount, OwnerID: p.OwnerID, Name: p.Name, Permissions: p.Permissions, ExpiresAt: p.ExpiresAt}
	err := tx.QueryRow(ctx, `INSERT INTO core.api_tokens(owner_type,owner_id,name,token_hash,permissions,expires_at) VALUES($1,$2,$3,$4,$5,$6) RETURNING id,created_at`,
		auth.OwnerServiceAccount, p.OwnerID, p.Name, auth.HashToken(raw), p.Permissions, p.ExpiresAt).Scan(&t.ID, &t.CreatedAt)
	return raw, t, err
}
func (a *testAuthOps) ListServiceAccountTokens(ctx context.Context, saID uuid.UUID) ([]auth.APIToken, error) {
	return a.base.ListServiceAccountTokens(ctx, saID)
}
func (a *testAuthOps) RevokeServiceAccountToken(ctx context.Context, tx pgx.Tx, saID, tokenID uuid.UUID) error {
	ct, err := tx.Exec(ctx, `UPDATE core.api_tokens SET revoked_at=now() WHERE id=$1 AND owner_type='service_account' AND owner_id=$2 AND revoked_at IS NULL`, tokenID, saID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return apierr.NotFound()
	}
	return nil
}

// ---- Unit Test ----

func TestIAM_ComponentWiring(t *testing.T) {
	rc := rbac.Component()
	ic := iam.Component()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(rc, ic)
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if ic.Service() == nil {
		t.Fatal("expected IAM service")
	}
}

// ---- Integration Test Harness ----

type iamEnv struct {
	pool    *pgxpool.Pool
	app     *webkit.App
	iamSvc  *iam.Service
	rbacSvc *rbac.Service
	audit   *auditSpy
	own     *fakeOwnership
	authOps *testAuthOps
	custA   uuid.UUID
	custB   uuid.UUID
}

func setupIAM(t *testing.T) *iamEnv {
	t.Helper()
	return setupIAMTraced(t, nil)
}

// setupIAMTraced is setupIAM with a pgx tracer on the pool (N6: round-trip counts).
func setupIAMTraced(t *testing.T, tracer pgx.QueryTracer) *iamEnv {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.ConnectWithOptions(ctx, dsn, db.Options{MaxConns: 5, Tracer: tracer})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	if _, err := sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	store, err := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	if err != nil {
		t.Fatalf("goose store: %v", err)
	}
	prov, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(store), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose provider: %v", err)
	}
	if _, err := prov.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	custA, custB := uuid.New(), uuid.New()
	own := &fakeOwnership{owned: map[uuid.UUID]int{}}
	sc := &fakeScope{items: map[uuid.UUID]module.ScopeInfo{
		custA: {ID: custA, Name: "Customer A"},
		custB: {ID: custB, Name: "Customer B"},
	}}
	spy := &auditSpy{}
	rc := rbac.Component()
	ic := iam.Component()
	aops := &testAuthOps{}
	ic.SetAuth(aops)

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).
		UseCore(rc, ic).
		Use(extModule{own: own, scope: sc}).
		SetDeps(func(d *module.Deps) {
			d.DB = pool
			d.Tx = db.Tx{Pool: pool}
			d.Audit = spy
		})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("Build: %v", err)
	}
	aops.base = &listOnlyAuth{db: pool}

	return &iamEnv{
		pool:    pool,
		app:     app,
		iamSvc:  ic.Service(),
		rbacSvc: rc.Service(),
		audit:   spy,
		own:     own,
		authOps: aops,
		custA:   custA,
		custB:   custB,
	}
}

type listOnlyAuth struct {
	iam.AuthOps
	db *pgxpool.Pool
}

func (l *listOnlyAuth) ListServiceAccountTokens(ctx context.Context, saID uuid.UUID) ([]auth.APIToken, error) {
	rows, err := l.db.Query(ctx, `SELECT id,owner_type,owner_id,name,permissions,expires_at,created_at FROM core.api_tokens WHERE owner_type='service_account' AND owner_id=$1 AND revoked_at IS NULL AND expires_at>now()`, saID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []auth.APIToken{}
	for rows.Next() {
		var t auth.APIToken
		if err := rows.Scan(&t.ID, &t.OwnerType, &t.OwnerID, &t.Name, &t.Permissions, &t.ExpiresAt, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (e *iamEnv) roleID(t *testing.T, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM core.roles WHERE code=$1`, code).Scan(&id); err != nil {
		t.Fatalf("roleID(%s): %v", code, err)
	}
	return id
}

func (e *iamEnv) createUser(t *testing.T, name string, super bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	email := fmt.Sprintf("iam-%s-%s@test.local", strings.ToLower(name), id.String()[:8])
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.users(id, email, name, status, is_super_admin) VALUES($1,$2,$3,'active',$4)`, id, email, name, super)
	if err != nil {
		t.Fatalf("createUser: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.service_accounts WHERE owner_user_id=$1`, id)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, id)
	})
	if super {
		e.bind(t, "user", id, e.roleID(t, rbac.RoleSuperAdmin), nil)
	}
	return id
}

func (e *iamEnv) bind(t *testing.T, subjType string, subjID, roleID uuid.UUID, sc *module.ScopeRef) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var sm, sk *string
	var sid *uuid.UUID
	if sc != nil {
		sm, sk, sid = &sc.Module, &sc.Kind, &sc.ID
	}
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id, scope_module, scope_kind, scope_id) VALUES($1,$2,$3,$4,$5,$6,$7)`,
		id, subjType, subjID, roleID, sm, sk, sid)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE id=$1`, id)
	})
	return id
}

func (e *iamEnv) doReq(t *testing.T, actor *module.Actor, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", bodyContentType(method))
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if actor != nil {
		req = req.WithContext(module.WithActor(req.Context(), *actor))
	}
	rec := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(rec, req)
	return rec
}

// ifm returns the current If-Match header of a versioned core row (spec 5.1).
func (e *iamEnv) ifm(t *testing.T, table string, id uuid.UUID) map[string]string {
	t.Helper()
	var v int64
	if err := e.pool.QueryRow(context.Background(), `SELECT version FROM core.`+table+` WHERE id=$1`, id).Scan(&v); err != nil {
		t.Fatalf("version of %s %s: %v", table, id, err)
	}
	return map[string]string{"If-Match": fmt.Sprintf(`"v%d"`, v)}
}

func TestIAM01_02_10_UsersInviteDirectoryAndReader(t *testing.T) {
	e := setupIAM(t)
	adminID := e.createUser(t, "Admin", true)
	normalID := e.createUser(t, "NormalUser", false)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	normal := &module.Actor{SubjectType: "user", ID: normalID}

	// Invite user (IAM-02)
	invEmail := fmt.Sprintf("alice-%s@test.local", uuid.NewString()[:8])
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/users", map[string]any{
		"email":  invEmail,
		"name":   "Alice Nguyen",
		"locale": "vi",
		"role_bindings": []map[string]any{
			{"role_id": e.roleID(t, rbac.RoleViewer)},
		},
	}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST /users: %d %s", rec.Code, rec.Body.String())
	}
	etag1 := rec.Header().Get("ETag")
	var u struct {
		ID     uuid.UUID `json:"id"`
		Status string    `json:"status"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &u)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, u.ID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, u.ID)
	})
	if u.Status != "invited" {
		t.Fatalf("status=%q want invited", u.Status)
	}

	// Duplicate email -> 409 already_exists
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users", map[string]any{"email": invEmail, "name": "Dup"}, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"already_exists"`) {
		t.Fatalf("duplicate invite: %d %s", rec.Code, rec.Body.String())
	}

	// Batch invite all-or-nothing rollback on 1 invalid email
	b1 := fmt.Sprintf("b1-%s@test.local", uuid.NewString()[:8])
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users:batchInvite", map[string]any{
		"items": []map[string]any{
			{"email": b1, "name": "B1"},
			{"email": "bad-email", "name": "Bad"},
		},
	}, nil)
	if rec.Code != 422 {
		t.Fatalf("batchInvite invalid: %d %s", rec.Code, rec.Body.String())
	}
	var exists bool
	_ = e.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM core.users WHERE email=$1)`, b1).Scan(&exists)
	if exists {
		t.Fatal("batchInvite should have rolled back valid item")
	}

	// PATCH user with ETag
	rec = e.doReq(t, admin, http.MethodPatch, "/api/v1/users/"+u.ID.String(), map[string]any{"name": "Alice Tran"}, map[string]string{"If-Match": etag1})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Alice Tran") {
		t.Fatalf("PATCH /users: %d %s", rec.Code, rec.Body.String())
	}

	// Resend & revoke invitation
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+u.ID.String()+":resendInvitation", nil, e.ifm(t, "users", u.ID))
	if rec.Code != 200 {
		t.Fatalf("resendInvitation: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+u.ID.String()+":revokeInvitation", nil, e.ifm(t, "users", u.ID))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"disabled"`) {
		t.Fatalf("revokeInvitation: %d %s", rec.Code, rec.Body.String())
	}

	// Directory search (IAM-10): < 3 chars rejected, >= 3 chars returns UserRef only
	rec = e.doReq(t, normal, http.MethodGet, "/api/v1/users?q=No", nil, nil)
	if rec.Code != 422 {
		t.Fatalf("directory < 3 chars: %d want 422", rec.Code)
	}
	rec = e.doReq(t, normal, http.MethodGet, "/api/v1/users?q=NormalUser", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "NormalUser") || strings.Contains(rec.Body.String(), "is_mfa_enrolled") {
		t.Fatalf("directory search: %d %s", rec.Code, rec.Body.String())
	}

	// module.UserReader (Get + GetMany)
	got, err := e.iamSvc.Get(context.Background(), normalID)
	if err != nil || got.Name != "NormalUser" {
		t.Fatalf("UserReader.Get: got=%+v err=%v", got, err)
	}
	if _, err := e.iamSvc.Get(context.Background(), uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("UserReader.Get missing: err=%v want ErrNotFound", err)
	}
	many, err := e.iamSvc.GetMany(context.Background(), []uuid.UUID{adminID, normalID})
	if err != nil || len(many) != 2 {
		t.Fatalf("UserReader.GetMany: len=%d err=%v", len(many), err)
	}
}

func TestIAM03_04_09_LockDisableTransferAndResetMFA(t *testing.T) {
	e := setupIAM(t)
	adminID := e.createUser(t, "Admin2", true)
	victimID := e.createUser(t, "Victim", false)
	receiverID := e.createUser(t, "Receiver", false)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}

	// Give victim a role binding, a group, a session, a service account, and module-owned resources.
	e.bind(t, "user", victimID, e.roleID(t, rbac.RoleEditor), nil)
	gid := uuid.New()
	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.groups(id, name) VALUES($1,$2)`, gid, "Grp-"+gid.String()[:8])
	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.group_members(group_id, user_id, source) VALUES($1,$2,'manual')`, gid, victimID)
	t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, gid) })

	saID := uuid.New()
	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.service_accounts(id, name, owner_user_id) VALUES($1,$2,$3)`, saID, "SA-"+saID.String()[:8], victimID)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.service_accounts WHERE id=$1`, saID)
	})

	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.sessions(id_hash, user_id, state, expires_at) VALUES($1,$2,'active',$3)`,
		auth.HashToken("sess-"+victimID.String()), victimID, time.Now().Add(time.Hour))
	e.own.owned[victimID] = 3

	// Self lock forbidden (IAM-09)
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+adminID.String()+":lock", map[string]any{"reason": "test"}, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"self_action_forbidden"`) {
		t.Fatalf("self lock: %d %s", rec.Code, rec.Body.String())
	}

	// Lock keeps bindings, revokes sessions
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victimID.String()+":lock", map[string]any{"reason": "suspect"}, e.ifm(t, "users", victimID))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"locked"`) {
		t.Fatalf("lock: %d %s", rec.Code, rec.Body.String())
	}
	var sessCnt, bindCnt int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.sessions WHERE user_id=$1`, victimID).Scan(&sessCnt)
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.role_bindings WHERE subject_id=$1`, victimID).Scan(&bindCnt)
	if sessCnt != 0 || bindCnt != 1 {
		t.Fatalf("after lock: sess=%d bind=%d want 0, 1", sessCnt, bindCnt)
	}

	// Unlock
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victimID.String()+":unlock", map[string]any{}, e.ifm(t, "users", victimID))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"active"`) {
		t.Fatalf("unlock: %d %s", rec.Code, rec.Body.String())
	}

	// GET ownerships (IAM-04)
	rec = e.doReq(t, admin, http.MethodGet, "/api/v1/users/"+victimID.String()+"/ownerships", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "service_account") || !strings.Contains(rec.Body.String(), `"resource"`) {
		t.Fatalf("ownerships: %d %s", rec.Code, rec.Body.String())
	}

	// Reset MFA requires elevation
	e.authOps.elevated = false
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victimID.String()+":resetMfa", map[string]any{"reason": "lost phone"}, e.ifm(t, "users", victimID))
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reauthentication_required"`) {
		t.Fatalf("resetMfa non-elevated: %d %s", rec.Code, rec.Body.String())
	}
	e.authOps.elevated = true
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victimID.String()+":resetMfa", map[string]any{"reason": "lost phone"}, e.ifm(t, "users", victimID))
	if rec.Code != 200 {
		t.Fatalf("resetMfa elevated: %d %s", rec.Code, rec.Body.String())
	}

	// Effective permissions (IAM-06)
	rec = e.doReq(t, admin, http.MethodGet, "/api/v1/users/"+victimID.String()+"/effective-permissions", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"direct"`) {
		t.Fatalf("effective-permissions: %d %s", rec.Code, rec.Body.String())
	}

	// Disable with ownership transfer (IAM-03, IAM-04)
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victimID.String()+":disable", map[string]any{
		"reason":              "offboarded",
		"transfer_to_user_id": receiverID,
	}, e.ifm(t, "users", victimID))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"disabled"`) {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body.String())
	}
	var newOwner uuid.UUID
	_ = e.pool.QueryRow(context.Background(), `SELECT owner_user_id FROM core.service_accounts WHERE id=$1`, saID).Scan(&newOwner)
	if newOwner != receiverID || e.own.owned[receiverID] != 3 || e.own.owned[victimID] != 0 {
		t.Fatalf("transfer failed: saOwner=%s moduleOwned=%v", newOwner, e.own.owned)
	}
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.role_bindings WHERE subject_id=$1`, victimID).Scan(&bindCnt)
	var memCnt int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.group_members WHERE user_id=$1`, victimID).Scan(&memCnt)
	if bindCnt != 0 || memCnt != 0 {
		t.Fatalf("disable did not strip access: bind=%d mem=%d", bindCnt, memCnt)
	}
	if e.audit.count("role_binding.deleted") == 0 || e.audit.count("group.member_removed") == 0 || e.audit.count("user.disabled") == 0 {
		t.Fatal("expected per-item audit entries on disable")
	}

	// Enable brings back user with zero permissions
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+victimID.String()+":enable", map[string]any{}, e.ifm(t, "users", victimID))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"active"`) {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body.String())
	}
}

func TestIAM07_GroupsAndIDPManaged(t *testing.T) {
	e := setupIAM(t)
	adminID := e.createUser(t, "GrpAdmin", true)
	memID := e.createUser(t, "GrpMem", false)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}

	// Create group
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/groups", map[string]any{"name": "DevOps-" + uuid.NewString()[:6], "description": "ops"}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST /groups: %d %s", rec.Code, rec.Body.String())
	}
	var g struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	etag1 := rec.Header().Get("ETag")
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, g.ID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, g.ID)
	})

	// Patch group with ETag
	rec = e.doReq(t, admin, http.MethodPatch, "/api/v1/groups/"+g.ID.String(), map[string]any{"description": "updated"}, map[string]string{"If-Match": etag1})
	if rec.Code != 200 {
		t.Fatalf("PATCH /groups: %d %s", rec.Code, rec.Body.String())
	}

	// Add manual member + list + delete
	exp := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/groups/"+g.ID.String()+"/members", map[string]any{"user_id": memID, "expires_at": exp}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST member: %d %s", rec.Code, rec.Body.String())
	}
	memberPath := "/api/v1/groups/" + g.ID.String() + "/members/" + memID.String()
	for _, tc := range []struct {
		name string
		body map[string]any
		want *time.Time
	}{
		{name: "omitted expiry", body: map[string]any{}, want: &exp},
		{name: "explicit null expiry", body: map[string]any{"expires_at": nil}},
	} {
		rec = e.doReq(t, admin, http.MethodPatch, memberPath, tc.body, e.ifm(t, "groups", g.ID))
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH member with %s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
		var got *time.Time
		if err := e.pool.QueryRow(context.Background(), `SELECT expires_at FROM core.group_members WHERE group_id=$1 AND user_id=$2`, g.ID, memID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if (tc.want == nil && got != nil) || (tc.want != nil && (got == nil || !got.Equal(*tc.want))) {
			t.Fatalf("PATCH member with %s: expiry = %v, want %v", tc.name, got, tc.want)
		}
	}
	rec = e.doReq(t, admin, http.MethodGet, "/api/v1/groups/"+g.ID.String()+"/members", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), memID.String()) {
		t.Fatalf("GET members: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, admin, http.MethodDelete, "/api/v1/groups/"+g.ID.String()+"/members/"+memID.String(), nil, e.ifm(t, "groups", g.ID))
	if rec.Code != 204 {
		t.Fatalf("DELETE manual member: %d %s", rec.Code, rec.Body.String())
	}

	// IdP-sourced member cannot be modified/deleted via REST -> 409 idp_managed
	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.group_members(group_id, user_id, source) VALUES($1,$2,'idp')`, g.ID, memID)
	rec = e.doReq(t, admin, http.MethodDelete, "/api/v1/groups/"+g.ID.String()+"/members/"+memID.String(), nil, e.ifm(t, "groups", g.ID))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"idp_managed"`) {
		t.Fatalf("DELETE idp member: %d %s", rec.Code, rec.Body.String())
	}

	// Group with binding cannot be deleted -> 409 in_use
	bid := e.bind(t, "group", g.ID, e.roleID(t, rbac.RoleViewer), nil)
	rec = e.doReq(t, admin, http.MethodDelete, "/api/v1/groups/"+g.ID.String(), nil, e.ifm(t, "groups", g.ID))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"in_use"`) {
		t.Fatalf("DELETE group in_use: %d %s", rec.Code, rec.Body.String())
	}
	_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE id=$1`, bid)
	rec = e.doReq(t, admin, http.MethodDelete, "/api/v1/groups/"+g.ID.String(), nil, e.ifm(t, "groups", g.ID))
	if rec.Code != 204 {
		t.Fatalf("DELETE group unused: %d %s", rec.Code, rec.Body.String())
	}
}

func TestIAM08_ServiceAccountsAntiEscalation(t *testing.T) {
	e := setupIAM(t)
	ownerA := e.createUser(t, "OwnerA", false)
	e.bind(t, "user", ownerA, e.roleID(t, rbac.RoleOwner), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA})
	actorA := &module.Actor{SubjectType: "user", ID: ownerA}

	// Create two service accounts
	rec := e.doReq(t, actorA, http.MethodPost, "/api/v1/service-accounts", map[string]any{
		"name": "sa-only-a-" + uuid.NewString()[:6], "owner_user_id": ownerA,
	}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST SA A: %d %s", rec.Code, rec.Body.String())
	}
	var saA struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &saA)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, saA.ID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.service_accounts WHERE id=$1`, saA.ID)
	})

	rec = e.doReq(t, actorA, http.MethodPost, "/api/v1/service-accounts", map[string]any{
		"name": "sa-ab-" + uuid.NewString()[:6], "owner_user_id": ownerA,
	}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST SA AB: %d %s", rec.Code, rec.Body.String())
	}
	var saAB struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &saAB)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, saAB.ID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.service_accounts WHERE id=$1`, saAB.ID)
	})

	// Bind saA to Customer A only; bind saAB to Customer A AND Customer B.
	e.bind(t, "service_account", saA.ID, e.roleID(t, rbac.RoleViewer), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA})
	e.bind(t, "service_account", saAB.ID, e.roleID(t, rbac.RoleViewer), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA})
	e.bind(t, "service_account", saAB.ID, e.roleID(t, rbac.RoleViewer), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custB})

	// List as Owner A: sees saA, does NOT see saAB (IAM-08)
	rec = e.doReq(t, actorA, http.MethodGet, "/api/v1/service-accounts", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), saA.ID.String()) || strings.Contains(rec.Body.String(), saAB.ID.String()) {
		t.Fatalf("GET /service-accounts anti-escalation: %d %s", rec.Code, rec.Body.String())
	}
	// RBAC-06/API-HIDDEN: the filtering happens in SQL and the unseen account is only counted
	var saList struct {
		HiddenCount int `json:"hidden_count"`
		Items       []struct {
			OwnerName string `json:"owner_name"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &saList)
	for _, it := range saList.Items {
		if it.OwnerName == "" {
			t.Errorf("service account without owner_name: %s", rec.Body.String())
		}
	}
	if saList.HiddenCount < 1 {
		t.Fatalf("API-HIDDEN hidden_count missing/zero: %s", rec.Body.String())
	}

	// Owner A cannot create token for saAB (has binding in Customer B) -> 403
	e.authOps.elevated = true
	rec = e.doReq(t, actorA, http.MethodPost, "/api/v1/service-accounts/"+saAB.ID.String()+"/tokens", map[string]any{
		"name": "bad", "permissions": []string{"resource:read"}, "expires_at": time.Now().Add(24 * time.Hour),
	}, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"member:manage"`) {
		t.Fatalf("token for saAB by Owner A: %d %s", rec.Code, rec.Body.String())
	}

	// Owner A cannot mint token with permission they don't hold (user:manage) -> 403 with required_permission
	rec = e.doReq(t, actorA, http.MethodPost, "/api/v1/service-accounts/"+saA.ID.String()+"/tokens", map[string]any{
		"name": "esc", "permissions": []string{"user:manage"}, "expires_at": time.Now().Add(24 * time.Hour),
	}, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"user:manage"`) {
		t.Fatalf("token permission escalation: %d %s", rec.Code, rec.Body.String())
	}

	// Owner A mints valid token for saA -> 201 with raw token
	rec = e.doReq(t, actorA, http.MethodPost, "/api/v1/service-accounts/"+saA.ID.String()+"/tokens", map[string]any{
		"name": "ci", "permissions": []string{"resource:read"}, "expires_at": time.Now().Add(24 * time.Hour),
	}, nil)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"token":"wkt_`) {
		t.Fatalf("POST SA token valid: %d %s", rec.Code, rec.Body.String())
	}
	var tokResp struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tokResp)

	// List tokens (no raw token value)
	rec = e.doReq(t, actorA, http.MethodGet, "/api/v1/service-accounts/"+saA.ID.String()+"/tokens", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), tokResp.ID.String()) || strings.Contains(rec.Body.String(), "wkt_") {
		t.Fatalf("GET SA tokens: %d %s", rec.Code, rec.Body.String())
	}

	// Disable SA revokes tokens and flips IsServiceAccountActive to false
	rec = e.doReq(t, actorA, http.MethodPost, "/api/v1/service-accounts/"+saA.ID.String()+":disable", map[string]any{"reason": "rotate"}, e.ifm(t, "service_accounts", saA.ID))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"disabled"`) {
		t.Fatalf("disable SA: %d %s", rec.Code, rec.Body.String())
	}
	active, err := e.iamSvc.IsServiceAccountActive(context.Background(), saA.ID)
	if err != nil || active {
		t.Fatalf("IsServiceAccountActive=%v err=%v want false", active, err)
	}
	rec = e.doReq(t, actorA, http.MethodGet, "/api/v1/service-accounts/"+saA.ID.String()+"/tokens", nil, nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), tokResp.ID.String()) {
		t.Fatalf("tokens should be revoked on SA disable: %d %s", rec.Code, rec.Body.String())
	}
}

// API-IFMATCH (spec 5.1, 6.2): every DELETE / custom method on a versioned object needs If-Match;
// missing -> 428 if_match_required, stale -> 412 etag_mismatch, and the object is untouched.
func TestAPI_IfMatchRequiredOnCustomMethodsAndDeletes(t *testing.T) {
	e := setupIAM(t)
	adminID := e.createUser(t, "AdminIM", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	userID := e.createUser(t, "TargetIM", false)
	gid := uuid.New()
	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.groups(id, name) VALUES($1,$2)`, gid, "GrpIM-"+gid.String()[:8])
	t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, gid) })
	saID := uuid.New()
	_, _ = e.pool.Exec(context.Background(), `INSERT INTO core.service_accounts(id, name, owner_user_id) VALUES($1,$2,$3)`, saID, "SAIM-"+saID.String()[:8], userID)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.service_accounts WHERE id=$1`, saID)
	})

	e.authOps.elevated = true
	cases := []struct {
		name, method, path, table string
		id                        uuid.UUID
		body                      any
	}{
		{"user lock", "POST", "/api/v1/users/" + userID.String() + ":lock", "users", userID, map[string]any{"reason": "x"}},
		{"user unlock", "POST", "/api/v1/users/" + userID.String() + ":unlock", "users", userID, map[string]any{}},
		{"user disable", "POST", "/api/v1/users/" + userID.String() + ":disable", "users", userID, map[string]any{"reason": "x"}},
		{"user enable", "POST", "/api/v1/users/" + userID.String() + ":enable", "users", userID, map[string]any{}},
		{"user resetMfa", "POST", "/api/v1/users/" + userID.String() + ":resetMfa", "users", userID, map[string]any{"reason": "x"}},
		{"user resendInvitation", "POST", "/api/v1/users/" + userID.String() + ":resendInvitation", "users", userID, map[string]any{}},
		{"user revokeInvitation", "POST", "/api/v1/users/" + userID.String() + ":revokeInvitation", "users", userID, map[string]any{}},
		{"sa disable", "POST", "/api/v1/service-accounts/" + saID.String() + ":disable", "service_accounts", saID, map[string]any{"reason": "x"}},
		{"sa enable", "POST", "/api/v1/service-accounts/" + saID.String() + ":enable", "service_accounts", saID, map[string]any{}},
		{"group delete", "DELETE", "/api/v1/groups/" + gid.String(), "groups", gid, nil},
		{"group member delete", "DELETE", "/api/v1/groups/" + gid.String() + "/members/" + userID.String(), "groups", gid, nil},
		{"group member patch", "PATCH", "/api/v1/groups/" + gid.String() + "/members/" + userID.String(), "groups", gid, map[string]any{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := e.doReq(t, admin, c.method, c.path, c.body, nil)
			if rec.Code != 428 || !strings.Contains(rec.Body.String(), `"if_match_required"`) {
				t.Fatalf("missing If-Match: %d %s", rec.Code, rec.Body.String())
			}
			rec = e.doReq(t, admin, c.method, c.path, c.body, map[string]string{"If-Match": `"v999999"`})
			if rec.Code != 412 || !strings.Contains(rec.Body.String(), `"etag_mismatch"`) {
				t.Fatalf("stale If-Match: %d %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "precondition_") {
				t.Fatalf("legacy precondition_* code leaked: %s", rec.Body.String())
			}
		})
	}
	// Unknown body field is 422 unknown_field, not 400.
	rec := e.doReq(t, admin, "PATCH", "/api/v1/users/"+userID.String(), map[string]any{"bogus": 1}, e.ifm(t, "users", userID))
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `"unknown_field"`) || !strings.Contains(rec.Body.String(), `"/bogus"`) {
		t.Fatalf("unknown field: %d %s", rec.Code, rec.Body.String())
	}
}

// API-KEYSET: users are paged by SQL keyset (no OFFSET): every user is seen exactly once, for several sort orders.
func TestAPI_KeysetUsersPaging(t *testing.T) {
	e := setupIAM(t)
	admin := e.createUser(t, "KsAdmin", true)
	actor := &module.Actor{SubjectType: "user", ID: admin}
	for i := 0; i < 5; i++ {
		e.createUser(t, fmt.Sprintf("Ks%d", i), false)
	}
	for _, order := range []string{"", "name", "-last_login_at,email", "-updated_at"} {
		seen := map[string]bool{}
		tok := ""
		for page := 0; page < 200; page++ {
			path := "/api/v1/users?page_size=2&order_by=" + order
			if tok != "" {
				path += "&page_token=" + tok
			}
			rec := e.doReq(t, actor, http.MethodGet, path, nil, nil)
			if rec.Code != 200 {
				t.Fatalf("order %q page %d: %d %s", order, page, rec.Code, rec.Body.String())
			}
			var out struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
				Next string `json:"next_page_token"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			for _, it := range out.Items {
				if seen[it.ID] {
					t.Fatalf("order %q: user %s returned twice", order, it.ID)
				}
				seen[it.ID] = true
			}
			if out.Next == "" {
				break
			}
			tok = out.Next
		}
		if len(seen) < 6 {
			t.Fatalf("order %q: only %d users seen", order, len(seen))
		}
	}
	// A token for one ordering is rejected under another (filter checksum).
	rec := e.doReq(t, actor, http.MethodGet, "/api/v1/users?page_size=1", nil, nil)
	var first struct {
		Next string `json:"next_page_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &first)
	rec = e.doReq(t, actor, http.MethodGet, "/api/v1/users?page_size=1&order_by=name&page_token="+first.Next, nil, nil)
	if rec.Code != 400 {
		t.Fatalf("token replay under another order: %d", rec.Code)
	}
}

// bodyContentType is the media type the spec requires for a request body: merge-patch for PATCH, JSON otherwise.
func bodyContentType(method string) string {
	if method == "PATCH" {
		return "application/merge-patch+json"
	}
	return "application/json"
}
