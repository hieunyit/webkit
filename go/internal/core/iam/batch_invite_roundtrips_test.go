package iam_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
)

// EXT4 #7a: :batchInvite validation prefetches groups and roles for the whole batch, so the number of SQL statements
// of a 200-item batch (1 group + 1 role each) no longer grows by ~2-3 per item. Measured for a super admin and for a
// non-super manager (whose Authz checks and grant caps are memoized per request); docs/PERF.md quotes these numbers.
func TestN6_5_BatchInviteRoundTrips(t *testing.T) {
	qc := &testkit.QueryCounter{}
	e := setupIAMTraced(t, qc)
	ctx := context.Background()
	// A private role instead of the shared system "viewer": its permission set is rewritten by every SyncPermissions
	// (any app Build on the same database, in any package or concurrent run), while this test needs it to stay within
	// what the manager below holds (the grant cap answers 403 for any permission the manager lacks).
	viewer := e.customRole(t, "n6rtv", "resource:read")
	g := e.newGroup(t, "n6rt")
	e.bind(t, "group", g, viewer, nil)
	tag := uuid.NewString()[:8]
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE email LIKE $1`, "n6rt-%-"+tag+"@test.local")
	})
	items := func(prefix string, n int) []map[string]any {
		out := make([]map[string]any, n)
		for i := range out {
			out[i] = map[string]any{"email": fmt.Sprintf("n6rt-%s%03d-%s@test.local", prefix, i, tag), "name": "N6 RT",
				"group_ids": []uuid.UUID{g}, "role_bindings": []map[string]any{{"role_id": viewer}}}
		}
		return out
	}
	superID := e.createUser(t, "N6RTSuper", true)
	mgrID := e.createUser(t, "N6RTMgr", false)
	e.bind(t, "user", mgrID, e.customRole(t, "n6rtm", "user:manage", "group:manage", "member:manage", "resource:read"), nil)
	for _, c := range []struct {
		name  string
		actor *module.Actor
	}{
		{"super", &module.Actor{SubjectType: "user", ID: superID, Super: true}},
		{"manager", &module.Actor{SubjectType: "user", ID: mgrID}},
	} {
		for _, n := range []int{1, 200} {
			var code int
			var body string
			got := qc.Measure(func() {
				rec := e.doReq(t, c.actor, http.MethodPost, "/api/v1/users:batchInvite", map[string]any{"items": items(c.name[:1]+fmt.Sprint(n), n)}, nil)
				code, body = rec.Code, rec.Body.String()
			})
			if code != http.StatusCreated {
				t.Fatalf("%s %d: %d %s", c.name, n, code, body)
			}
			// The test AuthOps issues invitations one by one (2 statements per user); the real auth.Service batches them.
			inv := 0
			names := map[string]int{}
			for _, st := range qc.Statements() {
				if strings.Contains(st, "core.invitations") {
					inv++
					continue
				}
				names[strings.Fields(st + " x x x")[2]]++
			}
			t.Logf("batchInvite %s, %d items: %d SQL statements (%d of them test-fake invitation writes): %v", c.name, n, got, inv, names)
			if n == 200 && got-inv > 30 {
				t.Fatalf("%s: %d statements besides invitations for 200 items (validation should be O(1)): %v", c.name, got-inv, names)
			}
		}
	}
	_ = ctx
}
