package audit

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// J1 review M1: in a batch, Service.InTx only buffers (the chain head is not touched per object); entries of an
// object that rolled back are dropped (Truncate); Flush writes the rest once, at the end, without re-buffering.
func TestJ_M1_DeferredAuditBuffersTruncatesFlushes(t *testing.T) {
	var written []string
	write := func(ctx context.Context, _ pgx.Tx, e module.AuditEntry) error {
		if d, _ := ctx.Value(deferKey{}).(*Deferred); d != nil {
			t.Fatal("Flush must write with the deferral switched off")
		}
		written = append(written, e.Action)
		return nil
	}
	d := &Deferred{}
	ctx := WithDeferred(context.Background(), d)
	s := &Service{}
	var tx pgx.Tx = fakeTx{}
	if err := s.InTx(ctx, tx, module.AuditEntry{Action: "a.ok"}); err != nil || d.Len() != 1 || len(written) != 0 {
		t.Fatalf("buffer: err=%v len=%d written=%v", err, d.Len(), written)
	}
	mark := d.Len()
	_ = s.InTx(ctx, tx, module.AuditEntry{Action: "b.rolled_back"})
	d.Truncate(mark)
	_ = s.InTx(ctx, tx, module.AuditEntry{Action: "c.ok"})
	for i := range d.items {
		d.items[i].write = write
	}
	if err := d.Flush(tx); err != nil || len(written) != 2 || written[0] != "a.ok" || written[1] != "c.ok" || d.Len() != 0 {
		t.Fatalf("flush: err=%v written=%v", err, written)
	}
}

type fakeTx struct{ pgx.Tx }
