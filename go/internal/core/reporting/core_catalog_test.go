package reporting

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/hieunyit/webkit/contracts/core-api"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// TestCoreDatasetsMatchCatalog (plan v2 A8): contracts/core-api/catalog.yaml lists exactly the core datasets the
// reporting component registers, with the same required permissions and scoping, so the catalog cannot drift from
// what the registry enforces.
func TestCoreDatasetsMatchCatalog(t *testing.T) {
	cat := corecatalog.Default()
	provs := coreDatasets(newService())
	if len(provs) != len(cat.Datasets) {
		t.Fatalf("%d core datasets, %d in the catalog", len(provs), len(cat.Datasets))
	}
	for _, p := range provs {
		spec := p.Dataset()
		d, ok := cat.LookupDataset(spec.ID)
		if !ok {
			t.Errorf("%s is not in contracts/core-api/catalog.yaml", spec.ID)
			continue
		}
		if !slices.Equal(d.Permissions, spec.Permissions) || d.Scoped != spec.Scoped {
			t.Errorf("%s: catalog permissions %v scoped %v, provider %v scoped %v", spec.ID, d.Permissions, d.Scoped, spec.Permissions, spec.Scoped)
		}
	}
}

type pluginMod struct {
	module.Base
	manifest string
}

func (p pluginMod) Name() string     { return "rep" }
func (p pluginMod) Manifest() []byte { return []byte(p.manifest) }

// TestPluginDatasetsReadNeverExceedsActor (plan v2 A8, three checks): a plugin that is granted datasets_read for
// every core dataset (through the internal@2 reporting bundles) still gets, through the real registry, only what the
// current actor may see. An actor without audit:read gets a permission error for core.audit_daily and
// core.logins_daily and does not see them in the catalog; a dataset outside the plugin's datasets_read is not found
// even for an actor who holds the permission.
func TestPluginDatasetsReadNeverExceedsActor(t *testing.T) {
	m := plugins.New(plugins.Config{DevAutoApprove: true}, nil) // R-04: no snapshot here, so the first install must be dev-approved
	p, err := m.Register(pluginMod{manifest: `
id: rep
name: {vi: x, en: x}
version: 1.0.0
profile: internal@2
capabilities:
  use: [reporting.iam, reporting.security]
`})
	if err != nil {
		t.Fatal(err)
	}
	ctx := actorCtx()
	seal := func(az module.Authz) module.DatasetRegistry {
		s := newTestService(t, az, map[string][]module.DatasetProvider{"reporting": coreDatasets(newService())})
		return m.Seal(context.Background(), p.ID, module.Deps{Datasets: s}, nil).Datasets
	}
	ids := func(r module.DatasetRegistry) []string {
		c, err := r.Catalog(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range c {
			out = append(out, s.ID)
		}
		return out
	}
	// user:manage only: the iam dataset is visible, the security datasets (audit:read) are not
	r := seal(allow("user:manage"))
	if got := ids(r); !slices.Equal(got, []string{"core.users_by_status"}) {
		t.Fatalf("catalog for user:manage: %v", got)
	}
	var pe *module.PermissionError
	for _, id := range []string{"core.audit_daily", "core.logins_daily"} {
		if _, err := r.Query(ctx, id, module.DatasetQuery{}); !errors.As(err, &pe) || pe.Permission != "audit:read" {
			t.Errorf("%s without audit:read: %v", id, err)
		}
	}
	// system:manage holder: core.jobs is outside the plugin's datasets_read, so it is not found, not forbidden
	r = seal(allow("system:manage", "audit:read", "user:manage"))
	if _, err := r.Query(ctx, "core.jobs", module.DatasetQuery{}); !errors.Is(err, module.ErrNotFound) {
		t.Errorf("core.jobs outside datasets_read: %v", err)
	}
	if got := ids(r); !slices.Equal(got, []string{"core.audit_daily", "core.logins_daily", "core.users_by_status"}) {
		t.Fatalf("catalog for the full holder: %v", got)
	}
	// no actor: refused whatever the plugin holds
	if _, err := r.Query(context.Background(), "core.users_by_status", module.DatasetQuery{}); !errors.As(err, &pe) {
		t.Errorf("no actor: %v", err)
	}
}
