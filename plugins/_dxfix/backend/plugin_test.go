package backend

import (
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
)

// The manifest parses, matches the module and declares everything the module registers.
func TestManifest(t *testing.T) {
	p := New()
	m, err := module.ParseManifest(p.Manifest())
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != p.Name() {
		t.Fatalf("manifest id %q != Name() %q", m.ID, p.Name())
	}
	for _, perm := range p.Permissions() {
		if !module.MatchCapability(m.Capabilities.Permissions, perm.Code) {
			t.Errorf("permission %s is not declared in capabilities.permissions", perm.Code)
		}
	}
	for _, a := range p.AuditActions() {
		if !module.MatchCapability(m.Capabilities.AuditActions, a.Code) {
			t.Errorf("audit action %s is not declared in capabilities.audit_actions", a.Code)
		}
	}
	if !m.Capabilities.AllowsRoute("/dxfix") {
		t.Error("route /dxfix is not declared in capabilities.routes")
	}
}

// The migrations pass the guard the server applies before running them (schema dxfix only, no DO/EXECUTE...).
func TestMigrationsPassTheGuard(t *testing.T) {
	testkit.CheckPluginMigrations(t, New())
}
