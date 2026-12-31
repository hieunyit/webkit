package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
)

// fakeTx records whether the transaction committed (fn returned nil) or rolled back.
type fakeTx struct{ committed, rolledBack int }

func (f *fakeTx) WithTx(_ context.Context, fn func(pgx.Tx) error) error {
	if err := fn(nil); err != nil {
		f.rolledBack++
		return err
	}
	f.committed++
	return nil
}

type fakeAudit struct {
	err     error
	entries []module.AuditEntry
}

func (a *fakeAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, e)
	return nil
}

type fakeEvents struct {
	err   error
	types []string
}

func (e *fakeEvents) Publish(_ context.Context, _ pgx.Tx, typ string, _ any) error {
	if e.err != nil {
		return e.err
	}
	e.types = append(e.types, typ)
	return nil
}

// L4: module.Write commits fn + audit + event together; an error from any of them rolls back and returns zero T; a
// nil Change commits without audit; a Change without Deps.Audit is refused.
func TestL4_WriteTxAuditEvent(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	chg := &module.Change{Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: uuid.New()}, Event: "m.item.created"}
	for _, c := range []struct {
		name                  string
		fnErr, auditErr, pErr error
		change                *module.Change
		noAudit               bool
		wantCommit, wantAudit int
		wantEvents            int
		wantErr               error
	}{
		{name: "ok", change: chg, wantCommit: 1, wantAudit: 1, wantEvents: 1},
		{name: "no change", wantCommit: 1},
		{name: "fn error", fnErr: boom, change: chg, wantErr: boom},
		// Q1: the event is published first and the audit entry written last (shortest chain head lock); either error
		// rolls everything back.
		{name: "audit error", auditErr: boom, change: chg, wantEvents: 1, wantErr: boom},
		{name: "publish error", pErr: boom, change: chg, wantErr: boom},
		{name: "no audit dep", change: chg, noAudit: true, wantErr: module.ErrNoAudit},
	} {
		tx, au, ev := &fakeTx{}, &fakeAudit{err: c.auditErr}, &fakeEvents{err: c.pErr}
		d := module.Deps{Tx: tx, Audit: au, Events: ev}
		if c.noAudit {
			d.Audit = nil
		}
		got, err := module.Write(ctx, d, func(pgx.Tx) (int, *module.Change, error) { return 7, c.change, c.fnErr })
		if !errors.Is(err, c.wantErr) || (c.wantErr == nil) != (err == nil) {
			t.Errorf("%s: err %v want %v", c.name, err, c.wantErr)
		}
		if (err == nil && got != 7) || (err != nil && got != 0) {
			t.Errorf("%s: result %d", c.name, got)
		}
		if tx.committed != c.wantCommit || tx.rolledBack != 1-c.wantCommit {
			t.Errorf("%s: committed %d rolled back %d", c.name, tx.committed, tx.rolledBack)
		}
		if len(au.entries) != c.wantAudit || len(ev.types) != c.wantEvents {
			t.Errorf("%s: audit %d events %d", c.name, len(au.entries), len(ev.types))
		}
	}
	// No event type, or no Events dep: the audit entry is still written.
	au := &fakeAudit{}
	if err := (module.Deps{Audit: au}).Record(ctx, nil, chg); err != nil || len(au.entries) != 1 {
		t.Fatalf("Record without Events: %v %d", err, len(au.entries))
	}
	if err := (module.Deps{}).Record(ctx, nil, nil); err != nil {
		t.Fatalf("nil change: %v", err)
	}
	if _, err := module.Write(ctx, module.Deps{}, func(pgx.Tx) (int, *module.Change, error) { return 0, nil, nil }); err == nil {
		t.Fatal("Write without Tx and DB must fail")
	}
}

// L4: with only Deps.DB, Write runs a real transaction: an audit failure rolls the row back.
func TestL4_WriteRealRollback(t *testing.T) {
	url := testdb.URL(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tableName := "l4_write_" + uuid.NewString()
	table := pgx.Identifier{tableName}.Sanitize()
	if _, err := pool.Exec(ctx, `CREATE TABLE `+table+` (id uuid PRIMARY KEY)`); err != nil {
		t.Fatalf("create fixture table: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DROP TABLE `+table); err != nil {
			t.Errorf("drop fixture table %s: %v", tableName, err)
		}
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			t.Fatalf("connect to verify fixture cleanup: %v", err)
		}
		defer func() {
			if err := conn.Close(ctx); err != nil {
				t.Errorf("close fixture verification connection: %v", err)
			}
		}()
		var exists bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_class WHERE relname = $1)`, tableName).Scan(&exists); err != nil {
			t.Fatalf("verify fixture cleanup: %v", err)
		}
		if exists {
			t.Errorf("fixture table %s still exists after cleanup", tableName)
		}
	})
	insert := func(id uuid.UUID) func(tx pgx.Tx) (uuid.UUID, *module.Change, error) {
		return func(tx pgx.Tx) (uuid.UUID, *module.Change, error) {
			_, err := tx.Exec(ctx, `INSERT INTO `+table+` (id) VALUES ($1)`, id)
			return id, &module.Change{Audit: module.AuditEntry{Action: "x", TargetID: id}}, err
		}
	}
	auditErr := errors.New("audit down")
	if got, err := module.Write(ctx, module.Deps{DB: pool, Audit: &fakeAudit{err: auditErr}}, insert(uuid.New())); !errors.Is(err, auditErr) || got != uuid.Nil {
		t.Fatalf("write with audit failure: got (%s, %v), want zero UUID and %v", got, err, auditErr)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("count rows after rollback: %v", err)
	}
	if n != 0 {
		t.Fatalf("rows after rollback: got %d, want 0", n)
	}
	good := uuid.New()
	if got, err := module.Write(ctx, module.Deps{DB: pool, Audit: &fakeAudit{}}, insert(good)); err != nil || got != good {
		t.Fatalf("write with successful audit: got (%s, %v), want (%s, nil)", got, err, good)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("count rows after commit: %v", err)
	}
	if n != 1 {
		t.Fatalf("rows after commit: got %d, want 1", n)
	}
}

// L4: short metadata constructors.
func TestL4_ShortDeclarations(t *testing.T) {
	p := module.Perm("item:read", "Xem", "Read", module.RoleOwner, module.RoleViewer)
	if p.Code != "item:read" || p.Description["vi"] != "Xem" || p.Description["en"] != "Read" || len(p.DefaultRoles) != 2 || p.GlobalOnly {
		t.Fatalf("Perm: %+v", p)
	}
	if a := module.Action("item.create", "Tạo", "Create"); a.Code != "item.create" || a.Label["en"] != "Create" {
		t.Fatalf("Action: %+v", a)
	}
	if c := module.Column("name", "Tên", "Name"); c.Key != "name" || c.Label["vi"] != "Tên" || c.Required {
		t.Fatalf("Column: %+v", c)
	}
}
