package auth

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// TestP_P2_CookieSuperIsReadPerRequest: the cookie path now reads is_super_admin in the session JOIN (P2). Freshness
// must not change: a promotion/demotion is visible on the very next request (nothing is cached across requests).
func TestP_P2_CookieSuperIsReadPerRequest(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	id := f.user(t, "p2@x.vn", "active")
	raw, _, err := f.s.Login(f.ctx, "p2@x.vn", goodPW, meta)
	if err != nil {
		t.Fatal(err)
	}
	var got module.Actor
	h := f.s.Middleware(httpHandler(func(ctx context.Context) { got, _ = module.ActorFrom(ctx) }))
	for _, super := range []bool{true, false, true} {
		if _, err := f.pool.Exec(f.ctx, `UPDATE core.users SET is_super_admin=$2 WHERE id=$1`, id, super); err != nil {
			t.Fatal(err)
		}
		got = module.Actor{}
		if c := serve(h, newReq("GET", "/api/v1/things", raw)); c != 200 {
			t.Fatalf("status %d", c)
		}
		if got.ID != id || got.Super != super {
			t.Fatalf("actor %+v, want super=%v on the next request", got, super)
		}
	}
}

// TestP_P3b_IssueInvitationsBatch: the batch issuer stores one open invitation per user in one statement and each token
// resolves to its own user.
func TestP_P3b_IssueInvitationsBatch(t *testing.T) {
	f := newFixture(t)
	ids := []uuid.UUID{f.user(t, "p3b1@x.vn", "invited"), f.user(t, "p3b2@x.vn", "invited"), f.user(t, "p3b3@x.vn", "invited")}
	toks, err := f.s.IssueInvitations(f.ctx, f.pool, ids)
	if err != nil || len(toks) != len(ids) {
		t.Fatalf("IssueInvitations: %v %v", toks, err)
	}
	for i, tok := range toks {
		var uid uuid.UUID
		if err := f.pool.QueryRow(f.ctx, `SELECT user_id FROM core.invitations WHERE token_hash=$1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > $2`, HashToken(tok), *f.now).Scan(&uid); err != nil || uid != ids[i] {
			t.Fatalf("token %d -> %v %v, want %v", i, uid, err, ids[i])
		}
	}
}

// BenchmarkP_P5_Argon2idVerify measures one login's password check with the production parameters (AUTH-03:
// m=19 MiB, t=2, p=1): the CPU cost per vCPU used in docs/PERF.md "Sizing". Run with -cpu 1 for the per-vCPU figure
// and with -cpu N (RunParallel) for the throughput of N vCPUs.
func BenchmarkP_P5_Argon2idVerify(b *testing.B) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if !VerifyPassword("correct horse battery staple", h) {
				b.Fatal("verify failed")
			}
		}
	})
}
