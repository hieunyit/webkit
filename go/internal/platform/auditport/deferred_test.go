package auditport

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

type writeSpy struct {
	t    *testing.T
	name string
	log  *[]string
	err  error
}

func (w *writeSpy) WriteDeferred(_ pgx.Tx, entries []DeferredEntry) error {
	run := w.name + ":"
	for _, e := range entries {
		if DeferredFrom(e.Ctx) != nil {
			w.t.Error("a flushed entry must not be buffered again")
		}
		run += e.Entry.Action
	}
	*w.log = append(*w.log, run)
	return w.err
}

func TestDeferredTruncateAndFlushRuns(t *testing.T) {
	var log []string
	a, b := &writeSpy{t: t, name: "A", log: &log}, &writeSpy{t: t, name: "B", log: &log}
	d := &Deferred{}
	ctx := WithDeferred(context.Background(), d)
	add := func(w DeferredWriter, action string) {
		DeferredFrom(ctx).Add(w, DeferredEntry{Ctx: ctx, Entry: module.AuditEntry{Action: action}})
	}
	add(a, "1")
	add(a, "2")
	mark := d.Len()
	add(a, "x")
	d.Truncate(mark)
	add(b, "3")
	add(a, "4")
	if err := d.Flush(nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"A:12", "B:3", "A:4"}; !slices.Equal(log, want) {
		t.Fatalf("flushed %v, want %v", log, want)
	}
	if d.Len() != 0 {
		t.Fatalf("len after flush = %d", d.Len())
	}

	boom := errors.New("boom")
	add(&writeSpy{t: t, name: "C", log: &log, err: boom}, "5")
	if err := d.Flush(nil); !errors.Is(err, boom) || d.Len() != 1 {
		t.Fatalf("failed flush: err=%v len=%d", err, d.Len())
	}
}

func TestBatchID(t *testing.T) {
	if _, ok := BatchID(context.Background()); ok {
		t.Fatal("no batch id expected")
	}
	id := uuid.New()
	if got, ok := BatchID(WithBatchID(context.Background(), id)); !ok || got != id {
		t.Fatalf("BatchID = %v, %v", got, ok)
	}
}
