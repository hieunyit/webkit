package rbac

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

// knownScopes is a ScopeProvider that knows a fixed set of ids.
type knownScopes struct {
	kind string
	ids  map[uuid.UUID]bool
}

func (p knownScopes) Kind() string       { return p.kind }
func (p knownScopes) Label() module.I18n { return nil }
func (p knownScopes) Get(_ context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	if !p.ids[id] {
		return nil, module.ErrNotFound
	}
	return &module.ScopeInfo{ID: id}, nil
}
func (p knownScopes) List(context.Context, string, int) ([]module.ScopeInfo, error) { return nil, nil }
func (p knownScopes) Condition(string, []uuid.UUID, int) (string, []any)            { return "", nil }

// B4.2: TokenScope gives the full ScopeRef of a scope-locked token (the kind is not stored on the token), and fails
// closed when the id is unknown or ambiguous.
func TestB42_TokenScope(t *testing.T) {
	cust, site, both, unknown := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s := NewService(nil, nil, nil)
	s.RegisterScope("inv", knownScopes{kind: "customer", ids: map[uuid.UUID]bool{cust: true, both: true}})
	s.RegisterScope("inv", knownScopes{kind: "site", ids: map[uuid.UUID]bool{site: true, both: true}})
	s.RegisterScope("other", knownScopes{kind: "customer", ids: map[uuid.UUID]bool{site: true}})
	ctxFor := func(mod string, id *uuid.UUID) context.Context {
		return auth.WithToken(context.Background(), &auth.TokenInfo{ID: uuid.New(), ScopeModule: mod, ScopeID: id})
	}
	if ref, ok := s.TokenScope(context.Background()); !ok || ref != nil {
		t.Fatalf("no token: %v %v", ref, ok)
	}
	if ref, ok := s.TokenScope(ctxFor("inv", nil)); !ok || ref != nil {
		t.Fatalf("unscoped token: %v %v", ref, ok)
	}
	if ref, ok := s.TokenScope(ctxFor("inv", &cust)); !ok || ref == nil || *ref != (module.ScopeRef{Module: "inv", Kind: "customer", ID: cust}) {
		t.Fatalf("customer: %v %v", ref, ok)
	}
	if ref, ok := s.TokenScope(ctxFor("inv", &site)); !ok || ref == nil || ref.Kind != "site" || ref.Module != "inv" {
		t.Fatalf("site (scope_module limits the lookup to inv): %v %v", ref, ok)
	}
	for name, ctx := range map[string]context.Context{
		"unknown id":        ctxFor("inv", &unknown),
		"ambiguous id":      ctxFor("inv", &both),
		"ambiguous modules": ctxFor("", &site),
	} {
		if ref, ok := s.TokenScope(ctx); ok || ref != nil {
			t.Fatalf("%s resolved: %v", name, ref)
		}
	}
}
