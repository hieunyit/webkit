package errors

import (
	"context"
	"sync"
)

// Outcome remembers the problem a handler wrote through Write, so the router can audit a refused write after the
// handler returns (AUD-02, M1 gap #1). The router puts one in the request context (WithOutcome) for write methods;
// Write fills it; an audit writer that already recorded the denial itself calls MarkDeniedAudited so the router
// does not record it a second time.
type Outcome struct {
	mu      sync.Mutex
	err     *Error
	audited bool
}

type outcomeKey struct{}

// WithOutcome returns ctx carrying a fresh Outcome.
func WithOutcome(ctx context.Context) (context.Context, *Outcome) {
	o := &Outcome{}
	return context.WithValue(ctx, outcomeKey{}, o), o
}

func outcomeFrom(ctx context.Context) *Outcome {
	if ctx == nil {
		return nil
	}
	o, _ := ctx.Value(outcomeKey{}).(*Outcome)
	return o
}

// MarkDeniedAudited notes that the denial of this request is already in the audit trail (no-op without an Outcome).
func MarkDeniedAudited(ctx context.Context) {
	if o := outcomeFrom(ctx); o != nil {
		o.mu.Lock()
		o.audited = true
		o.mu.Unlock()
	}
}

func (o *Outcome) record(e *Error) {
	o.mu.Lock()
	o.err = e
	o.mu.Unlock()
}

// Written is the last problem written for the request (nil when none) and whether its denial was already audited.
func (o *Outcome) Written() (*Error, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.err, o.audited
}

// IsDenial reports whether e refuses the caller's right to act: permission_denied (403) or self_action_forbidden
// (IAM-09 anti self-escalation). These are the codes AUD-02 audits when a write is refused.
func IsDenial(e *Error) bool {
	return e != nil && (e.Code == CodePermissionDenied || e.Code == CodeSelfActionForbidden)
}
