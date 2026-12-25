package dataio_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/testkit"
)

// TestN2_CSV01_ImportRowsPurgedAtExpiry: row data of an import is deleted as soon as expires_at passes (7.4), not
// RetentionTTL later. An unexpired import and one still committing keep their rows.
func TestN2_CSV01_ImportRowsPurgedAtExpiry(t *testing.T) {
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	uid := testkit.NewUser(t, pool)
	ins := func(status string, expires time.Time) uuid.UUID {
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO core.imports (id, kind, mode, status, created_by, expires_at) VALUES ($1,'demo','create_only',$2,$3,$4)`, id, status, uid, expires); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO core.import_rows (import_id, line, status, raw_data) VALUES ($1,2,'create','{"email":"pii@x.vn"}')`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	justExpired := ins("ready", time.Now().Add(-time.Minute))
	committed := ins("succeeded", time.Now().Add(-time.Minute))
	committing := ins("committing", time.Now().Add(-time.Minute))
	live := ins("ready", time.Now().Add(time.Hour))
	if _, err := (&dataio.Service{DB: pool}).RunRetention(ctx); err != nil {
		t.Fatal(err)
	}
	rows := func(id uuid.UUID) int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.import_rows WHERE import_id=$1`, id).Scan(&n)
		return n
	}
	if rows(justExpired) != 0 || rows(committed) != 0 {
		t.Fatalf("expired import rows not purged: ready=%d succeeded=%d", rows(justExpired), rows(committed))
	}
	if rows(committing) != 1 || rows(live) != 1 {
		t.Fatalf("rows purged too early: committing=%d live=%d", rows(committing), rows(live))
	}
	var st string
	_ = pool.QueryRow(ctx, `SELECT status FROM core.imports WHERE id=$1`, justExpired).Scan(&st)
	if st != "expired" {
		t.Fatalf("status=%s", st)
	}
}

// TestN2_CSV01_RetentionRunsEvery5Minutes: the retention job is frequent enough for "purge at expiry".
func TestN2_CSV01_RetentionRunsEvery5Minutes(t *testing.T) {
	if !strings.HasPrefix(dataio.RetentionSchedule, "*/5 ") {
		t.Fatalf("schedule %q", dataio.RetentionSchedule)
	}
	for _, j := range dataio.New().Jobs() {
		if j.Name == dataio.JobRetention && j.Schedule != dataio.RetentionSchedule {
			t.Fatalf("job schedule %q", j.Schedule)
		}
	}
}
