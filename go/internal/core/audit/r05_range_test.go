package audit_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// TestR05_UntilIsEndExclusive: occurred_until is an exclusive bound, so the last microsecond of a day is kept and
// the first instant of the next day is not, whatever the fraction of the bound (no inclusive/exclusive mismatch).
func TestR05_UntilIsEndExclusive(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	day := time.Now().UTC().Truncate(24 * time.Hour)
	var clock time.Time
	mod := audit.New()
	app := webkit.New(&config.Config{}).UseCore(mod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Clock = module.ClockFunc(func() time.Time { return clock })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := mod.Service()
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.0.0.1"})
	add := func(at time.Time, action string) {
		clock = at
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(actx, tx, module.AuditEntry{Action: action, TargetType: "user", TargetID: uuid.New()})
		}); err != nil {
			t.Fatal(err)
		}
	}
	add(day.Add(12*time.Hour), "user.noon")
	add(day.Add(24*time.Hour-time.Microsecond), "user.last")
	add(day.Add(24*time.Hour), "user.next")
	count := func(f audit.Filter) map[string]bool {
		res, err := svc.Query(ctx, f, nil)
		if err != nil {
			t.Fatalf("%+v: %v", f, err)
		}
		got := map[string]bool{}
		for _, e := range res.Items {
			got[e.Action] = true
		}
		return got
	}
	end := day.Add(24 * time.Hour)
	for _, until := range []time.Time{end, end.Add(500 * time.Nanosecond)} {
		got := count(audit.Filter{OccurredAfter: day, OccurredUntil: until})
		if !got["user.noon"] || !got["user.last"] {
			t.Fatalf("until %s lost the last microsecond: %v", until.Format(time.RFC3339Nano), got)
		}
	}
	// the exact end bound excludes an event exactly at it
	if count(audit.Filter{OccurredAfter: day, OccurredUntil: end})["user.next"] {
		t.Fatal("event at the exclusive bound was returned")
	}
	// legacy inclusive occurred_before keeps its meaning
	if got := count(audit.Filter{OccurredAfter: day, OccurredBefore: end}); !got["user.next"] || !got["user.last"] {
		t.Fatalf("inclusive occurred_before changed: %v", got)
	}
	if _, err := svc.Query(ctx, audit.Filter{OccurredAfter: day, OccurredBefore: end, OccurredUntil: end}, nil); err == nil {
		t.Fatal("both bounds must be refused")
	}
}
