package audit_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
)

func clockAt(at time.Time) module.ClockFunc { return func() time.Time { return at } }

// chainAt resets the audit tables and writes one event per time, in seq order. Months without a partition land in
// audit_events_default.
func chainAt(t *testing.T, pool *pgxpool.Pool, svc *audit.Service, at ...time.Time) []audit.Anchor {
	t.Helper()
	resetAuditTables(t, pool)
	var heads []audit.Anchor
	for _, a := range at {
		svc.Clock = module.ClockFunc(func() time.Time { return a })
		seedEvent(t, svc, pool)
		heads = append(heads, headAnchor(t, pool))
	}
	svc.Clock = nil
	return heads
}

// bypass runs sql as someone who gets past the append-only trigger.
func bypass(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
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
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// copyRow inserts a copy of the event seq, without audit_pii, under a new id and with the sequence number as.
func copyRow(t *testing.T, pool *pgxpool.Pool, seq, as int64) {
	t.Helper()
	bypass(t, pool, `INSERT INTO core.audit_events (id, seq, occurred_at, actor_type, actor_id, session_id_hash, action, module,
		target_type, target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest,
		prev_hash, event_hash)
		SELECT gen_random_uuid(), $2, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type, target_id,
		scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest, prev_hash, event_hash
		FROM core.audit_events WHERE seq = $1 LIMIT 1`, seq, as)
}

func reasons(vr *audit.VerifyResult) string {
	var s []string
	for _, m := range vr.Mismatches {
		s = append(s, fmt.Sprintf("%d:%s", m.Seq, m.Reason))
	}
	return strings.Join(s, " ")
}

func verifyWith(t *testing.T, svc *audit.Service, o audit.VerifyOptions) *audit.VerifyResult {
	t.Helper()
	vr, err := svc.VerifyChainWith(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return vr
}

// expiredMonth is the start of a month that a 12 month retention has passed and a 24 month one has not.
func expiredMonth() time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -14, 0)
}

// Rows that look chained are all read: seq below 1, no audit_pii row, a repeated seq.
func TestVerifyChainReadsEveryChainedRow(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	now := time.Now().UTC()
	three := func() { chainAt(t, pool, svc, now, now, now) }

	for _, seq := range []int64{0, -7} {
		three()
		copyRow(t, pool, 1, seq)
		vr := verifyWith(t, svc, audit.VerifyOptions{})
		if vr.Valid || vr.Checked != 4 || !strings.Contains(reasons(vr), fmt.Sprintf("%d:seq_invalid", seq)) {
			t.Fatalf("row at seq %d: %d %q", seq, vr.Checked, reasons(vr))
		}
	}
	three()
	copyRow(t, pool, 3, 3)
	if vr := verifyWith(t, svc, audit.VerifyOptions{}); vr.Valid || vr.Checked != 4 || !strings.Contains(reasons(vr), "3:prev_hash_mismatch") {
		t.Fatalf("repeated seq: %d %q", vr.Checked, reasons(vr))
	}
	three()
	bypass(t, pool, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=2)`)
	for _, o := range []audit.VerifyOptions{{}, {RetentionMonths: 12}} {
		if vr := verifyWith(t, svc, o); vr.Valid || vr.Checked != 3 || reasons(vr) != "2:pii_missing" || vr.PIIRemovedByRetention != 0 {
			t.Fatalf("no audit_pii row: %d %q", vr.Checked, reasons(vr))
		}
	}
}

// `partitions` deletes the audit_pii of an expired month before it detaches the partition: that alone is not a
// mismatch, for a month that is wholly past the cutoff, and the hash of the row is still checked.
func TestVerifyChainPIIRemovedByRetention(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	now := time.Now().UTC()
	// the second row is in the month of the cutoff itself, which `partitions` does not remove yet
	chainAt(t, pool, svc, expiredMonth(), now.AddDate(0, -12, 0), now)
	bypass(t, pool, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=1)`)
	o := audit.VerifyOptions{RetentionMonths: 12}
	if vr := verifyWith(t, svc, o); !vr.Valid || vr.PIIRemovedByRetention != 1 {
		t.Fatalf("expired month: %+v", vr)
	}
	if vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 24}); vr.Valid || reasons(vr) != "1:pii_missing" {
		t.Fatalf("month not expired: %+v", vr)
	}
	if vr := verifyWith(t, svc, audit.VerifyOptions{}); vr.Valid || reasons(vr) != "1:pii_missing" {
		t.Fatalf("strict: %+v", vr)
	}
	bypass(t, pool, `UPDATE core.audit_events SET reason='forged' WHERE seq=1`)
	if vr := verifyWith(t, svc, o); vr.Valid || reasons(vr) != "1:event_hash_mismatch" {
		t.Fatalf("forged row without PII: %+v", vr)
	}
	chainAt(t, pool, svc, expiredMonth(), now.AddDate(0, -12, 0), now)
	bypass(t, pool, `DELETE FROM core.audit_pii WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=2)`)
	if vr := verifyWith(t, svc, o); vr.Valid || reasons(vr) != "2:pii_missing" {
		t.Fatalf("month of the cutoff: %+v", vr)
	}
}

// The hole retention can leave: accepted only at the start of the oldest remaining month, once that month has passed
// the retention period, with both rows around it within an hour of the boundary; otherwise unexplained.
func TestVerifyChainRetentionGapRules(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	b := expiredMonth()
	now := time.Now().UTC()
	o := audit.VerifyOptions{RetentionMonths: 12}
	near, far := b.Add(30*time.Minute), b.Add(2*time.Hour)
	for _, c := range []struct {
		name                         string
		prev, next                   time.Time
		accepted, unexplained, valid bool
	}{
		{"both near", near, near, true, false, true},
		{"previous row late", far, near, false, true, true},
		{"next row late", near, far, false, true, true},
		{"both late", far, far.Add(time.Hour), false, true, false}, // invalid for the anchor, not for the hole
		{"next row in another month", near, b.AddDate(0, 1, 2), false, false, false},
	} {
		heads := chainAt(t, pool, svc, c.prev, b.Add(-time.Second), c.next, now)
		removeRow(t, pool, 2)
		withAnchor := o
		withAnchor.Anchors = []audit.Anchor{heads[1]}
		vr := verifyWith(t, svc, withAnchor)
		gap := []audit.ChainGap{{PrevSeq: 1, NextSeq: 3, Missing: 1}}
		var wantGaps, wantUnexplained []audit.ChainGap
		status := audit.AnchorRowMissing
		if c.accepted {
			wantGaps, status = gap, audit.AnchorRetired
		}
		if c.unexplained {
			wantUnexplained = gap
			if c.valid {
				status = audit.AnchorUnexplained
			}
		}
		if vr.Valid != c.valid || !slices.Equal(vr.Gaps, wantGaps) || !slices.Equal(vr.UnexplainedGaps, wantUnexplained) ||
			vr.RetentionGaps != len(wantGaps) || vr.Anchors[0].Status != status {
			t.Errorf("%s: %+v", c.name, vr)
		}
	}

	heads := chainAt(t, pool, svc, near, b.Add(-time.Second), near, now)
	removeRow(t, pool, 2)
	for _, months := range []int{0, 24} {
		vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: months, Anchors: []audit.Anchor{heads[1]}})
		if vr.Valid || vr.RetentionGaps != 0 || reasons(vr) != "3:prev_hash_mismatch 2:anchor_row_missing" {
			t.Errorf("retention %d: %+v", months, vr)
		}
	}

	// A broken link without a missing number is never retention's.
	chainAt(t, pool, svc, near, near, now)
	bypass(t, pool, `UPDATE core.audit_events SET prev_hash = '\x00'::bytea WHERE seq = 2`)
	if vr := verifyWith(t, svc, o); vr.Valid || vr.RetentionGaps != 0 || !strings.Contains(reasons(vr), "2:prev_hash_mismatch") {
		t.Errorf("broken link: %+v", vr)
	}

	// Holes at a later month boundary are mismatches, all counted beyond those kept.
	chainAt(t, pool, svc, b.AddDate(0, -1, 0), near, b, near, b, far, b, near) // one accepted shape, two unexplained
	for _, seq := range []int64{3, 5, 7} {
		removeRow(t, pool, seq)
	}
	vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 12, MaxMismatches: 1})
	if vr.Valid || vr.MismatchCount != 3 || len(vr.Mismatches) != 1 || vr.RetentionGaps != 0 || len(vr.UnexplainedGaps) != 0 {
		t.Errorf("later boundary: %+v", vr)
	}
}

// Events gone from the start are retention's only when what remains has passed the retention period.
func TestVerifyChainPrefixMissing(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	b := expiredMonth()
	now := time.Now().UTC()
	heads := chainAt(t, pool, svc, b.AddDate(0, -1, 0), b.Add(time.Minute), now)
	removeRow(t, pool, 1)
	o := audit.VerifyOptions{RetentionMonths: 12, Anchors: []audit.Anchor{heads[0]}}
	if vr := verifyWith(t, svc, o); !vr.Valid || vr.PrefixMissing || vr.Anchors[0].Status != audit.AnchorRetired || vr.FirstSeq != 2 {
		t.Fatalf("expired: %+v", vr)
	}
	o.RetentionMonths = 24
	vr := verifyWith(t, svc, o)
	if vr.Valid || !vr.PrefixMissing || vr.Anchors[0].Status != audit.AnchorRowMissing ||
		vr.OldestOccurredAt == nil || !vr.OldestOccurredAt.Equal(b.Add(time.Minute)) {
		t.Fatalf("retention raised: %+v", vr)
	}
	o.Anchors = nil
	if vr := verifyWith(t, svc, o); !vr.Valid || !vr.PrefixMissing {
		t.Fatalf("without the anchor: %+v", vr)
	}
	if vr := verifyWith(t, svc, audit.VerifyOptions{}); vr.PrefixMissing {
		t.Fatalf("strict: %+v", vr)
	}
}

// The larger of the config value and the setting, which the app login can write, is used.
func TestVerifyChainRetentionSource(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	ctx := context.Background()
	set := func(months int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO core.system_settings (key, value) VALUES ('core.audit', jsonb_build_object('retention_months', $1::int))
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, months); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM core.system_settings WHERE key = 'core.audit'`) })
	for _, c := range []struct {
		config, setting, want int
		source                string
	}{{12, 6, 12, "config"}, {6, 12, 12, "setting"}, {12, 12, 12, "config"}, {12, 2000000000, 12000, "setting"}, {0, 6, 0, ""}} {
		set(c.setting)
		if vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: c.config}); vr.RetentionMonths != c.want || vr.RetentionSource != c.source {
			t.Errorf("config %d setting %d: %d from %q", c.config, c.setting, vr.RetentionMonths, vr.RetentionSource)
		}
	}
}

// PII that differs from its digest is accepted only in the shape the anonymization writes, with a marker.
func TestVerifyChainAnonymizedShape(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	ctx := context.Background()
	t.Cleanup(func() { resetAuditTables(t, pool) })
	uid := uuid.New()
	write := func(chained bool) {
		t.Helper()
		resetAuditTables(t, pool)
		actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid, IP: "203.0.113.9"})
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(actx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uid})
		}); err != nil {
			t.Fatal(err)
		}
		marker := module.AuditEntry{Action: "privacy.anonymize", TargetType: "user", TargetID: uid}
		unchained := *svc.Copy()
		unchained.TamperEvidence = chained
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return unchained.InTx(ctx, tx, marker) }); err != nil {
			t.Fatal(err)
		}
	}
	scrub := func(ip, ua, name, email, at string) *audit.VerifyResult {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE core.audit_pii SET ip=$1, user_agent=$2, actor_name=$3, actor_email=$4,
			anonymized_at=CASE WHEN $5 = '' THEN NULL ELSE now() END
			WHERE audit_event_id IN (SELECT id FROM core.audit_events WHERE seq=1)`, ip, ua, name, email, at); err != nil {
			t.Fatal(err)
		}
		return verifyWith(t, svc, audit.VerifyOptions{})
	}
	write(true)
	for _, ip := range []string{"", privacy.TruncateIP("198.51.100.77"), privacy.TruncateIP("2001:db8:1:2::3"), privacy.TruncateIP("::ffff:192.0.2.1")} {
		if vr := scrub(ip, "", "", "", "x"); !vr.Valid || vr.AcceptedAnonymized != 1 || vr.AcceptedAnonymizedUnchained != 0 {
			t.Errorf("scrubbed ip %q: %+v", ip, vr)
		}
	}
	for _, c := range [][5]string{
		{"198.51.100.77", "", "", "", "x"}, {"198.51.0.0/16", "", "", "", "x"}, {"198.51.100.77/24", "", "", "", "x"},
		{"2001:db8:1:2::/64", "", "", "", "x"}, {"someone else", "", "", "", "x"}, {"", "ua", "", "", "x"},
		{"", "", "Mallory", "", "x"}, {"", "", "", "m@example.com", "x"}, {"", "", "", "", ""},
	} {
		if vr := scrub(c[0], c[1], c[2], c[3], c[4]); vr.Valid || reasons(vr) != "1:pii_digest_mismatch" {
			t.Errorf("rewritten %q accepted: %+v", c, vr)
		}
	}
	write(false)
	if vr := scrub("", "", "", "", "x"); !vr.Valid || vr.AcceptedAnonymized != 1 || vr.AcceptedAnonymizedUnchained != 1 {
		t.Errorf("unchained marker: %+v", vr)
	}
}

// Events without a hash are counted, not failed: all of them, and apart those newer than the start of the chain. The
// command weighs the total (--accept-unchained).
func TestVerifyChainUnchainedAfterStart(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	now := time.Now().UTC().Truncate(time.Microsecond)
	chainAt(t, pool, svc, now.Add(-time.Hour), now)
	add := func(at time.Time) {
		t.Helper()
		bypass(t, pool, `INSERT INTO core.audit_events (id, occurred_at, action) VALUES (gen_random_uuid(), $1, 'x.y')`, at)
	}
	add(now.Add(-2 * time.Hour))
	add(now.Add(-time.Minute))
	add(now.Add(time.Minute))
	vr := verifyWith(t, svc, audit.VerifyOptions{})
	if !vr.Valid || vr.Checked != 2 || vr.UnchainedAfterStart != 2 || vr.UnchainedTotal != 3 || vr.UnchainedNewest == nil ||
		!vr.UnchainedNewest.Equal(now.Add(time.Minute)) {
		t.Fatalf("%+v", vr)
	}
}
