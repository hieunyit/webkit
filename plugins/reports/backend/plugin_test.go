package backend

import (
	"testing"

	"github.com/hieunyit/webkit/go/module"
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
	if !m.Capabilities.AllowsRoute("/reports") {
		t.Error("route /reports is not declared in capabilities.routes")
	}
}
