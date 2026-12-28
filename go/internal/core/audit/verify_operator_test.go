package audit_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/audit"
)

// The table owner deletes the newest rows and sets only the hash of the head back: the next event links to the last
// remaining row, so only its number shows that rows are gone.
func TestVerifyChainSeqGap(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	now := time.Now().UTC()
	near := expiredMonth().Add(time.Minute)
	for _, at := range []time.Time{now, near} { // in the oldest expired month the jump is not retention's either
		chainAt(t, pool, svc, at, at, at, at, at, at)
		for _, seq := range []int64{4, 5, 6} {
			removeRow(t, pool, seq)
		}
		bypass(t, pool, `UPDATE core.audit_chain_head SET last_hash = (SELECT event_hash FROM core.audit_events WHERE seq = 3)`)
		svc.Clock = clockAt(at)
		seedEvent(t, svc, pool)
		svc.Clock = nil
		for _, months := range []int{0, 12} {
			vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: months})
			if vr.Valid || reasons(vr) != "7:seq_gap" || vr.Mismatches[0].PrevSeq != 3 || vr.RetentionGaps != 0 || len(vr.UnexplainedGaps) != 0 {
				t.Fatalf("retention %d: %+v", months, vr)
			}
		}
		vr := verifyWith(t, svc, audit.VerifyOptions{AcceptedGaps: []audit.GapRef{{PrevSeq: 3, NextSeq: 7}}})
		if !vr.Valid || !slices.Equal(vr.AcceptedGaps, []audit.ChainGap{{PrevSeq: 3, NextSeq: 7, Missing: 3}}) {
			t.Fatalf("accepted: %+v", vr)
		}
	}
	// A number that does not go up is refused too.
	chainAt(t, pool, svc, now, now.Add(time.Second), now.Add(2*time.Second))
	bypass(t, pool, `UPDATE core.audit_events SET seq = 2 WHERE seq = 3`)
	if vr := verifyWith(t, svc, audit.VerifyOptions{}); vr.Valid || !strings.Contains(reasons(vr), "2:seq_gap") {
		t.Fatalf("repeated number: %+v", vr)
	}
}

func TestVerifyChainConfirmedFirstSeq(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	b := expiredMonth()
	now := time.Now().UTC()
	chainAt(t, pool, svc, b.AddDate(0, -1, 0), b.Add(time.Minute), now)
	removeRow(t, pool, 1) // first_seq 2, head 3
	for _, c := range []struct {
		confirmed int64
		accepted  bool
	}{{0, false}, {1, false}, {2, true}, {3, true}, {4, false}, {1 << 60, false}} {
		vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 24, ConfirmedFirstSeq: c.confirmed})
		if !vr.Valid || vr.PrefixAccepted != c.accepted || vr.PrefixMissing == c.accepted {
			t.Errorf("--first-seq %d: %+v", c.confirmed, vr)
		}
	}
	// Nothing to accept: retention explains the prefix, or the check knows no retention.
	for _, months := range []int{0, 12} {
		if vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: months, ConfirmedFirstSeq: 2}); vr.PrefixAccepted || vr.PrefixMissing {
			t.Errorf("retention %d: %+v", months, vr)
		}
	}
	// The value confirms what was already gone: one more deleted row is not covered.
	removeRow(t, pool, 2)
	if vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 24, ConfirmedFirstSeq: 2}); vr.PrefixAccepted || !vr.PrefixMissing {
		t.Errorf("deleted after confirming: %+v", vr)
	}
}

func TestVerifyChainAcceptedGaps(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	now := time.Now().UTC()
	b := expiredMonth()
	ref := func(prev, next int64) audit.GapRef { return audit.GapRef{PrevSeq: prev, NextSeq: next} }
	gap := func(prev, next int64) audit.ChainGap {
		return audit.ChainGap{PrevSeq: prev, NextSeq: next, Missing: next - prev - 1}
	}

	chainAt(t, pool, svc, now, now, now, now, now)
	removeRow(t, pool, 2)
	removeRow(t, pool, 4)
	for _, c := range []struct {
		accept  []audit.GapRef
		reasons string
	}{
		{nil, "3:prev_hash_mismatch 5:prev_hash_mismatch"},
		{[]audit.GapRef{ref(1, 3)}, "5:prev_hash_mismatch"},
		{[]audit.GapRef{ref(1, 5), ref(2, 3), ref(3, 4)}, "3:prev_hash_mismatch 5:prev_hash_mismatch"},
		{[]audit.GapRef{ref(3, 5), ref(1, 3)}, ""},
	} {
		vr := verifyWith(t, svc, audit.VerifyOptions{AcceptedGaps: c.accept})
		if reasons(vr) != c.reasons || vr.Valid != (c.reasons == "") {
			t.Errorf("accept %v: %+v", c.accept, vr)
		}
		if c.reasons == "" && !slices.Equal(vr.AcceptedGaps, []audit.ChainGap{gap(1, 3), gap(3, 5)}) {
			t.Errorf("accepted holes are not listed: %+v", vr.AcceptedGaps)
		}
	}
	// Only a hole can be accepted, not a broken link between neighbours.
	chainAt(t, pool, svc, now, now)
	bypass(t, pool, `UPDATE core.audit_events SET prev_hash = '\x00'::bytea WHERE seq = 2`)
	if vr := verifyWith(t, svc, audit.VerifyOptions{AcceptedGaps: []audit.GapRef{ref(1, 2)}}); vr.Valid || len(vr.AcceptedGaps) != 0 {
		t.Errorf("broken link accepted: %+v", vr)
	}

	// Accepting changes neither what an anchor in the hole reads nor the other holes of that month.
	near, far := b.Add(30*time.Minute), b.Add(2*time.Hour)
	for _, c := range []struct {
		name       string
		prev, next time.Time
		status     string
	}{
		{"retention shape", near, near, audit.AnchorRetired},
		{"one side near", near, far, audit.AnchorUnexplained},
		{"both late", far, far, audit.AnchorRowMissing},
	} {
		heads := chainAt(t, pool, svc, c.prev, b.Add(-time.Second), c.next, now)
		removeRow(t, pool, 2)
		vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 12, AcceptedGaps: []audit.GapRef{ref(1, 3)},
			Anchors: []audit.Anchor{heads[1]}})
		if !slices.Equal(vr.AcceptedGaps, []audit.ChainGap{gap(1, 3)}) || len(vr.UnexplainedGaps) != 0 || vr.RetentionGaps != 0 ||
			vr.Anchors[0].Status != c.status || vr.Valid != (c.status != audit.AnchorRowMissing) {
			t.Errorf("%s: %+v", c.name, vr)
		}
	}
}

// An event of the old month, stamped before midnight and chained long after it, between two events of the new month:
// dropping the old month leaves a hole that is not invalid, and never valid by itself.
func TestVerifyChainLateChainedEvent(t *testing.T) {
	pool := testPool(t)
	svc := newSvc(t, pool)
	t.Cleanup(func() { resetAuditTables(t, pool) })
	b := expiredMonth()
	at := b.Add(90 * time.Minute)
	chainAt(t, pool, svc, at, b.Add(-15*time.Minute), at.Add(time.Minute), time.Now().UTC())
	removeRow(t, pool, 2)
	want := []audit.ChainGap{{PrevSeq: 1, NextSeq: 3, Missing: 1}}
	vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 12})
	if !vr.Valid || !slices.Equal(vr.UnexplainedGaps, want) || vr.RetentionGaps != 0 {
		t.Fatalf("expired month: %+v", vr)
	}
	// Once the month before is within retention, nothing explains it.
	if vr := verifyWith(t, svc, audit.VerifyOptions{RetentionMonths: 24}); vr.Valid || reasons(vr) != fmt.Sprintf("%d:prev_hash_mismatch", 3) {
		t.Fatalf("retention raised: %+v", vr)
	}
}
