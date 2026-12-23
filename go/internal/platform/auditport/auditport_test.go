package auditport

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

type inTxOnly struct{}

func (inTxOnly) InTx(context.Context, pgx.Tx, module.AuditEntry) error { return nil }

type full struct{ inTxOnly }

func (full) RecordOutcome(context.Context, string, module.AuditEntry) error { return nil }
func (full) RecordDenied(context.Context, string, *module.ScopeRef) error   { return nil }

func TestMissing(t *testing.T) {
	both := []string{"RecordOutcome", "RecordDenied"}
	for name, c := range map[string]struct {
		a    module.Audit
		want []string
	}{
		"nil":  {nil, both},
		"InTx": {inTxOnly{}, both},
		"full": {full{}, nil},
	} {
		if got := Missing(c.a); !slices.Equal(got, c.want) {
			t.Errorf("%s: Missing = %v, want %v", name, got, c.want)
		}
	}
	if _, ok := Outcome(full{}); !ok {
		t.Error("Outcome(full) = false")
	}
	if _, ok := Denied(inTxOnly{}); ok {
		t.Error("Denied(InTx only) = true")
	}
}
