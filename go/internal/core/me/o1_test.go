package me

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// o1Authz answers EffectivePermissions and DescribeScope, recording the scope it was asked about.
type o1Authz struct {
	fakeAuthz
	got *module.ScopeRef
}

func (a *o1Authz) EffectivePermissions(_ context.Context, scope *module.ScopeRef) ([]string, []map[string]any, error) {
	a.got = scope
	return []string{"resource:read"}, nil, nil
}

func (a *o1Authz) DescribeScope(_ context.Context, scope *module.ScopeRef) *rbac.ScopeRefView {
	return &rbac.ScopeRefView{Module: scope.Module, Type: scope.Kind, ID: scope.ID, Name: "Customer A"}
}

// O1 B4: GET /me/permissions takes scope=<module>.<type>:<id> (old module:type:id still read) and echoes a ScopeRef
// {module, type, id, name}.
func TestO_B4_MePermissionsScopeRef(t *testing.T) {
	id := uuid.New()
	for _, q := range []string{"inventory.customer:" + id.String(), "inventory:customer:" + id.String()} {
		az := &o1Authz{}
		m := &Module{authz: az}
		w := httptest.NewRecorder()
		m.permissions(w, httptest.NewRequest(http.MethodGet, "/api/v1/me/permissions?scope="+q, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		if az.got == nil || az.got.Module != "inventory" || az.got.Kind != "customer" || az.got.ID != id {
			t.Fatalf("%s: parsed scope %+v", q, az.got)
		}
		var out struct {
			Scope map[string]any `json:"scope"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out.Scope["module"] != "inventory" || out.Scope["type"] != "customer" || out.Scope["id"] != id.String() || out.Scope["name"] != "Customer A" {
			t.Fatalf("%s: scope %v", q, out.Scope)
		}
		if _, ok := out.Scope["kind"]; ok {
			t.Fatalf("%s: legacy kind field: %v", q, out.Scope)
		}
	}
	az := &o1Authz{}
	m := &Module{authz: az}
	w := httptest.NewRecorder()
	m.permissions(w, httptest.NewRequest(http.MethodGet, "/api/v1/me/permissions?scope=global", nil))
	if w.Code != 200 || az.got != nil {
		t.Fatalf("global: %d %+v", w.Code, az.got)
	}
}
