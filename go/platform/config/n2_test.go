package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestN2_OPS03_MigrateOnStartDefaultsFalse: the binary does not migrate at boot unless asked (Helm runs a Job);
// WEBKIT_MIGRATE_ON_START / webkit.yaml turn it on for dev. The repo's dev webkit.yaml sets it explicitly.
func TestN2_OPS03_MigrateOnStartDefaultsFalse(t *testing.T) {
	p := filepath.Join(t.TempDir(), "w.yaml")
	_ = os.WriteFile(p, []byte("app:\n  name: X\n  base_url: http://x\n"), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Migrate.OnStart || c.Bool("migrate.on_start", false) {
		t.Fatal("migrate.on_start must default to false")
	}
	if c.Policies.UnusedTokenDays != 90 {
		t.Fatalf("policies.unused_token_days default = %d, want 90", c.Policies.UnusedTokenDays)
	}
	t.Setenv("WEBKIT_MIGRATE_ON_START", "true")
	t.Setenv("WEBKIT_POLICIES_UNUSED_TOKEN_DAYS", "30")
	if c, _ = Load(p); !c.Migrate.OnStart || c.Policies.UnusedTokenDays != 30 {
		t.Fatalf("env override: on_start=%v unused=%d", c.Migrate.OnStart, c.Policies.UnusedTokenDays)
	}
	t.Setenv("WEBKIT_POLICIES_UNUSED_TOKEN_DAYS", "-1")
	if c, _ = Load(p); c.Validate() == nil || !strings.Contains(c.Validate().Error(), "unused_token_days") {
		t.Fatal("negative unused_token_days must fail validation")
	}
	dev, err := os.ReadFile("../../../webkit.yaml")
	if err != nil || !strings.Contains(string(dev), "on_start: true") {
		t.Fatal("dev webkit.yaml must enable migrate.on_start explicitly")
	}
}
