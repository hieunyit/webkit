package pluginiso_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestP_AuditAppendCapsChangesSize: core_api.audit_append accepts changes up to 1 MiB (1048576 bytes of their jsonb
// text) and refuses anything larger with SQLSTATE 22023, before the field scan, queueing nothing.
func TestP_AuditAppendCapsChangesSize(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	const maxBytes = 1048576
	mac := make([]byte, 32)
	// {"note": "<n>"} in jsonb text form is 12 bytes plus the value.
	changes := func(size int) string { return `{"note": "` + strings.Repeat("a", size-12) + `"}` }
	queue := func(target uuid.UUID, size int) error {
		return pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT core_api.audit_append($1,now(),'user',$2,NULL,$3,'item',$4,NULL,NULL,NULL,
				'success',$5::jsonb,'',NULL,'',NULL,'','','','',false,$6)`,
				uuid.New(), uuid.New(), pid+".item.note", target, changes(size), mac)
			return err
		})
	}
	queued := func(target uuid.UUID) int {
		t.Helper()
		var n int
		if err := e.core.QueryRow(ctx, `SELECT count(*) FROM core.audit_plugin_pending WHERE target_id = $1`, target).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	atCap := uuid.New()
	if err := queue(atCap, maxBytes); err != nil {
		t.Fatalf("changes of exactly %d bytes: %v", maxBytes, err)
	}
	var size int
	if err := e.core.QueryRow(ctx, `SELECT octet_length(changes::text) FROM core.audit_plugin_pending WHERE target_id = $1`,
		atCap).Scan(&size); err != nil || size != maxBytes {
		t.Fatalf("queued changes size = %d (%v), want %d", size, err, maxBytes)
	}

	over := uuid.New()
	err := queue(over, maxBytes+1)
	if pgCode(err) != "22023" || err == nil || !strings.Contains(err.Error(), "changes too large") {
		t.Fatalf("changes of %d bytes: got %v, want SQLSTATE 22023 changes too large", maxBytes+1, err)
	}
	if n := queued(over); n != 0 {
		t.Fatalf("rejected entry queued %d rows", n)
	}

	// The accepted row carries a MAC the plugin made up; take it out so no later drain counts it as forged.
	if _, err := e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending WHERE target_id = $1`, atCap); err != nil {
		t.Fatal(err)
	}
}
