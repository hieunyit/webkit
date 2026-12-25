package pluginiso_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// itemsData is a plugin's PersonalData + Anonymize provider; it only ever uses the plugin's own Deps.
type itemsData struct{ d module.Deps }

func (itemsData) Kind() string { return "items" }
func (p itemsData) ExportPersonalData(ctx context.Context, uid uuid.UUID) (any, error) {
	var n int
	err := p.d.DB.QueryRow(ctx, `SELECT count(*) FROM items WHERE owner_email = $1`, uid.String()+"@example.com").Scan(&n)
	return map[string]int{"count": n}, err
}
func (itemsData) AnonymizeUser(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE items SET owner_email = '' WHERE owner_email = $1`, uid.String()+"@example.com")
	return err
}

// TestP_P2_ObligationsRunOnPluginPoolWhileGated: the DSAR export and the anonymization of a plugin's rows run on the
// plugin's own pool, never in the core transaction, and do not depend on the plugin being enabled (the plugin Deps
// are built once and the pool stays open while disabled/tripped; the anonymize job is a core obligation job).
func TestP_P2_ObligationsRunOnPluginPoolWhileGated(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	uid := newUser(t, e.core)
	if _, err := e.deps.DB.Exec(ctx, `INSERT INTO items (id, name, owner_email) VALUES ($1, 'x', $2)`, uuid.New(), uid.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	prov := itemsData{d: e.deps}
	pm := privacy.New()
	if err := pm.SetRegistry(module.Registry{Extensions: []module.NamedExtensions{{Module: pid,
		Extensions: module.Extensions{PersonalData: []module.PersonalDataProvider{prov}, Anonymize: []module.AnonymizeProvider{prov}}}}}); err != nil {
		t.Fatal(err)
	}
	pm.SetPluginTx(func(mod string) (module.TxRunner, bool) {
		if mod != pid {
			return nil, false
		}
		if p := e.b.Pool(mod); p != nil {
			return db.Tx{Pool: p}, true
		}
		return nil, true
	})
	// (the plugin is considered disabled/tripped here: nothing below consults the gate)
	out := pm.ModulePersonalData(ctx, uid)
	if b, _ := json.Marshal(out); string(b) != `{"`+pid+`":{"items":{"count":1}}}` {
		t.Fatalf("DSAR export = %s", b)
	}
	var job module.JobHandler
	for _, j := range pm.Jobs() {
		if j.Name == privacy.JobAnonymizePlugin {
			job = j
		}
	}
	if job.Handle == nil || !job.Obligation {
		t.Fatalf("anonymize plugin job missing or not an obligation: %+v", job)
	}
	payload, _ := json.Marshal(map[string]any{"user_id": uid, "module": pid, "kind": "items"})
	if err := job.Handle(ctx, module.Job{Name: job.Name, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := e.deps.DB.QueryRow(ctx, `SELECT count(*) FROM items WHERE owner_email = $1`, uid.String()+"@example.com").Scan(&left); err != nil || left != 0 {
		t.Fatalf("plugin rows not anonymized: %d %v", left, err)
	}
	// The core transaction cannot do it: the plugin's tables belong to the plugin role (in production the app role
	// has no grant on them; here the test DB user is superuser, so this only documents the routing).
	// With no pool (the plugin failed to connect), the job fails and is retried, it is never dropped.
	pm.SetPluginTx(func(string) (module.TxRunner, bool) { return nil, true })
	if err := job.Handle(ctx, module.Job{Name: job.Name, Payload: payload}); err == nil {
		t.Fatal("anonymize job without a plugin pool must fail (retry)")
	}
}

func TestP_P2_NotifySend(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	uid := newUser(t, e.core)
	raw := func(typ string, to uuid.UUID, link string) error {
		return pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT core_api.notify_send($1, $2, '{"en":"t"}', '{"en":"b"}', $3, '{}')`, to, typ, link)
			return err
		})
	}
	// No capability: refused in Go and in the database.
	err := e.deps.Notify.Send(ctx, nil, module.Notification{UserID: uid, Type: pid + ".item.shared"})
	if !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("Deps.Notify without capability: %v", err)
	}
	if err := raw(pid+".item.shared", uid, ""); pgCode(err) != "42501" {
		t.Fatalf("notify_send without capability: %v", err)
	}
	// With the capability (and a small rate).
	g := pluginiso.GrantsFor(manifest(), fakePlugin{}, 4)
	g.Notify, g.NotifyPerMinute = true, 3
	pw, _ := pluginiso.Password(pid, "test", e.getenv)
	if err := pluginiso.Provision(ctx, e.core, g, pw); err != nil {
		t.Fatal(err)
	}
	prepared(t, e.core, pid) // A2: the new manifest approved, as by the deploy
	_, _ = e.core.Exec(ctx, `DELETE FROM core.plugin_notify_rate WHERE plugin_id = $1`, pid)
	n := pluginiso.Notify{ID: pid, Pool: e.deps.DB, Enabled: true}
	if err := n.Send(ctx, nil, module.Notification{UserID: uid, Type: "security.alert"}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("foreign type: %v", err)
	}
	if err := n.Send(ctx, nil, module.Notification{UserID: uid, Type: pid + ".x", Link: "https://evil.example.com/login"}); !errors.Is(err, pluginiso.ErrNotifyLink) {
		t.Fatalf("absolute link: %v", err)
	}
	groupID := uuid.New()
	if _, err := e.core.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, groupID, "g-"+groupID.String()); err != nil {
		t.Fatal(err)
	}
	disabled := newUser(t, e.core)
	_, _ = e.core.Exec(ctx, `UPDATE core.users SET status = 'disabled' WHERE id = $1`, disabled)
	for name, c := range map[string]struct {
		typ  string
		to   uuid.UUID
		link string
		code string
	}{
		"core type":          {"core.security", uid, "", "42501"},
		"other plugin type":  {"inventory.x", uid, "", "42501"},
		"group as recipient": {pid + ".x", groupID, "", "22023"},
		"unknown recipient":  {pid + ".x", uuid.New(), "", "22023"},
		"disabled recipient": {pid + ".x", disabled, "", "22023"},
		"absolute link":      {pid + ".x", uid, "https://evil.example.com/", "22023"},
		"protocol-relative":  {pid + ".x", uid, "//evil.example.com/", "22023"},
		"backslash link":     {pid + ".x", uid, "/\\evil.example.com", "22023"},
	} {
		if err := raw(c.typ, c.to, c.link); pgCode(err) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	// Allowed: queued as a core job for the core notify path, within the rate.
	for i := 0; i < 3; i++ {
		if err := n.Send(ctx, nil, module.Notification{UserID: uid, Type: pid + ".item.shared", Title: module.I18n{"en": "Shared"},
			Link: "/" + pid + "/items/1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := raw(pid+".item.shared", uid, ""); pgCode(err) != "54000" {
		t.Fatalf("rate limit: %v", err)
	}
	var payload []byte
	if err := e.core.QueryRow(ctx, `SELECT payload FROM core.jobs WHERE name = $1 AND module = 'notify' AND payload->>'user_id' = $2
		ORDER BY created_at DESC LIMIT 1`, notify.JobPluginSend, uid.String()).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	// The core handler delivers it to the inbox (core path), and refuses a payload whose type is not the plugin's.
	svc := &notify.Service{DB: e.core, InboxEnabled: true}
	if err := svc.HandlePluginSend(ctx, module.Job{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	var inbox int
	if err := e.core.QueryRow(ctx, `SELECT count(*) FROM core.notifications WHERE user_id = $1 AND type = $2`, uid, pid+".item.shared").Scan(&inbox); err != nil || inbox != 1 {
		t.Fatalf("inbox rows = %d %v", inbox, err)
	}
	bad, _ := json.Marshal(map[string]any{"plugin": pid, "user_id": uid, "type": "security.alert"})
	if err := svc.HandlePluginSend(ctx, module.Job{Payload: bad}); err == nil {
		t.Fatal("handler accepted a foreign type")
	}
	_, _ = e.core.Exec(ctx, `DELETE FROM core.jobs WHERE name = $1`, notify.JobPluginSend)
}
