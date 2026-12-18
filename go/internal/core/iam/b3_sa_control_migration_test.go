package iam_test

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/platform/db"
)

const b3Migration = "202612290400"

// oldSAControlledBy is ServiceAccountControlledBy before review2 B3 (control derived from audit), kept here verbatim
// to prove the backfill gives the same answer for every (user, service account) pair.
const oldSAControlledBy = `SELECT (EXISTS(SELECT 1 FROM core.service_accounts sa WHERE sa.id = $1::uuid AND sa.owner_user_id = $2::uuid)
    OR EXISTS(SELECT 1 FROM core.audit_events ae
              WHERE ae.actor_type = 'user' AND ae.actor_id = $2::uuid
                AND ((ae.action = 'service_account.created' AND ae.target_type = 'service_account' AND ae.target_id = $1::uuid)
                  OR (ae.action = 'service_account.token_created' AND ae.changes->>'service_account_id' = ($1::uuid)::text))))::boolean`

const newSAControlledBy = `SELECT (EXISTS(SELECT 1 FROM core.service_accounts sa WHERE sa.id = $1::uuid AND sa.owner_user_id = $2::uuid)
    OR EXISTS(SELECT 1 FROM core.service_account_controllers c
              WHERE c.service_account_id = $1::uuid AND c.user_id = $2::uuid))::boolean`

// review2 B3: migrating an existing database neither loses nor gains control for any (user, SA) pair.
func TestB3_BackfillKeepsControl(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	dbName := strings.TrimPrefix(u.Path, "/") + "_b3bf"
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	for _, s := range []string{`DROP DATABASE IF EXISTS ` + pgx.Identifier{dbName}.Sanitize() + ` WITH (FORCE)`,
		`CREATE DATABASE ` + pgx.Identifier{dbName}.Sanitize()} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP DATABASE IF EXISTS `+pgx.Identifier{dbName}.Sanitize()+` WITH (FORCE)`)
	})
	u.Path = "/" + dbName
	pool, err := db.Connect(ctx, u.String(), 3)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()

	before := fstest.MapFS{}
	all := migrations.Core()
	entries, err := fs.ReadDir(all, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= b3Migration {
			continue
		}
		b, err := fs.ReadFile(all, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		before[e.Name()] = &fstest.MapFile{Data: b}
	}
	if len(before) == len(entries) {
		t.Fatalf("migration %s not found", b3Migration)
	}
	if err := migrations.Up(ctx, sdb, "core", before); err != nil {
		t.Fatal(err)
	}

	users := make([]uuid.UUID, 4)
	for i := range users {
		users[i] = uuid.New()
		mustExec(t, pool, `INSERT INTO core.users(id, email, name, status) VALUES($1,$2,$3,'active')`, users[i], fmt.Sprintf("b3bf-%d@test.local", i), fmt.Sprintf("B3 %d", i))
	}
	sas := make([]uuid.UUID, 4)
	for i := range sas {
		sas[i] = uuid.New()
		mustExec(t, pool, `INSERT INTO core.service_accounts(id, name, owner_user_id) VALUES($1,$2,$3)`, sas[i], fmt.Sprintf("b3bf-sa-%d", i), users[0])
	}
	gone := uuid.New() // an SA deleted since: its audit rows stay, it cannot be asked about
	ev := func(actorType string, actor *uuid.UUID, action, targetType string, target uuid.UUID, changes string) {
		t.Helper()
		mustExec(t, pool, `INSERT INTO core.audit_events(id, actor_type, actor_id, action, target_type, target_id, changes) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb)`,
			uuid.New(), actorType, actor, action, targetType, target, changes)
	}
	saRef := func(id uuid.UUID) string { return fmt.Sprintf(`{"service_account_id":%q}`, id.String()) }
	ev("user", &users[1], "service_account.created", "service_account", sas[1], `{}`)                             // creator
	ev("user", &users[1], "service_account.created", "service_account", sas[1], `{}`)                             // twice
	ev("service_account", &users[2], "service_account.created", "service_account", sas[2], `{}`)                  // not a user actor
	ev("user", &users[2], "service_account.token_created", "api_token", uuid.New(), saRef(sas[3]))                // minter
	ev("user", &users[3], "service_account.token_created", "api_token", uuid.New(), `{"service_account_id":"x"}`) // garbage
	ev("user", &users[3], "service_account.token_created", "api_token", uuid.New(), fmt.Sprintf(`{"service_account_id":%q}`, strings.ToUpper(sas[2].String())))
	ev("user", &users[3], "service_account.created", "user", sas[3], `{}`)                       // wrong target type
	ev("system", nil, "service_account.created", "service_account", sas[0], `{}`)                // no actor
	ev("user", &users[3], "service_account.token_created", "api_token", uuid.New(), saRef(gone)) // SA gone
	ev("user", &users[3], "service_account.updated", "service_account", sas[0], saRef(sas[0]))   // other action

	answers := func(q string) map[string]bool {
		t.Helper()
		out := map[string]bool{}
		for _, sa := range sas {
			for _, us := range users {
				var v bool
				if err := pool.QueryRow(ctx, q, sa, us).Scan(&v); err != nil {
					t.Fatal(err)
				}
				out[sa.String()+"/"+us.String()] = v
			}
		}
		return out
	}
	old := answers(oldSAControlledBy)
	if err := migrations.Up(ctx, sdb, "core", all); err != nil {
		t.Fatal(err)
	}
	got := answers(newSAControlledBy)
	n := 0
	for k, v := range old {
		if got[k] != v {
			t.Errorf("%s: before %v, after %v", k, v, got[k])
		}
		if v {
			n++
		}
	}
	if n != 6 { // owner users[0] of 4 SAs, users[1] of sas[1], users[2] of sas[3]
		t.Fatalf("controlled pairs before: %d, want 6", n)
	}
	// Retention cannot change the answer any more.
	mustExec(t, pool, `TRUNCATE core.audit_events CASCADE`)
	for k, v := range answers(newSAControlledBy) {
		if v != old[k] {
			t.Errorf("%s after audit removal: %v, want %v", k, v, old[k])
		}
	}
}

func mustExec(t *testing.T, pool *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}
