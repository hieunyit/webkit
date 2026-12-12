package reporting

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

type fakeProv struct {
	spec  module.DatasetSpec
	calls atomic.Int32
	fn    func(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error)
}

func (f *fakeProv) Dataset() module.DatasetSpec { return f.spec }
func (f *fakeProv) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	f.calls.Add(1)
	if f.fn != nil {
		return f.fn(ctx, q)
	}
	return &module.DatasetResult{Columns: f.spec.Columns(q), Rows: [][]any{}}, nil
}

func spec(id string, perms ...string) module.DatasetSpec {
	return module.DatasetSpec{ID: id, Title: module.I18n{"vi": id, "en": id},
		Metrics:    []module.DatasetMetric{{Name: "count", Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{{Name: "kind", Type: module.DatasetString}}, Permissions: perms}
}

// fakeAuthz: permissions held system-wide, plus scope ids on which every permission is held (like testkit.Authz,
// which this package cannot import: testkit -> webkit -> reporting).
type fakeAuthz struct {
	global map[string]bool
	scopes []uuid.UUID
}

func allow(perms ...string) fakeAuthz {
	g := map[string]bool{}
	for _, p := range perms {
		g[p] = true
	}
	return fakeAuthz{global: g}
}

func allowScopes(ids ...uuid.UUID) fakeAuthz {
	return fakeAuthz{global: map[string]bool{}, scopes: ids}
}

func (a fakeAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	if a.global[perm] || (scope != nil && slices.Contains(a.scopes, scope.ID)) {
		return nil
	}
	return &module.PermissionError{Permission: perm}
}

func (a fakeAuthz) HasAnyScopePermission(_ context.Context, perm string) (bool, error) {
	return a.global[perm] || len(a.scopes) > 0, nil
}

func (a fakeAuthz) ScopeFilter(_ context.Context, perm, _ string) (module.ScopeSet, error) {
	if a.global[perm] {
		return module.ScopeSet{All: true}, nil
	}
	return module.ScopeSet{IDs: a.scopes}, nil
}

type gate map[string]bool // plugin id -> active

func (g gate) IsPlugin(m string) bool { _, ok := g[m]; return ok }
func (g gate) Active(m string) bool   { a, ok := g[m]; return !ok || a }
func (g gate) State(string) string    { return "" }

func newTestService(t *testing.T, az module.Authz, provs map[string][]module.DatasetProvider) *Service {
	t.Helper()
	s := newService()
	s.Authz = az
	s.Plugins = gate{"inv": true, "off": false}
	for mod, ps := range provs {
		if err := s.register(mod, mod == "inv" || mod == "off", ps); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func actorCtx() context.Context {
	return module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
}

// TestR_2_RegistryAuthz: the registry checks the dataset permissions for the current actor, hides datasets of
// disabled plugins, refuses calls without an actor, and a scoped dataset admits scope holders only.
func TestR_2_RegistryAuthz(t *testing.T) {
	scoped := spec("inv.resources", "resource:read")
	scoped.Scoped = true
	provs := map[string][]module.DatasetProvider{
		"inv": {&fakeProv{spec: scoped}},
		"off": {&fakeProv{spec: spec("off.items", "x:read")}},
		"hr":  {&fakeProv{spec: spec("hr.salaries", "hr:read")}},
	}
	s := newTestService(t, allow("x:read"), provs)
	ctx := actorCtx()
	cat, _ := s.Catalog(ctx)
	if len(cat) != 0 {
		t.Fatalf("catalog must be empty (no permission, plugin off): %+v", cat)
	}
	var pe *module.PermissionError
	if _, err := s.Query(ctx, "hr.salaries", module.DatasetQuery{}); !errors.As(err, &pe) || pe.Permission != "hr:read" {
		t.Fatalf("want permission error, got %v", err)
	}
	if _, err := s.Query(ctx, "off.items", module.DatasetQuery{}); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("a disabled plugin's dataset is not found: %v", err)
	}
	if _, err := s.Query(context.Background(), "hr.salaries", module.DatasetQuery{}); !errors.As(err, &pe) {
		t.Fatalf("no actor must be refused: %v", err)
	}
	// scope holder: the scoped dataset is visible and queryable; the unscoped one is not.
	s = newTestService(t, allowScopes(uuid.New()), provs)
	cat, _ = s.Catalog(ctx)
	if len(cat) != 1 || cat[0].ID != "inv.resources" {
		t.Fatalf("scope holder catalog: %+v", cat)
	}
	if _, err := s.Query(ctx, "inv.resources", module.DatasetQuery{GroupBy: []string{"kind"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Query(ctx, "hr.salaries", module.DatasetQuery{}); !errors.As(err, &pe) {
		t.Fatalf("unscoped dataset needs the permission system-wide: %v", err)
	}
}

// TestR_2_RegistryContract: the provider's result must match the query (no extra column such as an e-mail), a
// panicking or slow provider is contained, row-level output needs the stronger permission, and results are cached
// per actor only for system-wide holders.
func TestR_2_RegistryContract(t *testing.T) {
	leak := &fakeProv{spec: spec("hr.leak", "hr:read"), fn: func(_ context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
		return &module.DatasetResult{Columns: []module.DatasetColumn{{Name: "email", Type: module.DatasetString, Role: "dimension"}},
			Rows: [][]any{{"alice@example.com"}}}, nil
	}}
	panics := &fakeProv{spec: spec("hr.panic", "hr:read"), fn: func(context.Context, module.DatasetQuery) (*module.DatasetResult, error) {
		panic("boom")
	}}
	slowSpec := spec("hr.slow", "hr:read")
	slowSpec.Timeout = 50 * time.Millisecond
	slow := &fakeProv{spec: slowSpec, fn: func(ctx context.Context, _ module.DatasetQuery) (*module.DatasetResult, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rowSpec := spec("hr.rows", "hr:read")
	rowSpec.RowLevelPermission = "hr:export"
	rows := &fakeProv{spec: rowSpec}
	cached := &fakeProv{spec: spec("hr.cached", "hr:read")}
	s := newTestService(t, allow("hr:read"), map[string][]module.DatasetProvider{"hr": {leak, panics, slow, rows, cached}})
	ctx := actorCtx()
	for _, id := range []string{"hr.leak", "hr.panic"} {
		if _, err := s.Query(ctx, id, module.DatasetQuery{}); !apierr.HasCode(err, "internal") {
			t.Fatalf("%s: want internal error, got %v", id, err)
		}
	}
	if _, err := s.Query(ctx, "hr.slow", module.DatasetQuery{}); !apierr.HasCode(err, "unavailable") {
		t.Fatalf("timeout: %v", err)
	}
	var pe *module.PermissionError
	if _, err := s.Query(ctx, "hr.rows", module.DatasetQuery{RowLevel: true}); !errors.As(err, &pe) || pe.Permission != "hr:export" {
		t.Fatalf("row-level needs hr:export: %v", err)
	}
	for range 3 {
		if _, err := s.Query(ctx, "hr.cached", module.DatasetQuery{GroupBy: []string{"kind"}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := cached.calls.Load(); n != 1 {
		t.Fatalf("same actor + query within the TTL: 1 provider call, got %d", n)
	}
	if _, err := s.Query(actorCtx(), "hr.cached", module.DatasetQuery{GroupBy: []string{"kind"}}); err != nil || cached.calls.Load() != 2 {
		t.Fatalf("another actor never reads the cache: %v calls=%d", err, cached.calls.Load())
	}
	sc := spec("inv.resources", "resource:read")
	sc.Scoped = true
	scopedProv := &fakeProv{spec: sc}
	s = newTestService(t, allowScopes(uuid.New()), map[string][]module.DatasetProvider{"inv": {scopedProv}})
	for range 2 {
		_, _ = s.Query(ctx, "inv.resources", module.DatasetQuery{})
	}
	if scopedProv.calls.Load() != 2 {
		t.Fatal("a scope-limited actor's results must never be cached")
	}
}

func TestR_2_RegisterRules(t *testing.T) {
	s := newService()
	if err := s.register("hr", false, []module.DatasetProvider{&fakeProv{spec: spec("other.x", "hr:read")}}); err == nil {
		t.Fatal("a module dataset must be named <module>.<name>")
	}
	if err := s.register("inv", true, []module.DatasetProvider{&fakeProv{spec: spec("bad", "x")}}); err != nil || len(s.byID) != 0 {
		t.Fatalf("an invalid plugin dataset is skipped, not fatal: %v", err)
	}
	for _, p := range coreDatasets(s) {
		if err := p.Dataset().Validate(); err != nil {
			t.Fatal(err)
		}
	}
}
