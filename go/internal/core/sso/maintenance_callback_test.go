package sso

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// cor03Settings serves core.maintenance = enabled; every other key is unknown (the auth defaults apply).
type cor03Settings struct{}

func (cor03Settings) Get(_ context.Context, key string) (json.RawMessage, error) {
	if key == "core.maintenance" {
		return json.RawMessage(`{"enabled":true}`), nil
	}
	return nil, module.ErrNotFound
}

func (s cor03Settings) GetInto(ctx context.Context, key string, into any) error {
	raw, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// COR-03: the SSO callback is a GET, so the Maintenance middleware lets it through. During maintenance it signs in
// super admins only: a JIT stranger gets no account, an existing user who is not a super admin no session.
func TestCOR03_SSOCallbackDuringMaintenance(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		existing  bool
		super     bool
		wantLoc   string
		wantUsers int
		wantSess  int
	}{
		{"jit stranger", false, false, "/login?error=unavailable", 0, 0},
		{"existing user", true, false, "/login?error=unavailable", 1, 0},
		{"super admin", true, true, "/login/mfa", 1, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, s, ik, pool, h := setup(t, func(cfg *Config) { cfg.Provisioning = "jit" })
			s.Settings = cor03Settings{}
			if c.existing {
				uid := addUser(t, pool, "ann@corp.vn", false)
				if _, err := pool.Exec(ctx, `UPDATE core.users SET status='invited', is_super_admin=$2 WHERE id=$1`, uid, c.super); err != nil {
					t.Fatal(err)
				}
			}
			f := &flow{h: h, idp: ik}
			f.start(t, "/x")
			ik.set("cid", f.nonce, "sub-new", "ann@corp.vn", true, nil)
			w := f.callback(f.state, "")
			if loc := stripRequestID(w.Header().Get("Location")); loc != c.wantLoc {
				t.Fatalf("location %q want %q", loc, c.wantLoc)
			}
			var users, sess, ids int
			_ = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM core.users), (SELECT count(*) FROM core.sessions), (SELECT count(*) FROM core.identities)`).Scan(&users, &sess, &ids)
			if users != c.wantUsers || sess != c.wantSess || ids != c.wantSess {
				t.Fatalf("users=%d sessions=%d identities=%d, want %d/%d/%d", users, sess, ids, c.wantUsers, c.wantSess, c.wantSess)
			}
		})
	}
}
