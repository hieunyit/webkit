package audit_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
)

// Retention drops whole months from the oldest end. seq follows the chain lock while occurred_at is stamped before it,
// so an event of the dropped month can sit between two kept ones: with RetentionMonths that hole is accepted, and an
// anchor on a removed row is "retired"; anywhere else a missing row stays a mismatch.
func TestVerifyChainRetentionAndAnchors(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := newSvc(t, pool)
	now := time.Now().UTC()
	// boundary: the start of the oldest month that a 12 month retention keeps out of the two used here.
	boundary := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -12, 0)
	months := []time.Time{boundary.AddDate(0, -1, 0), boundary}
	drop := func() {
		for _, m := range months {
			name := fmt.Sprintf("audit_events_%04d_%02d", m.Year(), int(m.Month()))
			_, _ = pool.Exec(ctx, `DELETE FROM core.audit_pii WHERE occurred_at >= $1 AND occurred_at < $2`, m, m.AddDate(0, 1, 0))
			_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS core.`+name+` CASCADE`)
		}
	}
	resetAuditTables(t, pool)
	drop()
	t.Cleanup(func() { resetAuditTables(t, pool); drop() })
	for _, m := range months {
		if err := svc.EnsurePartition(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	// In seq order: 1 old; 2 kept; 3 old but chained after it; 4 kept; 5, 6 recent.
	anchors := map[int]audit.Anchor{}
	for i, at := range []time.Time{boundary.Add(-48 * time.Hour), boundary.Add(time.Second), boundary.Add(-time.Second),
		boundary.Add(2 * time.Second), now, now} {
		svc.Clock = module.ClockFunc(func() time.Time { return at })
		seedEvent(t, svc, pool)
		anchors[i+1] = headAnchor(t, pool)
	}
	svc.Clock = nil
	opts := func(a ...int) audit.VerifyOptions {
		o := audit.VerifyOptions{RetentionMonths: 12}
		for _, i := range a {
			o.Anchors = append(o.Anchors, anchors[i])
		}
		return o
	}
	verify := func(o audit.VerifyOptions) (*audit.VerifyResult, []string) {
		t.Helper()
		vr, err := svc.VerifyChainWith(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		var st []string
		for _, a := range vr.Anchors {
			st = append(st, a.Status)
		}
		return vr, st
	}
	if vr, st := verify(opts(1, 3, 6)); !vr.Valid || vr.Checked != 6 || !slices.Equal(st, []string{"ok", "ok", "ok"}) {
		t.Fatalf("before retention: %+v", vr)
	}
	if n, err := svc.RunRetention(ctx, pool, 12, true); err != nil || n < 1 {
		t.Fatalf("retention: %d %v", n, err)
	}
	vr, st := verify(opts(1, 3, 2, 6))
	if !vr.Valid || vr.Checked != 4 || vr.RetentionGaps != 1 || !slices.Equal(st, []string{"retired", "retired", "ok", "ok"}) {
		t.Fatalf("after retention: %+v", vr)
	}
	// Without retention awareness (VerifyChain) the hole is a mismatch and no anchor is retired.
	vr, st = verify(audit.VerifyOptions{Anchors: []audit.Anchor{anchors[1]}})
	if vr.Valid || vr.RetentionGaps != 0 || !slices.Equal(st, []string{"row_missing"}) || vr.MismatchCount != 2 {
		t.Fatalf("strict: %+v", vr)
	}
	// A recent row deleted is not retention's doing.
	removeRow(t, pool, 5)
	vr, st = verify(opts(5))
	if vr.Valid || vr.RetentionGaps != 1 || vr.MismatchCount != 2 || !slices.Equal(st, []string{"row_missing"}) {
		t.Fatalf("recent row deleted: %+v", vr)
	}
	// Deleting everything up to a recent anchor does not pass as retention: what remains is too young.
	removeRow(t, pool, 2)
	removeRow(t, pool, 4)
	vr, st = verify(opts(4))
	if vr.Valid || !slices.Equal(st, []string{"row_missing"}) {
		t.Fatalf("prefix deleted: %+v", vr)
	}
}

func headAnchor(t *testing.T, pool *pgxpool.Pool) audit.Anchor {
	t.Helper()
	var a audit.Anchor
	var h string
	if err := pool.QueryRow(context.Background(), `SELECT last_seq, encode(last_hash, 'hex') FROM core.audit_chain_head`).Scan(&a.Seq, &h); err != nil {
		t.Fatal(err)
	}
	a.Hash, _ = hex.DecodeString(h)
	return a
}

func removeRow(t *testing.T, pool *pgxpool.Pool, seq int64) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Skipf("cannot bypass the append-only trigger here: %v", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=$1)`, seq); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM core.audit_events WHERE seq=$1`, seq); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}
