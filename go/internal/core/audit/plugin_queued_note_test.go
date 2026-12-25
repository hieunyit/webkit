package audit

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/module"
)

// queueTx accepts every statement; conn identifies the connection (a savepoint shares its parent's).
type queueTx struct {
	pgx.Tx
	conn *pgx.Conn
}

func (t *queueTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (t *queueTx) Conn() *pgx.Conn { return t.conn }

// CR4-01: a plugin entry is noted as queued (auditport.NoteQueued, so DrainingTx drains after the commit) wherever it
// is queued: a batch buffers the entries of its savepoints and appends them at the end on the outer transaction
// (WriteDeferred), and a plugin may write an entry on a savepoint of the transaction the host opened.
func TestPluginEntryNotedOnTheHostTransaction(t *testing.T) {
	s := &Service{HMACKey: []byte("0123456789abcdef0123456789abcdef")}
	entry := module.AuditEntry{Action: "inv.resource.updated", TargetType: "resource"}
	t.Run("batch, appended at the end", func(t *testing.T) {
		conn := new(pgx.Conn)
		outer, sp := &queueTx{conn: conn}, &queueTx{conn: conn}
		done := auditport.TrackQueued(outer)
		d := &Deferred{}
		ctx := WithDeferred(t.Context(), d)
		for range 3 {
			if err := s.InTxPlugin(ctx, sp, "inv", entry); err != nil {
				t.Fatal(err)
			}
		}
		if err := d.Flush(outer); err != nil {
			t.Fatal(err)
		}
		if n := done(); n != 3 {
			t.Fatalf("noted %d entries on the host transaction, want 3", n)
		}
	})
	t.Run("savepoint of the host transaction", func(t *testing.T) {
		conn := new(pgx.Conn)
		outer, sp := &queueTx{conn: conn}, &queueTx{conn: conn}
		done := auditport.TrackQueued(outer)
		if err := s.InTxPlugin(t.Context(), sp, "inv", entry); err != nil {
			t.Fatal(err)
		}
		if n := done(); n != 1 {
			t.Fatalf("noted %d entries on the host transaction, want 1", n)
		}
	})
	t.Run("another connection", func(t *testing.T) {
		done := auditport.TrackQueued(&queueTx{conn: new(pgx.Conn)})
		if err := s.InTxPlugin(t.Context(), &queueTx{conn: new(pgx.Conn)}, "inv", entry); err != nil {
			t.Fatal(err)
		}
		if n := done(); n != 0 {
			t.Fatalf("noted %d entries queued on another connection, want 0", n)
		}
	})
}
