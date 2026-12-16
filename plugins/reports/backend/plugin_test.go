package backend

import (
	"net/http"
	"net/http/httptest"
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

func TestWidgetLayoutValidation(t *testing.T) {
	if errs := validateWidgetLayout("/definition/sources/0/layout", WidgetLayout{Col: 1, Row: 1, W: 6, H: 2}); len(errs) != 0 {
		t.Fatalf("expected valid layout, got %+v", errs)
	}
	if errs := validateWidgetLayout("/definition/sources/0/layout", WidgetLayout{Col: 9, Row: 1, W: 6, H: 2}); len(errs) == 0 {
		t.Fatal("expected col + w - 1 > 12 validation error")
	}
	if errs := validateWidgetLayout("/definition/sources/0/layout", WidgetLayout{Col: 1, Row: 1, W: 1, H: 0}); len(errs) < 2 {
		t.Fatalf("expected w and h out_of_range errors, got %+v", errs)
	}
	// Verify valid request path compiles cleanly with httptest
	_ = httptest.NewRequest(http.MethodGet, "/reports/datasets", nil)
}
