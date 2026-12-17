package webkit

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/platform/config"
)

// COMPLIANCE v5 gap #2 (SEC-27): create-admin writes auth.admin_created with grants_super_admin=true, which the audit
// core counts as rbac.super_admin_granted. The CLI process serves no /metrics (the increment is never scraped):
// the audit row is the durable record, and the forwarder/alerting on audit covers it.
func TestN_2_CLICreateAdminAuditedAsSuperAdminGrant(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_DB_URL", dsn)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	label := metrics.SecurityEvents.WithLabelValues("rbac.super_admin_granted")
	before := n2Counter(label)
	email := fmt.Sprintf("n2-cli-%s@example.com", uuid.NewString()[:8])
	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull) // the command prints the invitation link
	err = app.RunCommand(context.Background(), "create-admin", []string{email})
	os.Stdout = stdout
	if err != nil {
		t.Fatal(err)
	}
	if d := n2Counter(label) - before; d != 1 {
		t.Fatalf("rbac.super_admin_granted counted %v", d)
	}
	pool := extPool(t)
	var grants string
	if err := pool.QueryRow(context.Background(), `SELECT coalesce(a.changes->>'grants_super_admin','') FROM core.audit_events a
		JOIN core.users u ON u.id = a.target_id WHERE a.action = 'auth.admin_created' AND u.email = $1`, email).Scan(&grants); err != nil || grants != "true" {
		t.Fatalf("audit row: %q %v", grants, err)
	}
}

func n2Counter(c interface{ Write(*dto.Metric) error }) float64 {
	var m dto.Metric
	if err := c.Write(&m); err != nil || m.Counter == nil {
		return 0
	}
	return m.Counter.GetValue()
}

func TestCLIAdminRejectsInvalidEmail(t *testing.T) {
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	app := New(cfg)
	for _, cmd := range []string{"create-admin", "reset-mfa"} {
		for _, bad := range []string{"admin@localhost", "admin", "   ", "a@b"} {
			if err := app.RunCommand(context.Background(), cmd, []string{bad}); err == nil || !strings.Contains(err.Error(), "invalid email") {
				t.Errorf("%s(%q): got %v, want invalid email error", cmd, bad, err)
			}
		}
	}
	if err := app.RunCommand(context.Background(), "create-admin", []string{"admin@example.com", "   "}); err == nil || !strings.Contains(err.Error(), "name") {
		t.Errorf("create-admin blank name: got %v, want name error", err)
	}
	// A flag is never taken as part of the name: --name alone has no name, an unknown flag is refused.
	for _, args := range [][]string{{"admin@example.com", "--name"}, {"admin@example.com", "--name="}} {
		if err := app.RunCommand(context.Background(), "create-admin", args); err == nil || !strings.Contains(err.Error(), "name must be") {
			t.Errorf("create-admin %q: got %v, want name error", args, err)
		}
	}
	if err := app.RunCommand(context.Background(), "create-admin", []string{"admin@example.com", "--full-name", "A"}); err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("create-admin unknown flag: got %v, want unknown flag error", err)
	}
}
