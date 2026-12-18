package iam_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// review2 B3: the EXT3 R2-S2 control relation (owner, creator, token minter) of a service account must survive audit
// retention. Control is established through the real API paths; the matching audit rows are put in a partition that
// is then detached and dropped, as retention does. The self-grant block must not change. Lifecycle: an owner transfer
// moves owner-control only (creator/minter stay), an SA the user never touched is not controlled.
func TestB3_SAControlSurvivesAuditRetention(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	mgrID := e.createUser(t, "B3Mgr", false)
	ownerID := e.createUser(t, "B3Owner", false)
	newOwnerID := e.createUser(t, "B3NewOwner", false)
	e.bind(t, "user", mgrID, e.customRole(t, "b3mgr", "member:manage", "resource:read"), nil)
	e.bind(t, "user", ownerID, e.customRole(t, "b3own", "member:manage", "resource:read"), nil)
	target := e.customRole(t, "b3target", "resource:read")
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	owner := &module.Actor{SubjectType: "user", ID: ownerID}
	e.authOps.elevated = true

	createSA := func(name string) uuid.UUID {
		t.Helper()
		rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/service-accounts", map[string]any{"name": name + "-" + uuid.NewString()[:6], "owner_user_id": ownerID}, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create SA: %d %s", rec.Code, rec.Body.String())
		}
		return uuid.MustParse(strings.Split(rec.Header().Get("Location"), "/service-accounts/")[1])
	}
	created := createSA("b3-created") // mgr is the creator
	minted := uuid.New()              // created by someone else, mgr mints a token
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.service_accounts(id, name, owner_user_id) VALUES($1,$2,$3)`, minted, "b3-minted-"+minted.String()[:6], ownerID); err != nil {
		t.Fatal(err)
	}
	rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/service-accounts/"+minted.String()+"/tokens", map[string]any{
		"name": "b3", "permissions": []string{"resource:read"}, "expires_at": time.Now().Add(24 * time.Hour),
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint token: %d %s", rec.Code, rec.Body.String())
	}
	untouched := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.service_accounts(id, name, owner_user_id) VALUES($1,$2,$3)`, untouched, "b3-untouched-"+untouched.String()[:6], ownerID); err != nil {
		t.Fatal(err)
	}

	bind := func(actor *module.Actor, sa uuid.UUID) (int, string) {
		t.Helper()
		rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings", map[string]any{"subject_type": "service_account", "subject_id": sa, "role_id": target}, nil)
		return rec.Code, rec.Body.String()
	}
	wantBlocked := func(what string, actor *module.Actor, sa uuid.UUID) {
		t.Helper()
		if code, body := bind(actor, sa); code != http.StatusConflict || !strings.Contains(body, "self_action_forbidden") {
			t.Fatalf("%s: want 409 self_action_forbidden, got %d %s", what, code, body)
		}
	}

	// The audit trail of both actions, in a partition of its own (the test env audits through a spy).
	if _, err := e.pool.Exec(ctx, `CREATE TABLE core.audit_events_b3_2001_01 PARTITION OF core.audit_events
		FOR VALUES FROM ('2001-01-01') TO ('2001-02-01')`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DROP TABLE IF EXISTS core.audit_events_b3_2001_01`) })
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.audit_events(id, occurred_at, actor_type, actor_id, action, target_type, target_id, changes) VALUES
		($1, '2001-01-15', 'user', $3, 'service_account.created', 'service_account', $4, '{}'),
		($2, '2001-01-15', 'user', $3, 'service_account.token_created', 'api_token', $2, jsonb_build_object('service_account_id', $5::text))`,
		uuid.New(), uuid.New(), mgrID, created, minted); err != nil {
		t.Fatal(err)
	}
	wantBlocked("creator, audit present", mgr, created)
	wantBlocked("token minter, audit present", mgr, minted)

	// Retention: the partition goes.
	for _, s := range []string{`ALTER TABLE core.audit_events DETACH PARTITION core.audit_events_b3_2001_01`, `DROP TABLE core.audit_events_b3_2001_01`} {
		if _, err := e.pool.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	wantBlocked("creator, audit gone", mgr, created)
	wantBlocked("token minter, audit gone", mgr, minted)
	wantBlocked("owner", owner, untouched)

	// Owner transfer: the old owner (neither creator nor minter) loses control, the creator keeps it, the new owner gains it.
	rec = e.doReq(t, mgr, http.MethodPatch, "/api/v1/service-accounts/"+created.String(), map[string]any{"owner_user_id": newOwnerID}, e.ifm(t, "service_accounts", created))
	if rec.Code != http.StatusOK {
		t.Fatalf("owner transfer: %d %s", rec.Code, rec.Body.String())
	}
	wantBlocked("creator after owner transfer", mgr, created)
	if code, body := bind(owner, created); code != http.StatusCreated {
		t.Fatalf("former owner should not control: %d %s", code, body)
	}
	// No control gained over an SA the user never created nor minted for.
	if code, body := bind(mgr, untouched); code != http.StatusCreated {
		t.Fatalf("untouched SA: %d %s", code, body)
	}

	// SA delete takes the relation with it.
	if _, err := e.pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id = ANY($1)`, []uuid.UUID{created, minted, untouched}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM core.service_accounts WHERE id = ANY($1)`, []uuid.UUID{created, minted, untouched}); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM core.service_account_controllers WHERE service_account_id = ANY($1)`, []uuid.UUID{created, minted, untouched}).Scan(&left); err != nil || left != 0 {
		t.Fatalf("relation rows after SA delete: %d %v", left, err)
	}
}
