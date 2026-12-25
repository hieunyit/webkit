package pluginiso_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
)

// The other drain tests use the owner of the tables. Production connects as a member of webkit_app: the queue must drain
// with exactly those privileges, and the queued entry must stay read-only for that role.
func TestSTAB_PluginAuditDrainsAsAppRole(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	cfg, err := pgxpool.ParseConfig(testdb.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, `SET ROLE webkit_app`); return err }
	app, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	target := uuid.New()
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		return e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: target})
	}); err != nil {
		t.Fatal(err)
	}
	if n := pendingCount(t, e); n != 1 {
		t.Fatalf("queued %d entries, want 1", n)
	}
	if _, err := app.Exec(ctx, `UPDATE core.audit_plugin_pending SET action = 'x' WHERE target_id = $1`, target); pgCode(err) != "42501" {
		t.Fatalf("the app role can change a queued entry: %v", err)
	}
	e.audit.DB = app
	if _, err := e.audit.DrainPlugin(ctx); err != nil {
		t.Fatalf("drain as webkit_app: %v", err)
	}
	var chained int
	if err := e.core.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE target_id = $1`, target).Scan(&chained); err != nil || chained != 1 || pendingCount(t, e) != 0 {
		t.Fatalf("chained=%d pending=%d err=%v", chained, pendingCount(t, e), err)
	}
}
