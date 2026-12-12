package audit_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// TestEXT_S1: concurrent writers keep one valid chain, and VerifyChain pages through history (page size 7 here)
// instead of loading it all, still catching a tampered row on a later page.
func TestEXT_S1_ConcurrentChainAndPagedVerify(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	mod := audit.New()
	app := webkit.New(&config.Config{}).UseCore(mod).SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := mod.Service()
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.0.0.1"})
			for i := 0; i < 5; i++ {
				if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
					return svc.InTx(actx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uuid.New(), Changes: map[string]any{"n": fmt.Sprint(i)}})
				}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	audit.SetVerifyPageSize(7)
	defer audit.SetVerifyPageSize(2000)
	vr, err := svc.VerifyChain(ctx)
	if err != nil || !vr.Valid || vr.Checked != 40 {
		t.Fatalf("paged verify: %+v err=%v", vr, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE core.audit_pii SET ip='9.9.9.9' WHERE audit_event_id = (SELECT id FROM core.audit_events ORDER BY seq DESC LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	vr, _ = svc.VerifyChain(ctx)
	if vr.Valid {
		t.Fatalf("tamper on last page not detected: %+v", vr)
	}
}
