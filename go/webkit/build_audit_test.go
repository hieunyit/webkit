package webkit

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// inTxAudit is a decorator that forwards InTx only, hiding RecordOutcome/RecordDenied of the wrapped service.
type inTxAudit struct{ next module.Audit }

func (a inTxAudit) InTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	return a.next.InTx(ctx, tx, e)
}

type wrapAudit struct{ module.Base }

func (wrapAudit) Name() string { return "wrapaudit" }
func (wrapAudit) Provide(d *module.Deps) error {
	d.Audit = inTxAudit{d.Audit}
	return nil
}

const auditWarn = "audit cannot record denied or failed outcomes"

func TestBuildAuditRecorder(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "build-audit-test-key-0123456789abcdef")
	buildLog := func(core ...module.Module) (string, error) {
		var buf bytes.Buffer
		a := New(&config.Config{}).UseCore(core...)
		a.SetLogger(slog.New(slog.NewJSONHandler(&buf, nil)))
		err := a.Build(context.Background())
		return buf.String(), err
	}
	t.Run("core audit", func(t *testing.T) {
		out, err := buildLog(audit.Component())
		if err != nil || strings.Contains(out, auditWarn) {
			t.Fatalf("err=%v log=%s", err, out)
		}
	})
	t.Run("decorated audit fails Build", func(t *testing.T) {
		_, err := buildLog(audit.Component(), wrapAudit{})
		if err == nil || !strings.Contains(err.Error(), "RecordOutcome") || !strings.Contains(err.Error(), "RecordDenied") {
			t.Fatalf("err = %v, want both missing methods named", err)
		}
	})
	t.Run("no audit component warns once", func(t *testing.T) {
		out, err := buildLog()
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(out, auditWarn); n != 1 {
			t.Fatalf("warn lines = %d: %s", n, out)
		}
	})
}
