package pluginiso_test

import (
	"context"
	"testing"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
)

// TestP_6_UsersContactNeedsItsOwnCapability: core_api.users_contact (user e-mail, PII) is a separate core_read
// capability. A plugin that declares only users_public cannot select from it and its Deps.Users returns no e-mail;
// declaring users_contact grants it, and removing the declaration revokes it on the next provisioning.
func TestP_6_UsersContactNeedsItsOwnCapability(t *testing.T) {
	e := setup(t) // core_read: [users_public]
	ctx := context.Background()
	uid := newUser(t, e.core)

	for _, q := range []string{
		`SELECT email FROM core_api.users_contact LIMIT 1`,
		`SELECT count(*) FROM core_api.users_contact`,
		`SELECT email FROM core_api.users_public LIMIT 1`, // the public view has no e-mail column at all
	} {
		_, err := e.deps.DB.Exec(ctx, q)
		if err == nil {
			t.Fatalf("%s: plugin without users_contact must be refused", q)
		}
		if c := pgCode(err); c != "42501" && c != "42703" {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if u, err := e.deps.Users.Get(ctx, uid); err != nil || u.Email != "" {
		t.Fatalf("users_public must not expose e-mail: %+v %v", u, err)
	}
	var granted bool
	if err := e.core.QueryRow(ctx, `SELECT has_table_privilege($1, 'core_api.users_contact', 'SELECT')`, pluginiso.RoleName(pid)).Scan(&granted); err != nil || granted {
		t.Fatalf("users_contact granted implicitly: %v %v", granted, err)
	}

	// Declared: granted, Deps.Users returns the e-mail.
	m := manifest()
	m.Capabilities.CoreRead = []string{"users_public", "users_contact"}
	pw, err := pluginiso.Password(pid, "test", e.getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := pluginiso.Provision(ctx, e.core, pluginiso.GrantsFor(m, fakePlugin{}, 4), pw); err != nil {
		t.Fatal(err)
	}
	prepared(t, e.core, pid) // A2: the new manifest approved, as by the deploy
	var n int
	if err := e.deps.DB.QueryRow(ctx, `SELECT count(*) FROM core_api.users_contact WHERE id=$1 AND email <> ''`, uid).Scan(&n); err != nil || n != 1 {
		t.Fatalf("declared users_contact: n=%d err=%v", n, err)
	}

	// Declaration removed: revoked again.
	if err := pluginiso.Provision(ctx, e.core, pluginiso.GrantsFor(manifest(), fakePlugin{}, 4), pw); err != nil {
		t.Fatal(err)
	}
	_, err = e.deps.DB.Exec(ctx, `SELECT count(*) FROM core_api.users_contact`)
	mustDenied(t, "after removing users_contact", err)
}
