package plugins

import (
	"context"
	"errors"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

type datasetsStub struct{ queried []string }

func (s *datasetsStub) Catalog(context.Context) ([]module.DatasetSpec, error) {
	return []module.DatasetSpec{{ID: "core.users_by_status"}, {ID: "inventory.resources"}, {ID: "hr.salaries"}}, nil
}
func (s *datasetsStub) Query(_ context.Context, id string, _ module.DatasetQuery) (*module.DatasetResult, error) {
	s.queried = append(s.queried, id)
	return &module.DatasetResult{}, nil
}

// TestR_2_SealedDatasets: a plugin's Deps.Datasets lists and queries only the ids its approved
// capabilities.datasets_read covers; any other id is ErrNotFound before the registry runs it.
func TestR_2_SealedDatasets(t *testing.T) {
	m := New(Config{DevAutoApprove: true}, nil) // R-04: memory-only harness, first install approved from the manifest
	p, err := m.Register(&fakeMod{name: "rep", manifest: `
id: rep
name: {vi: x, en: x}
version: 1.0.0
capabilities:
  datasets_read: ["core.*", "inventory.resources"]
`})
	if err != nil {
		t.Fatal(err)
	}
	stub := &datasetsStub{}
	d := m.Seal(context.Background(), p.ID, module.Deps{Datasets: stub}, nil)
	cat, _ := d.Datasets.Catalog(context.Background())
	if len(cat) != 2 || cat[0].ID != "core.users_by_status" || cat[1].ID != "inventory.resources" {
		t.Fatalf("catalog: %+v", cat)
	}
	if _, err := d.Datasets.Query(context.Background(), "hr.salaries", module.DatasetQuery{}); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("undeclared dataset: %v", err)
	}
	if _, err := d.Datasets.Query(context.Background(), "inventory.resources", module.DatasetQuery{}); err != nil || len(stub.queried) != 1 {
		t.Fatalf("declared dataset: %v %v", err, stub.queried)
	}
}

// TestA1_SealedCapabilities: Deps.Capabilities of a plugin answers from the approved (effective) capabilities and
// follows an approval or a narrowing on the next call.
func TestA1_SealedCapabilities(t *testing.T) {
	m := New(Config{DevAutoApprove: true}, nil) // R-04: memory-only harness, first install approved from the manifest
	p, err := m.Register(&fakeMod{name: "capp", manifest: `
id: capp
name: {vi: x, en: x}
version: 1.0.0
capabilities:
  core_read: [users_directory, groups_public]
`})
	if err != nil {
		t.Fatal(err)
	}
	d := m.Seal(context.Background(), p.ID, module.Deps{}, nil)
	if !d.Capabilities.Has(module.CapUsersDirectory) || d.Capabilities.Has(module.CapGroupMembers) {
		t.Fatal("manifest capabilities (no approval row, no database): wrong answer")
	}
	// approval narrowed to groups_public: the manifest's users_directory is no longer held
	m.mu.Lock()
	m.rows = map[string]Row{p.ID: {ID: p.ID, ApprovedHash: "other", Approved: []byte(`{"core_read":["groups_public"]}`)}}
	m.mu.Unlock()
	if d.Capabilities.Has(module.CapUsersDirectory) || d.Capabilities.Require(module.CapUsersDirectory) == nil {
		t.Fatal("narrowed approval still holds users_directory")
	}
	if err := d.Capabilities.Require(module.CapGroupsPublic); err != nil {
		t.Fatalf("approved view refused: %v", err)
	}
	// a plugin the manager does not know holds nothing
	if m.Seal(context.Background(), "ghost", module.Deps{}, nil).Capabilities.Has(module.CapGroupsPublic) {
		t.Fatal("unknown plugin holds a capability")
	}
}
