package audit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// perActorAuthz grants permissions per actor id, system-wide only.
type perActorAuthz map[uuid.UUID]map[string]bool

func (a perActorAuthz) Check(ctx context.Context, perm string, _ *module.ScopeRef) error {
	if act, ok := module.ActorFrom(ctx); ok && a[act.ID][perm] {
		return nil
	}
	return &module.PermissionError{Permission: perm}
}
func (a perActorAuthz) ScopeFilter(ctx context.Context, perm, _ string) (module.ScopeSet, error) {
	if a.Check(ctx, perm, nil) == nil {
		return module.ScopeSet{All: true}, nil
	}
	return module.ScopeSet{}, nil
}

// SECREV M4: group and role history need audit:read or the managing permission; the managing permission alone
// sees the changes but not IP, user agent, name or email.
func TestSECREV_M4_HistoryAccessAndMasking(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	auditor, groupMgr, roleMgr, nobody := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	authz := perActorAuthz{auditor: {"audit:read": true}, groupMgr: {"group:manage": true}, roleMgr: {"role:manage": true}}
	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).SetDeps(func(d *module.Deps) { d.DB, d.Tx, d.Authz = pool, db.Tx{Pool: pool}, authz })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	gid, rid := uuid.New(), uuid.New()
	actx := audit.WithActorInfo(audit.WithUserAgent(module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.1.2.3"}), "Browser/9"), "Admin Name", "admin@secret.example")
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := mod.Service().InTx(actx, tx, module.AuditEntry{Action: "group.updated", TargetType: "group", TargetID: gid}); err != nil {
			return err
		}
		return mod.Service().InTx(actx, tx, module.AuditEntry{Action: "role.updated", TargetType: "role", TargetID: rid})
	})
	get := func(who uuid.UUID, path string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: who}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	gp, rp := "/api/v1/groups/"+gid.String()+"/history", "/api/v1/roles/"+rid.String()+"/history"

	for _, p := range []string{gp, rp} {
		if code, _ := get(nobody, p); code != http.StatusForbidden {
			t.Errorf("%s as a user with no permission: %d want 403", p, code)
		}
	}
	if code, _ := get(roleMgr, gp); code != http.StatusForbidden {
		t.Errorf("role:manage must not read group history: %d", code)
	}
	if code, _ := get(groupMgr, rp); code != http.StatusForbidden {
		t.Errorf("group:manage must not read role history: %d", code)
	}
	// audit:read: full record
	code, body := get(auditor, gp)
	if code != 200 || !strings.Contains(body, "admin@secret.example") || !strings.Contains(body, "10.1.2.3") {
		t.Fatalf("audit:read must see PII: %d %s", code, body)
	}
	// managing permission: changes yes, PII no
	for who, p := range map[uuid.UUID]string{groupMgr: gp, roleMgr: rp} {
		code, body := get(who, p)
		var lr audit.ListResult
		_ = json.Unmarshal([]byte(body), &lr)
		if code != 200 || len(lr.Items) != 1 {
			t.Fatalf("%s manager: %d %s", p, code, body)
		}
		for _, leak := range []string{"admin@secret.example", "Admin Name", "10.1.2.3", "Browser/9"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s: %q leaked to a non-auditor: %s", p, leak, body)
			}
		}
	}
}

// SECREV M5: event_hash is an HMAC over every column, bound to the chain head. Rewriting a row (even recomputing the
// unkeyed SHA-256 an attacker without the key could produce) or deleting the tail is detected.
func TestSECREV_M5_KeyedChainCoversAllColumnsAndHead(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz = pool, db.Tx{Pool: pool}, perActorAuthz{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := mod.Service()
	uid := uuid.New()
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid, IP: "10.0.0.1", RequestID: "req-m5"})
	scope := &module.ScopeRef{Module: "inv", Kind: "customer", ID: uuid.New()}
	for i := 0; i < 3; i++ {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(actx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uid, Scope: scope, Reason: "because", Changes: map[string]any{"i": i}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	vr, err := svc.VerifyChain(ctx)
	if err != nil || !vr.Valid || vr.Checked != 3 || vr.HeadSeq != 3 || vr.HeadHash == "" {
		t.Fatalf("baseline: %+v %v", vr, err)
	}
	// Superuser-style rewrite (replica role skips the append-only trigger, as an attacker with write access would).
	rewrite := func(sql string, args ...any) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Skipf("cannot bypass the trigger here: %v", err)
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Columns the old unkeyed hash did not cover: reason, request_id, scope, module.
	for _, col := range []string{`reason = 'x'`, `request_id = 'x'`, `scope_kind = 'x'`, `module = 'x'`, `batch_id = gen_random_uuid()`} {
		rewrite(`UPDATE core.audit_events SET ` + col + ` WHERE seq = 2`)
		vr, _ = svc.VerifyChain(ctx)
		if vr.Valid {
			t.Fatalf("rewrite of %s went undetected", col)
		}
		rewrite(`UPDATE core.audit_events SET reason='because', request_id='req-m5', scope_kind=$1, module=$2, batch_id=NULL WHERE seq = 2`, scope.Kind, "user")
	}
	if vr, _ = svc.VerifyChain(ctx); !vr.Valid {
		t.Fatalf("restoring the row must restore validity: %+v", vr)
	}
	// Forged row with the legacy unkeyed hash (what an attacker without the key can compute).
	var prev, piiD []byte
	_ = pool.QueryRow(ctx, `SELECT event_hash FROM core.audit_events WHERE seq=2`).Scan(&prev)
	_ = pool.QueryRow(ctx, `SELECT pii_digest FROM core.audit_events WHERE seq=3`).Scan(&piiD)
	forged := audit.ComputeEventHash(prev, 3, vrTime(t, pool), "user", &uid, "user.update", "user", &uid, "success", []byte(`{"i":99}`), piiD)
	rewrite(`UPDATE core.audit_events SET changes='{"i":99}', event_hash=$1 WHERE seq=3`, forged)
	if vr, _ = svc.VerifyChain(ctx); vr.Valid {
		t.Fatal("legacy SHA-256 forgery accepted after the HMAC epoch")
	}
	// Tail deletion: rows shorter than the head.
	rewrite(`DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=3); DELETE FROM core.audit_events WHERE seq=3`)
	vr, _ = svc.VerifyChain(ctx)
	found := false
	for _, m := range vr.Mismatches {
		found = found || m.Reason == "chain_head_mismatch"
	}
	if vr.Valid || !found {
		t.Fatalf("deleted tail must trip the chain head check: %+v", vr)
	}
}

func vrTime(t *testing.T, pool interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (ts time.Time) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT occurred_at FROM core.audit_events WHERE seq=3`).Scan(&ts); err != nil {
		t.Fatal(err)
	}
	return ts
}
