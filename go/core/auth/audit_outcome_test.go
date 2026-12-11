package auth

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

type outcomeRec struct {
	results []string
	entries []module.AuditEntry
}

func (o *outcomeRec) InTx(context.Context, pgx.Tx, module.AuditEntry) error { return nil }
func (o *outcomeRec) RecordOutcome(ctx context.Context, result string, e module.AuditEntry) error {
	o.results = append(o.results, result)
	o.entries = append(o.entries, e)
	return nil
}

// AUD-02: failed login (known and unknown account) is audited with result=failure.
func TestAUD02_LoginFailureIsAudited(t *testing.T) {
	f := newFixture(t)
	f.user(t, "a@x.vn", "active")
	rec := &outcomeRec{}
	f.s.Audit = rec
	_, _, _ = f.s.Login(f.ctx, "a@x.vn", "wrong-wrong-wrong", ReqMeta{IP: "198.51.100.9", UserAgent: "UA/9"})
	_, _, _ = f.s.Login(f.ctx, "ghost@x.vn", "wrong-wrong-wrong", ReqMeta{IP: "198.51.100.10"})
	if len(rec.entries) != 2 {
		t.Fatalf("want 2 failure audit entries, got %d", len(rec.entries))
	}
	for i, e := range rec.entries {
		if e.Action != "auth.login_failed" || rec.results[i] != "failure" {
			t.Fatalf("entry %d: %+v result=%s", i, e, rec.results[i])
		}
	}
}
