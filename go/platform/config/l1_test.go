package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// L1 (X4): Section.Decode reads keys that exist only in env (no YAML placeholder), converts env strings to the field
// type, maps nested structs to dotted keys and stays strict on unknown YAML keys.
func TestL_X4_SectionDecodeEnvOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "webkit.yaml")
	if err := os.WriteFile(path, []byte("modules:\n  billing:\n    currency: VND\n    limit: 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBKIT_MODULES_BILLING_LIMIT", "7")
	t.Setenv("WEBKIT_MODULES_BILLING_ENABLED", "true")
	t.Setenv("WEBKIT_MODULES_BILLING_TIMEOUT", "45s")
	t.Setenv("WEBKIT_MODULES_BILLING_TAGS", "a, b")
	t.Setenv("WEBKIT_MODULES_BILLING_GATEWAY_URL", "https://pay.example")
	var c struct {
		Currency string        `json:"currency"`
		Limit    int           `json:"limit"`
		Enabled  bool          `json:"enabled"`
		Timeout  time.Duration `json:"timeout"`
		Tags     []string      `json:"tags"`
		Gateway  struct {
			URL string `json:"url"`
		} `json:"gateway"`
	}
	if err := cfg.Section("billing").Decode(&c); err != nil {
		t.Fatal(err)
	}
	if c.Currency != "VND" || c.Limit != 7 || !c.Enabled || c.Timeout != 45*time.Second || len(c.Tags) != 2 || c.Tags[1] != "b" || c.Gateway.URL != "https://pay.example" {
		t.Fatalf("%+v", c)
	}
	var strict struct {
		Currency string `json:"currency"`
	}
	if err := cfg.Section("billing").Decode(&strict); err == nil {
		t.Fatal("unknown yaml key (limit) must be rejected")
	}
	if keys := cfg.Section("billing").Keys(); len(keys) != 2 || keys[0] != "currency" {
		t.Fatal(keys)
	}
}
