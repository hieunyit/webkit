package audit_test

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/audit/store"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// numberValues are written as Changes{"n": v}: every way a Go caller can put a number in changes, including the ones
// a float64 does not hold exactly and the ones PostgreSQL rewrites (exponent, -0).
var numberValues = map[string]any{
	"int":            int64(42),
	"int above 2^53": int64(9007199254740993),
	"min int64":      int64(math.MinInt64),
	"max uint64":     uint64(math.MaxUint64),
	"float":          1.1,
	"half":           0.5,
	"huge float":     1e21,
	"tiny float":     1e-7,
	"negative zero":  math.Copysign(0, -1),
	"decimal 1.10":   json.Number("1.10"),
	"exponent 1e3":   json.Number("1e3"),
	"exponent 1e-7":  json.Number("1e-7"),
	"scaled exp":     json.Number("12.3400e-1"),
	"raw 1.10":       json.RawMessage(`1.10`),
	"raw -0.0":       json.RawMessage(`-0.0`),
	"list":           []any{int64(9007199254740993), json.Number("1e3"), 1e-7},
}

func numberService(t *testing.T, pool *pgxpool.Pool) *audit.Service {
	t.Helper()
	mod := audit.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return mod.Service()
}

// An unchanged event verifies whatever number its changes hold: the writer hashes the numbers as PostgreSQL gives them
// back from jsonb, and so does VerifyChain.
func TestNumbersInChangesVerifyAfterJSONB(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := numberService(t, pool)
	for name, v := range numberValues {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(ctx, tx, module.AuditEntry{Action: "numtest.recorded", Reason: name, Changes: map[string]any{"n": v}})
		}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	vr, err := svc.VerifyChain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !vr.Valid || vr.Checked != len(numberValues) {
		var reasons []string
		for _, m := range vr.Mismatches {
			var why string
			_ = pool.QueryRow(ctx, `SELECT reason || ': ' || changes::text FROM core.audit_events WHERE seq = $1`, m.Seq).Scan(&why)
			reasons = append(reasons, m.Reason+" "+why)
		}
		t.Fatalf("checked %d, valid %v: %v", vr.Checked, vr.Valid, reasons)
	}
	// The canonical number is the text PostgreSQL itself gives back for the literal.
	for _, lit := range []string{"1e3", "1E+2", "1e-7", "1e21", "1.10", "-0", "-0.0", "0e5", "1.10e1", "100e-2", "12.3400e-1",
		"9007199254740993", "-9223372036854775808", "18446744073709551615", "1e400", "-2.5e-3"} {
		var pg string
		if err := pool.QueryRow(ctx, `SELECT $1::jsonb::text`, lit).Scan(&pg); err != nil {
			t.Fatal(err)
		}
		got, err := audit.CanonicalJSON(json.RawMessage(lit))
		if err != nil || string(got) != pg {
			t.Errorf("canonical %s = %s, %v; PostgreSQL gives %s", lit, got, err, pg)
		}
	}
}

// Events hashed before the canonical number form (the writer hashed a float64 1e21 as 1e+21) still verify, and accepting
// that legacy form does not let a stored number be changed to another one a float64 cannot tell apart.
func TestLegacyHashedNumberEventStillVerifies(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := numberService(t, pool)
	for _, n := range []any{1e21, int64(9007199254740992)} {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(ctx, tx, module.AuditEntry{Action: "numtest.recorded", Changes: map[string]any{"n": n}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.New(pool).ChainForVerifyPage(ctx, store.ChainForVerifyPageParams{AfterSeq: 0, PageSize: 10})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %d: %v", len(rows), err)
	}
	hash := func(r store.ChainForVerifyPageRow, prev []byte, changes string) []byte {
		return audit.ComputeEventHashV2(svc.HMACKey, audit.EventHashInput{
			PrevHash: prev, Seq: r.Seq, OccurredAt: r.OccurredAt, ActorType: r.ActorType, ActorID: r.ActorID,
			SessionIDHash: r.SessionIDHash, Action: r.Action, Module: r.Module, TargetType: r.TargetType, TargetID: r.TargetID,
			ScopeModule: r.ScopeModule, ScopeKind: r.ScopeKind, ScopeID: r.ScopeID, Result: r.Result,
			CanonicalChanges: []byte(changes), Reason: r.Reason, BatchID: r.BatchID, RequestID: r.RequestID, PIIDigest: r.PiiDigest,
		})
	}
	rewrite := func(sql string, args ...any) {
		t.Helper()
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
				t.Skipf("cannot bypass the append-only trigger here: %v", err)
			}
			_, err := tx.Exec(ctx, sql, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Rehash the chain as the previous writer did: row 1 over {"n":1e+21}, row 2 linked to it.
	h1 := hash(rows[0], rows[0].PrevHash, `{"n":1e+21}`)
	h2 := hash(rows[1], h1, `{"n":9007199254740992}`)
	rewrite(`UPDATE core.audit_events SET event_hash = $1 WHERE seq = 1`, h1)
	rewrite(`UPDATE core.audit_events SET prev_hash = $1, event_hash = $2 WHERE seq = 2`, h1, h2)
	rewrite(`UPDATE core.audit_chain_head SET last_hash = $1 WHERE id = 1`, h2)
	if vr, err := svc.VerifyChain(ctx); err != nil || !vr.Valid {
		t.Fatalf("legacy-hashed events do not verify: %+v %v", vr, err)
	}
	// Changes a float64 cannot tell apart from what was hashed are still detected, in the legacy-hashed row (a value
	// with the same float64, the same value with another scale) and in the canonically hashed one (2^53+1 vs 2^53).
	for _, c := range []struct {
		seq     int64
		changes string
	}{
		{1, `{"n": 1000000000000000000001}`},
		{1, `{"n": 1000000000000000000000.0}`},
		{2, `{"n": 9007199254740993}`},
	} {
		var orig string
		if err := pool.QueryRow(ctx, `SELECT changes::text FROM core.audit_events WHERE seq = $1`, c.seq).Scan(&orig); err != nil {
			t.Fatal(err)
		}
		rewrite(`UPDATE core.audit_events SET changes = $1::jsonb WHERE seq = $2`, c.changes, c.seq)
		vr, err := svc.VerifyChain(ctx)
		if err != nil || vr.Valid || len(vr.Mismatches) != 1 || vr.Mismatches[0].Seq != c.seq || vr.Mismatches[0].Reason != "event_hash_mismatch" {
			t.Errorf("row %d changed to %s not detected: %+v %v", c.seq, c.changes, vr, err)
		}
		rewrite(`UPDATE core.audit_events SET changes = $1::jsonb WHERE seq = $2`, orig, c.seq)
	}
	if vr, err := svc.VerifyChain(ctx); err != nil || !vr.Valid {
		t.Fatalf("restored rows do not verify: %+v %v", vr, err)
	}
}
