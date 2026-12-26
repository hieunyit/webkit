package module_test

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

type exampleTx struct{}

func (exampleTx) WithTx(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }

type exampleAudit struct{}

func (exampleAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	fmt.Println("audit", e.Action)
	return nil
}

func ExampleWrite() {
	// In an app, Deps comes from Init; here two fakes stand in for the database and the audit core.
	deps := module.Deps{Tx: exampleTx{}, Audit: exampleAudit{}}
	name, err := module.Write(context.Background(), deps, func(tx pgx.Tx) (string, *module.Change, error) {
		return "a", &module.Change{Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: uuid.New()}}, nil
	})
	fmt.Println(name, err)
	// Output:
	// audit item.create
	// a <nil>
}

func ExampleParseManifest() {
	m, err := module.ParseManifest([]byte(`
id: notes
name: {vi: Ghi chú, en: Notes}
version: 0.1.0
backend: {package: example.com/app/plugins/notes/backend}
capabilities:
  resources: [note]
  permissions: ["note:*"]
  audit_actions: ["note.*"]
`))
	if err != nil {
		panic(err)
	}
	fmt.Println(m.Capabilities.Routes, m.Backend.Constructor, m.EffectiveIsolation(), m.EffectiveTier())
	fmt.Println(m.Capabilities.Has("permissions:note:read"), m.Capabilities.Has("notify"))
	// Output:
	// [/notes] New isolated standard
	// true false
}

func ExampleStatsRange_Resolve() {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	from, to, err := module.StatsRange{}.Resolve(now)
	fmt.Println(from.Format(time.DateOnly), to.Format(time.DateOnly), err)
	// Output: 2026-02-09 2026-03-11 <nil>
}
