package iam

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

type n2Spy struct {
	mu      sync.Mutex
	entries []module.AuditEntry
}

func (a *n2Spy) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	a.entries = append(a.entries, e)
	a.mu.Unlock()
	return nil
}

// COMPLIANCE v5 gap #2 (SEC-27): addGroupMemberIn (POST /groups/{id}/members and :batchAdd) marks group.member_added
// grants_super_admin=true when the group holds an ACTIVE super_admin binding. The admin API refuses that add today
// (checkGroupGrantable), so this is defense in depth: a future path (or a relaxed guard) stays counted. An expired
// super_admin binding or a plain group adds no mark.
func TestN_2_AddGroupMemberInMarks(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('core.group_members') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		t.Skip("core schema not migrated (run with the iam package tests)")
	}
	spy := &n2Spy{}
	s := &Service{DB: pool, Audit: spy}
	mk := func(name, expires string) uuid.UUID {
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO core.groups(id, name) VALUES($1,$2)`, id, name+id.String()[:6]); err != nil {
			t.Fatal(err)
		}
		if expires != "" {
			if _, err := pool.Exec(ctx, `INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id,expires_at)
				SELECT gen_random_uuid(),'group',$1,id,now()+$2::interval FROM core.roles WHERE code='super_admin'`, id, expires); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id=$1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM core.groups WHERE id=$1`, id)
		})
		return id
	}
	gSuper, gExpired, gPlain := mk("n2s", "1 hour"), mk("n2e", "-1 hour"), mk("n2p", "")
	user := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users(id,email,name,status) VALUES($1,$2,'N2','active')`, user, "n2-"+user.String()[:8]+"@test.local"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id=$1`, user) })
	for g, want := range map[uuid.UUID]any{gSuper: true, gExpired: nil, gPlain: nil} {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return s.addGroupMemberIn(ctx, tx, module.Actor{}, "g", g, user, nil, false)
		}); err != nil {
			t.Fatal(err)
		}
		e := spy.entries[len(spy.entries)-1]
		if e.Action != "group.member_added" || e.TargetID != g || e.Changes["grants_super_admin"] != want {
			t.Errorf("group %s: %+v want %v", g, e, want)
		}
	}
}
