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
	m := New(Config{}, nil)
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
