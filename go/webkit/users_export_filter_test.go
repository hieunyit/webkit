package webkit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// TestN_extra_A_UsersExportHonoursGroupFilter: the async core.users export applies group_id like GET /users
// (current membership only) and rejects unknown/malformed filter keys instead of exporting every user.
func TestN_extra_A_UsersExportHonoursGroupFilter(t *testing.T) {
	pool := extPool(t)
	ctx := context.Background()
	in, out, expired := extUser(t, pool), extUser(t, pool), extUser(t, pool)
	gid := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, gid, "n2-"+gid.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, gid) })
	_, _ = pool.Exec(ctx, `INSERT INTO core.group_members (group_id, user_id) VALUES ($1,$2)`, gid, in)
	_, _ = pool.Exec(ctx, `INSERT INTO core.group_members (group_id, user_id, expires_at) VALUES ($1,$2,$3)`, gid, expired, time.Now().Add(-time.Hour))

	ue := usersExport{pool: func() *pgxpool.Pool { return pool }}
	ids := func(params map[string]any) map[string]bool {
		t.Helper()
		got := map[string]bool{}
		if err := ue.Write(ctx, params, func(rec []string) error { got[rec[0]] = true; return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := ids(map[string]any{"group_id": gid.String()})
	if len(got) != 1 || !got[in.String()] {
		t.Fatalf("group export: %v (want only %s)", got, in)
	}
	all := ids(map[string]any{})
	if !all[in.String()] || !all[out.String()] || !all[expired.String()] {
		t.Fatal("no filter must export every user")
	}
	if g := ids(map[string]any{"group_id": gid.String(), "status": "active,invited", "q": in.String()[:8]}); len(g) != 1 {
		t.Fatalf("combined filter: %v", g)
	}

	for _, bad := range []map[string]any{{"role_id": uuid.NewString()}, {"foo": "x"}, {"group_id": "nope"}, {"status": 3}} {
		err := ue.ValidateFilter(bad)
		var e *apierr.Error
		if err == nil || !errors.As(err, &e) || e.Status != 422 {
			t.Fatalf("filter %v: want 422, got %v", bad, err)
		}
		if ue.Write(ctx, bad, func([]string) error { return nil }) == nil {
			t.Fatalf("Write must refuse %v too", bad)
		}
	}
	if err := ue.ValidateFilter(map[string]any{"group_id": gid.String(), "status": "active", "q": "ab"}); err != nil {
		t.Fatal(err)
	}
}
