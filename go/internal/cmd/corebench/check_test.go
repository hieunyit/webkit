package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseBudgets(t *testing.T) {
	bs, err := parseBudgets(strings.NewReader("# c\n\nq.a 5\nq.b 12.5 trailing words\n"))
	if err != nil || len(bs) != 2 || bs[1].p95Ms != 12.5 || bs[0].name != "q.a" {
		t.Fatalf("got %v %v", bs, err)
	}
	for _, bad := range []string{"", "# comment", "q.a NaN", "q.a Inf", "q.a", "q.a x", "q.a 0", "q.a 1\nq.a 2"} {
		if _, err := parseBudgets(strings.NewReader(bad)); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestCheckReport(t *testing.T) {
	no := false
	rep := []checkedQuery{
		{Name: "fast", Warm: latency{N: 30, P95: 4, P50: 2}},
		{Name: "slow", Warm: latency{N: 30, P95: 20}},
		{Name: "boom", Error: "x"},
		{Name: "diff", Equivalent: &no, EquivNote: "rows 1 vs 2"},
		{Name: "unbudgeted", Equivalent: &no},
	}
	bs := []budget{{"fast", 5}, {"slow", 15}, {"boom", 5}, {"diff", 5}, {"gone", 5}}
	lines, fails := checkReport(rep, bs)
	if len(lines) != len(bs) {
		t.Fatalf("lines %v", lines)
	}
	// slow, boom, diff, gone, and the unbudgeted pair that disagrees
	if len(fails) != 5 {
		t.Fatalf("failures %v", fails)
	}
	if !strings.HasPrefix(lines[0], "ok") {
		t.Errorf("fast: %s", lines[0])
	}
	// exactly at the budget passes
	_, fails = checkReport([]checkedQuery{{Name: "x", Warm: latency{N: 30, P95: 5}}}, []budget{{"x", 5}})
	if len(fails) != 0 {
		t.Errorf("at budget: %v", fails)
	}
}

func TestMissingMeasurementsFail(t *testing.T) {
	for _, q := range []checkedQuery{
		{Name: "q"}, {Name: "q", Warm: latency{N: 30}}, {Name: "q", SameAs: "ref", Warm: latency{N: 30, P95: 2}},
	} {
		if _, failures := checkReport([]checkedQuery{q}, []budget{{"q", 5}}); len(failures) != 1 {
			t.Errorf("expected failure for %+v", q)
		}
	}
}

func TestCountScannedPartitions(t *testing.T) {
	p := planNode{Children: []planNode{{"audit_events_1", 1, nil}, {"audit_events_1", 3, nil}, {"audit_events_2", 0, nil}, {"plugins", 1, nil}}}
	scanned := map[string]bool{}
	p.collect(scanned)
	if len(scanned) != 1 || !scanned["audit_events_1"] {
		t.Fatalf("scanned %v", scanned)
	}
}

func TestConcurrencyResultRequiresWorkWithoutErrors(t *testing.T) {
	for _, r := range []concResult{
		{Name: "empty", Workers: 4},
		{Name: "failed", Workers: 4, Ops: 10, Errors: 1},
	} {
		if err := r.check(); err == nil {
			t.Errorf("%s must fail the load check", r.Name)
		}
	}
	if err := (concResult{Name: "ok", Workers: 4, Ops: 10}).check(); err != nil {
		t.Fatal(err)
	}
}

func TestAuditPruningRejectsOutOfWindowPartitions(t *testing.T) {
	from := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	until := from.AddDate(0, 1, 0)
	scanned := map[string]bool{"audit_events_2026_12": true, "audit_events_default": true}
	if err := checkAuditPartitions(scanned, from, until); err != nil {
		t.Fatal(err)
	}
	for _, partition := range []string{"audit_events_2026_11", "audit_events_2027_01", "audit_events_other"} {
		scanned[partition] = true
		if err := checkAuditPartitions(scanned, from, until); err == nil {
			t.Errorf("expected rejection of %s", partition)
		}
		delete(scanned, partition)
	}
}

// A run that crosses midnight UTC measures a "last N days" query and its reference over different windows (B7-R).
func TestAlignDaysAcrossMidnight(t *testing.T) {
	mk := func(name, sameAs, day, hash string) *queryResult {
		return &queryResult{query: &query{Name: name, SameAs: sameAs}, ResultHash: hash, day: day}
	}
	qs := []*queryResult{
		mk("ref", "", "d1", "old"), mk("a", "ref", "d1", "old"), mk("b", "ref", "d2", "new"), // shared reference
		mk("ref2", "", "d1", "x"), mk("wrong", "ref2", "d1", "y"), // same day: a real mismatch, never re-run
	}
	var ran []string
	err := alignDays(qs, func() (string, error) { return "d2", nil }, func(r *queryResult) error {
		ran = append(ran, r.Name)
		r.ResultHash = "new"
		return nil
	})
	if err != nil || strings.Join(ran, ",") != "ref,a,b" {
		t.Fatalf("re-ran %v, err %v", ran, err)
	}
	if bad := checkEquivalence(qs); bad != 1 || *qs[4].Equivalent {
		t.Fatalf("mismatches %d", bad)
	}
}
