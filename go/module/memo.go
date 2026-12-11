package module

import (
	"context"
	"sync"
)

// RequestMemo is a per-request memo for authorization results (PERF G6b). It lives in the request context only:
// the auth middleware creates a fresh one for every request, so nothing is cached across requests and a
// permission change is visible from the next request. Writers that change bindings call Reset.
type RequestMemo struct {
	mu sync.Mutex
	m  map[any]any
}

type memoKey struct{}

// WithRequestMemo returns ctx carrying a new, empty memo.
func WithRequestMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, memoKey{}, &RequestMemo{})
}

// RequestMemoFrom returns the memo of the current request, or nil (callers then skip memoization).
func RequestMemoFrom(ctx context.Context) *RequestMemo {
	m, _ := ctx.Value(memoKey{}).(*RequestMemo)
	return m
}

// Get returns the value stored under key.
func (m *RequestMemo) Get(key any) (any, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[key]
	return v, ok
}

// Set stores v under key.
func (m *RequestMemo) Set(key, v any) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[any]any{}
	}
	m.m[key] = v
}

// Reset drops every memoized result (call after changing bindings/roles inside a request).
func (m *RequestMemo) Reset() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.m = nil
	m.mu.Unlock()
}
