// Package auditport names the optional capabilities the framework needs from Deps.Audit on top of module.Audit:
// entries written in their own transaction for events that have no business transaction to join (AUD-02). They are
// not part of module.Audit because plugin code never calls them. App.Build refuses a Deps.Audit that lacks them
// when the core audit component is present, so a decorator cannot silently switch this auditing off.
//
// deferred.go holds the batch context values (batch_id, deferred appends) shared by the core audit service and the
// public batch package.
package auditport

import (
	"context"

	"github.com/hieunyit/webkit/go/module"
)

// OutcomeRecorder writes one audit entry with result (success, failure, denied) in its own transaction.
type OutcomeRecorder interface {
	RecordOutcome(ctx context.Context, result string, e module.AuditEntry) error
}

// DeniedRecorder records a permission_denied outcome for the actor in ctx.
type DeniedRecorder interface {
	RecordDenied(ctx context.Context, perm string, scope *module.ScopeRef) error
}

// Outcome returns a as an OutcomeRecorder.
func Outcome(a module.Audit) (OutcomeRecorder, bool) {
	r, ok := a.(OutcomeRecorder)
	return r, ok
}

type outcomeKey struct{}

// WithOutcomeRecorder carries the core audit service's OutcomeRecorder in ctx. The router sets it on every audited
// write so framework code running on behalf of a module whose Deps.Audit forwards InTx only (an isolated plugin)
// can still record refusals in their own transaction (B7-K). The key is unexported in an internal package: plugin
// code cannot read it.
func WithOutcomeRecorder(ctx context.Context, r OutcomeRecorder) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, outcomeKey{}, r)
}

// OutcomeRecorderFrom returns the recorder set by WithOutcomeRecorder.
func OutcomeRecorderFrom(ctx context.Context) (OutcomeRecorder, bool) {
	r, ok := ctx.Value(outcomeKey{}).(OutcomeRecorder)
	return r, ok
}

// Denied returns a as a DeniedRecorder.
func Denied(a module.Audit) (DeniedRecorder, bool) {
	r, ok := a.(DeniedRecorder)
	return r, ok
}

// Missing lists the methods of the recorder interfaces that a does not implement (all of them for a nil a).
func Missing(a module.Audit) []string {
	var out []string
	if _, ok := Outcome(a); !ok {
		out = append(out, "RecordOutcome")
	}
	if _, ok := Denied(a); !ok {
		out = append(out, "RecordDenied")
	}
	return out
}
