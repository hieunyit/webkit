package reports

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

type blockingRegistry struct {
	release  chan struct{}
	active   atomic.Int32
	exceeded atomic.Bool
}

func (*blockingRegistry) Catalog(context.Context) ([]module.DatasetSpec, error) { return nil, nil }
func (r *blockingRegistry) Query(ctx context.Context, id string, _ module.DatasetQuery) (*module.DatasetResult, error) {
	if r.active.Add(1) > 2 {
		r.exceeded.Store(true)
	}
	defer r.active.Add(-1)
	switch id {
	case "first":
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	case "missing":
		return nil, module.ErrNotFound
	case "last":
		close(r.release)
	}
	return &module.DatasetResult{Rows: [][]any{{id}}}, nil
}

func TestRunBoundsConcurrencyAndKeepsSourceOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reg := &blockingRegistry{release: make(chan struct{})}
	m := New()
	if err := m.Init(ctx, module.Deps{Datasets: reg}); err != nil {
		t.Fatal(err)
	}
	d := Definition{Sources: []Source{{DatasetID: "first"}, {DatasetID: "missing"}, {DatasetID: "last"}}}
	got, err := m.run(ctx, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reg.exceeded.Load() || len(got) != 3 || got[0].Rows[0][0] != "first" || got[1].Error == nil || got[1].Error.Code != "not_found" || got[2].Rows[0][0] != "last" {
		t.Fatalf("source order, error isolation or concurrency limit violated: %+v", got)
	}
}
