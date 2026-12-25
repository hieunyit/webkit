package module

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

type l1Scopes struct {
	gets, batches int
	known         map[uuid.UUID]bool
}

func (p *l1Scopes) Kind() string { return "customer" }
func (p *l1Scopes) Label() I18n  { return nil }
func (p *l1Scopes) Get(_ context.Context, id uuid.UUID) (*ScopeInfo, error) {
	p.gets++
	if !p.known[id] {
		return nil, ErrNotFound
	}
	return &ScopeInfo{ID: id, Name: id.String()[:4]}, nil
}
func (p *l1Scopes) List(context.Context, string, int) ([]ScopeInfo, error) { return nil, nil }
func (p *l1Scopes) Condition(string, []uuid.UUID, int) (string, []any)     { return "", nil }

type l1BatchScopes struct{ *l1Scopes }

func (p l1BatchScopes) BatchGet(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*ScopeInfo, error) {
	p.batches++
	out := map[uuid.UUID]*ScopeInfo{}
	for _, id := range ids {
		if p.known[id] {
			out[id] = &ScopeInfo{ID: id}
		}
	}
	return out, nil
}

// L1 (D1): GetScopes uses BatchGet when available, else one Get per distinct id, skipping unknown ids.
func TestL_D1_GetScopesBatchAndFallback(t *testing.T) {
	a, b, missing := uuid.New(), uuid.New(), uuid.New()
	base := &l1Scopes{known: map[uuid.UUID]bool{a: true, b: true}}
	got, err := GetScopes(context.Background(), base, []uuid.UUID{a, b, a, missing})
	if err != nil || len(got) != 2 || base.gets != 3 {
		t.Fatalf("fallback: %v %v gets=%d", got, err, base.gets)
	}
	bp := l1BatchScopes{&l1Scopes{known: map[uuid.UUID]bool{a: true}}}
	got, err = GetScopes(context.Background(), bp, []uuid.UUID{a, b})
	if err != nil || len(got) != 1 || bp.batches != 1 || bp.gets != 0 {
		t.Fatalf("batch: %v %v batches=%d gets=%d", got, err, bp.batches, bp.gets)
	}
}

// L1 (X1): service lookups on a nil registry fail with ErrServicesNotReady instead of panicking.
func TestL_X1_GetServiceNilRegistry(t *testing.T) {
	if _, err := GetService[int](nil, "x"); err == nil {
		t.Fatal("expected error")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("MustService must panic")
		}
	}()
	MustService[int](nil, "x")
}
