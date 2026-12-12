// Package listrows carries the number of rows a list handler actually returned back to the middleware that asked for
// it (PLT-06/A64: the 20,000 records/hour bulk-read alert counts real rows, not the requested page_size).
//
// The middleware puts a Sink in the request context with With; list helpers (pagination.ServeList) call Report with
// len(items). A handler that never reports leaves the sink unset, and the middleware falls back to other means.
package listrows

import (
	"context"
	"sync/atomic"
)

// Sink accumulates reported rows for one request.
type Sink struct {
	n        atomic.Int64
	reported atomic.Bool
}

type ctxKey struct{}

// With returns ctx carrying a fresh Sink, and the Sink.
func With(ctx context.Context) (context.Context, *Sink) {
	s := &Sink{}
	return context.WithValue(ctx, ctxKey{}, s), s
}

// Report adds n returned rows to the request's Sink; it is a no-op when no middleware asked (no Sink in ctx).
func Report(ctx context.Context, n int) {
	if s, ok := ctx.Value(ctxKey{}).(*Sink); ok && s != nil {
		s.n.Add(int64(n))
		s.reported.Store(true)
	}
}

// Rows returns the reported total and whether any handler reported at all.
func (s *Sink) Rows() (int, bool) {
	if s == nil {
		return 0, false
	}
	return int(s.n.Load()), s.reported.Load()
}
