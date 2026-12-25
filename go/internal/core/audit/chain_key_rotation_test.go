package audit_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// EXTERNAL-7 #9: rows written before a key rotation stay valid while the old key is listed as a previous one, and a
// tampered row is still found.
func TestT_1_VerifyChainKeyRotation(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	svc := newSvc(t, pool)
	old := []byte("t1-old-audit-hmac-key-0123456789")
	svc.HMACKey, svc.PrevHMACKeys = old, nil
	seedEvent(t, svc, pool)
	seedEvent(t, svc, pool)
	svc.HMACKey, svc.PrevHMACKeys = []byte("t1-new-audit-hmac-key-0123456789"), [][]byte{[]byte("t1-unrelated-older-key-0123456789"), old}
	seedEvent(t, svc, pool)
	vr, err := svc.VerifyChain(ctx)
	if err != nil || !vr.Valid || vr.Checked != 3 {
		t.Fatalf("after the rotation: %+v %v", vr, err)
	}
	svc.PrevHMACKeys = nil
	if vr, err = svc.VerifyChain(ctx); err != nil || vr.Valid {
		t.Fatalf("an unknown key must not verify: %+v %v", vr, err)
	}
	svc.PrevHMACKeys = [][]byte{old}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Skipf("cannot bypass the append-only trigger here: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.audit_events SET reason='forged' WHERE seq=1`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if vr, err = svc.VerifyChain(ctx); err != nil || vr.Valid {
		t.Fatalf("a tampered row passed: %+v %v", vr, err)
	}
}

// EXTERNAL-7 #9: events written while the chain is being verified are not reported as a broken chain head.
func TestT_1_VerifyChainDuringWrites(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := newSvc(t, pool)
	svc.HMACKey = []byte("t1-audit-hmac-key-0123456789abcd")
	for range 30 {
		seedEvent(t, svc, pool)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()})
		for ctx.Err() == nil {
			if err := db.WithTx(actx, pool, func(tx pgx.Tx) error {
				return svc.InTx(actx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uuid.New()})
			}); err != nil && ctx.Err() == nil {
				t.Errorf("write: %v", err)
				return
			}
		}
	}()
	var first, last int64
	for i := range 40 {
		vr, err := svc.VerifyChain(context.Background())
		if err != nil || !vr.Valid {
			t.Fatalf("run %d: %+v %v", i, vr, err)
		}
		if i == 0 {
			first = vr.HeadSeq
		}
		last = vr.HeadSeq
	}
	cancel()
	wg.Wait()
	if last <= first {
		t.Fatal("nothing was written meanwhile; the test proves nothing")
	}
}
