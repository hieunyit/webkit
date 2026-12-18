package moduletest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// Datasets is an in-memory module.DatasetRegistry: the datasets a plugin's code queries through Deps.Datasets, with
// the answers you give. It follows the rules the core registry applies: an unknown or hidden id is ErrNotFound, a
// query is checked against the spec (module.DatasetSpec.Normalize, so a bad metric is a *module.DatasetQueryError),
// and a spec whose permission is denied is a *module.PermissionError.
type Datasets struct {
	mu     sync.Mutex
	items  map[string]datasetItem
	denied []string
	caps   *Capabilities
	now    func() time.Time
	calls  []string
}

type datasetItem struct {
	spec module.DatasetSpec
	fn   func(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error)
}

// NewDatasets returns an empty registry; with caps set, only the ids caps approves under "datasets_read:<id>" are
// visible (as for a plugin), otherwise every added dataset is.
func NewDatasets(caps *Capabilities) *Datasets {
	return &Datasets{items: map[string]datasetItem{}, caps: caps, now: time.Now}
}

// SetClock sets the clock Normalize resolves default date ranges with.
func (d *Datasets) SetClock(now func() time.Time) { d.mu.Lock(); d.now = now; d.mu.Unlock() }

// Add registers a dataset answered by fn (nil answers an empty result). An invalid spec is an error.
func (d *Datasets) Add(spec module.DatasetSpec, fn func(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error)) error {
	if err := spec.Validate(); err != nil {
		return fmt.Errorf("moduletest: dataset %q: %w", spec.ID, err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.items[spec.ID] = datasetItem{spec: spec, fn: fn}
	return nil
}

// AddProvider registers a module.DatasetProvider (the module's own, to test its Query end to end).
func (d *Datasets) AddProvider(p module.DatasetProvider) error { return d.Add(p.Dataset(), p.Query) }

// Deny makes the datasets that require one of the permissions refuse the actor (PermissionError, hidden in Catalog).
func (d *Datasets) Deny(permissions ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.denied = append(d.denied, permissions...)
}

// Queried returns the ids queried so far, in order.
func (d *Datasets) Queried() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

func (d *Datasets) visible(id string) bool { return d.caps == nil || d.caps.Has("datasets_read:"+id) }

func (d *Datasets) refusing(s module.DatasetSpec) string {
	for _, p := range s.Permissions {
		if slices.Contains(d.denied, p) {
			return p
		}
	}
	return ""
}

// Catalog implements module.DatasetRegistry.
func (d *Datasets) Catalog(context.Context) ([]module.DatasetSpec, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []module.DatasetSpec{}
	for id, it := range d.items {
		if d.visible(id) && d.refusing(it.spec) == "" {
			out = append(out, it.spec)
		}
	}
	slices.SortFunc(out, func(a, b module.DatasetSpec) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	return out, nil
}

// Query implements module.DatasetRegistry.
func (d *Datasets) Query(ctx context.Context, id string, q module.DatasetQuery) (*module.DatasetResult, error) {
	d.mu.Lock()
	it, ok := d.items[id]
	now := d.now
	if ok && d.visible(id) {
		d.calls = append(d.calls, id)
	}
	perm := ""
	if ok {
		perm = d.refusing(it.spec)
	}
	d.mu.Unlock()
	if !ok || !d.visible(id) {
		return nil, fmt.Errorf("dataset %q: %w", id, module.ErrNotFound)
	}
	if perm != "" {
		return nil, &module.PermissionError{Permission: perm}
	}
	nq, err := it.spec.Normalize(q, now())
	if err != nil {
		return nil, err
	}
	if it.fn == nil {
		return &module.DatasetResult{Columns: it.spec.Columns(nq), Rows: [][]any{}}, nil
	}
	return it.fn(ctx, nq)
}
