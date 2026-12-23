package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// TestP_7_IntersectCapabilities (review H3): the effective set keeps only what the approval covers.
func TestP_7_IntersectCapabilities(t *testing.T) {
	c := module.Capabilities{CoreRead: []string{"users_public", "users_contact"}, Jobs: []string{"inv.sync", "inv.*"}, HumanTx: true,
		AuditActions: []string{"inv.a"}, Notify: true, Secrets: []string{"WEBKIT_PLUGIN_INV_KEY"},
		Egress: []module.EgressRule{{Host: "api.example.com", Ports: []int{443, 8443}}, {Host: "evil.example.com"}}}
	a := module.Capabilities{CoreRead: []string{"users_public"}, Jobs: []string{"inv.sync"}, AuditActions: []string{"inv.*"}, HumanTx: false,
		Egress: []module.EgressRule{{Host: "api.example.com", Ports: []int{443}}}}
	o := IntersectCapabilities(c, a)
	if len(o.CoreRead) != 1 || o.CoreRead[0] != "users_public" || len(o.Jobs) != 1 || o.Jobs[0] != "inv.sync" ||
		len(o.AuditActions) != 1 || o.Notify || o.HumanTx || len(o.Secrets) != 0 || len(o.Egress) != 1 || len(o.Egress[0].Ports) != 1 {
		t.Fatalf("intersection: %+v", o)
	}
}

type svcStub struct{}

func (svcStub) Lookup(name string) (any, error) { return name, nil }

type settingsJSON struct{}

func (settingsJSON) Get(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`1`), nil
}
func (settingsJSON) GetInto(context.Context, string, any) error { return nil }

type fakeMod struct {
	module.Base
	name, manifest string
}

func (f *fakeMod) Name() string     { return f.name }
func (f *fakeMod) Manifest() []byte { return []byte(f.manifest) }

// TestP_7_SealedServicesAndSettings (review M2, Low): Services resolves only requires_services; Settings reads only
// the plugin's own keys.
func TestP_7_SealedServicesAndSettings(t *testing.T) {
	m := New(Config{DevAutoApprove: true}, nil) // R-04: memory-only harness, first install approved from the manifest
	p, err := m.Register(&fakeMod{name: "p7s", manifest: `
id: p7s
name: {vi: x, en: x}
version: 1.0.0
requires_services: [billing.invoices]
capabilities:
  settings: ["p7s.*"]
`})
	if err != nil {
		t.Fatal(err)
	}
	d := m.Seal(context.Background(), p.ID, module.Deps{Services: svcStub{}, Settings: settingsJSON{}}, nil)
	if _, err := d.Services.Lookup("billing.invoices"); err != nil {
		t.Fatalf("declared service: %v", err)
	}
	if _, err := d.Services.Lookup("iam.users"); !errors.Is(err, module.ErrServiceNotFound) {
		t.Fatalf("undeclared service: %v", err)
	}
	if _, err := d.Settings.Get(context.Background(), "p7s.color"); err != nil {
		t.Fatalf("own setting: %v", err)
	}
	if _, err := d.Settings.Get(context.Background(), "security.session_ttl"); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("core setting: %v", err)
	}
}
