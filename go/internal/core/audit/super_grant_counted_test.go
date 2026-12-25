package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// COMPLIANCE v5 gap #2 (SEC-27): indirect super admin grants count as rbac.super_admin_granted. The writers set
// changes.grants_super_admin (group.member_added from the admin API, :batchAdd and the IdP sync; user.invited;
// auth.admin_created from the CLI); the key survives the core allowlist, and entries without it are not counted.
func TestN_2_IndirectSuperAdminGrantsCounted(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	svc := newSvc(t, pool)
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	label := metrics.SecurityEvents.WithLabelValues("rbac.super_admin_granted")
	for _, c := range []struct {
		e    module.AuditEntry
		want float64
	}{
		{module.AuditEntry{Action: "group.member_added", Changes: map[string]any{"user_id": uuid.New(), "grants_super_admin": true}}, 1},
		{module.AuditEntry{Action: "group.member_added", Changes: map[string]any{"user_id": uuid.New(), "source": "idp", "grants_super_admin": true}}, 1},
		{module.AuditEntry{Action: "user.invited", Changes: map[string]any{"locale": "vi", "grants_super_admin": true}}, 1},
		{module.AuditEntry{Action: "auth.admin_created", Changes: map[string]any{"via": "cli", "super_admin": true, "grants_super_admin": true}}, 1},
		{module.AuditEntry{Action: "group.member_added", Changes: map[string]any{"user_id": uuid.New()}}, 0},
		{module.AuditEntry{Action: "user.invited", Changes: map[string]any{"locale": "vi"}}, 0},
		{module.AuditEntry{Action: "group.member_added", Changes: map[string]any{"grants_super_admin": "yes"}}, 0}, // not a bool
	} {
		before := counterValue(label)
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return svc.InTx(ctx, tx, c.e) }); err != nil {
			t.Fatal(err)
		}
		if d := counterValue(label) - before; d != c.want {
			t.Errorf("%s %v: counted %v want %v", c.e.Action, c.e.Changes, d, c.want)
		}
	}
	// the flag is kept in the stored row (allowlist), so the grant is visible in the audit trail too
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM core.audit_events WHERE action = 'group.member_added' AND changes->>'grants_super_admin' = 'true'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("stored rows with grants_super_admin: %d", n)
	}
}
