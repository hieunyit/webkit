package rbac

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

type l1Batch struct{ gets, batches int }

func (p *l1Batch) Kind() string       { return "customer" }
func (p *l1Batch) Label() module.I18n { return nil }
func (p *l1Batch) Get(_ context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	p.gets++
	return &module.ScopeInfo{ID: id, Name: "one"}, nil
}
func (p *l1Batch) List(context.Context, string, int) ([]module.ScopeInfo, error) { return nil, nil }
func (p *l1Batch) Condition(string, []uuid.UUID, int) (string, []any)            { return "", nil }
func (p *l1Batch) BatchGet(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*module.ScopeInfo, error) {
	p.batches++
	out := map[uuid.UUID]*module.ScopeInfo{}
	for _, id := range ids {
		out[id] = &module.ScopeInfo{ID: id, Name: "n-" + id.String()[:4], Path: "p"}
	}
	return out, nil
}

// L1 (D1): naming the scopes of a page of bindings costs one BatchGet per scope kind, not one Get per binding.
func TestL_D1_NameScopesUsesBatchGet(t *testing.T) {
	s := NewService(nil, nil, nil)
	p := &l1Batch{}
	s.RegisterScope("inv", p)
	a, b := uuid.New(), uuid.New()
	views := []*ScopeRefView{{Module: "inv", Type: "customer", ID: a}, {Module: "inv", Type: "customer", ID: b}, nil,
		{Module: "inv", Type: "customer", ID: a}, {Module: "other", Type: "x", ID: b}}
	s.nameScopes(context.Background(), views)
	if p.batches != 1 || p.gets != 0 {
		t.Fatalf("batches=%d gets=%d", p.batches, p.gets)
	}
	if views[0].Name != "n-"+a.String()[:4] || views[3].Name != views[0].Name || views[1].Path != "p" || views[4].Name != "" {
		t.Fatalf("%+v %+v %+v", views[0], views[1], views[4])
	}
}
