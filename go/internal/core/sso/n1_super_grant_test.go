package sso

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

type n1AuditSpy struct {
	mu      sync.Mutex
	entries []module.AuditEntry
}

func (a *n1AuditSpy) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	a.entries = append(a.entries, e)
	a.mu.Unlock()
	return nil
}

// COMPLIANCE v5 gap #2 (SEC-27): the IdP group sync audits every NEW membership as group.member_added (source idp);
// a mapped group holding an active super_admin binding (bound after the mapping was created) marks the entry
// grants_super_admin, which the audit core counts as rbac.super_admin_granted. A login that changes nothing adds no
// entry.
func TestN_2_IdPGroupSyncMarksSuperAdminGrant(t *testing.T) {
	m, s, _, pool, _ := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	spy := &n1AuditSpy{}
	s.Audit = spy
	u := addUser(t, pool, "n2@corp.vn", false)
	var gSuper, gPlain uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'N2Super') RETURNING id`).Scan(&gSuper)
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'N2Plain') RETURNING id`).Scan(&gPlain)
	for g, idpGroup := range map[uuid.UUID]string{gSuper: "idp-super", gPlain: "idp-plain"} {
		if _, err := pool.Exec(ctx, `INSERT INTO core.idp_group_mappings(provider_id,idp_group,group_id) VALUES('kc',$1,$2)`, idpGroup, g); err != nil {
			t.Fatal(err)
		}
	}
	// bound to super_admin after the mapping exists (createMapping refuses such a group, RBAC does not)
	if _, err := pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) SELECT 'group',$1,id FROM core.roles WHERE code='super_admin'`, gSuper); err != nil {
		t.Fatal(err)
	}
	syncNow := func() {
		t.Helper()
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return m.syncGroups(ctx, tx, "kc", u, []string{"idp-super", "idp-plain"})
		}); err != nil {
			t.Fatal(err)
		}
	}
	syncNow()
	got := map[uuid.UUID]module.AuditEntry{}
	for _, e := range spy.entries {
		if e.Action == "group.member_added" {
			got[e.TargetID] = e
		}
	}
	if len(spy.entries) != 2 || len(got) != 2 {
		t.Fatalf("entries: %+v", spy.entries)
	}
	if got[gSuper].Changes["grants_super_admin"] != true || got[gSuper].Changes["source"] != "idp" || got[gSuper].Changes["user_id"] != u {
		t.Fatalf("super group entry: %+v", got[gSuper])
	}
	if _, ok := got[gPlain].Changes["grants_super_admin"]; ok {
		t.Fatalf("plain group entry: %+v", got[gPlain])
	}
	syncNow()
	if len(spy.entries) != 2 {
		t.Fatalf("unchanged memberships must not be audited again: %+v", spy.entries)
	}
}
