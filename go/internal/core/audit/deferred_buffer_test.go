package audit

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// J1 review M1: in a batch, Service.InTx only buffers (the chain head is not touched per object); entries of an
// object that rolled back are dropped (Truncate). Order, grouping and no re-buffering at Flush are covered in
// auditport (TestDeferredTruncateAndFlushRuns).
func TestJ_M1_DeferredAuditBuffersTruncatesFlushes(t *testing.T) {
	d := &Deferred{}
	ctx := WithDeferred(context.Background(), d)
	s := &Service{}
	var tx pgx.Tx = fakeTx{}
	if err := s.InTx(ctx, tx, module.AuditEntry{Action: "a.ok"}); err != nil || d.Len() != 1 {
		t.Fatalf("buffer: err=%v len=%d", err, d.Len())
	}
	mark := d.Len()
	_ = s.InTx(ctx, tx, module.AuditEntry{Action: "b.rolled_back"})
	d.Truncate(mark)
	_ = s.InTx(ctx, tx, module.AuditEntry{Action: "c.ok"})
	if d.Len() != 2 {
		t.Fatalf("buffered %d, want 2", d.Len())
	}
	// Flush itself (one head lock, one pgx batch, deferral switched off) is covered against Postgres by
	// TestQ1_DeferredFlushOneBatchValidChain.
}

type fakeTx struct{ pgx.Tx }
