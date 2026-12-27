package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Production without a chosen audit.tamper_evidence warns that the hash chain is off; the warning never refuses the
// start, config.strict included, and every other combination is silent.
func TestAuditChainWarning(t *testing.T) {
	const marker = "config audit.tamper_evidence: "
	sources := []struct{ name, yaml, env string }{
		{name: "unset"},
		{name: "yaml none", yaml: "none"},
		{name: "yaml hash_chain", yaml: "hash_chain"},
		{name: "env none", env: "none"},
		{name: "env hash_chain", env: "hash_chain"},
	}
	for _, deployEnv := range []string{"production", "prod", "", "staging", "test", "dev"} {
		production := deployEnv == "production" || deployEnv == "prod" || deployEnv == ""
		for _, src := range sources {
			for _, strict := range []bool{true, false} {
				t.Run(fmt.Sprintf("deploy_env=%q/%s/strict=%v", deployEnv, src.name, strict), func(t *testing.T) {
					t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=verify-full")
					t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
					t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "0123456789abcdef0123456789abcdef")
					t.Setenv("WEBKIT_CONFIG_STRICT", fmt.Sprint(strict))
					t.Setenv("WEBKIT_AUDIT_TAMPER_EVIDENCE", src.env)
					if src.env == "" {
						if err := os.Unsetenv("WEBKIT_AUDIT_TAMPER_EVIDENCE"); err != nil { // t.Setenv restores it
							t.Fatal(err)
						}
					}
					yml := fmt.Sprintf("app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: %q}\n", deployEnv)
					if src.yaml != "" {
						yml += "audit: {tamper_evidence: " + src.yaml + "}\n"
					}
					c := writeCfg(t, yml)
					out := captureDefaultLog(t)
					if err := c.Validate(); err != nil {
						t.Fatalf("must start: %v", err)
					}
					want := 0
					if production && src.name == "unset" {
						want = 1
					}
					if got := strings.Count(out.String(), marker); got != want {
						t.Fatalf("warned %d times, want %d: %q", got, want, out.String())
					}
					if want == 1 {
						for _, s := range []string{"level=WARN", "hash_chain", "WEBKIT_KEYS_AUDIT_HMAC", "audit.tamper_evidence: none"} {
							if !strings.Contains(out.String(), s) {
								t.Errorf("warning lacks %q: %q", s, out.String())
							}
						}
					}
					if got := c.Warnings(); len(got) != 0 { // config.strict refuses what this lists
						t.Fatalf("Warnings() = %v", got)
					}
				})
			}
		}
	}
}

// A strict start refused for another problem does not list the hash chain advice among its errors.
func TestAuditChainWarningIsNotAStrictError(t *testing.T) {
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=verify-full")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
	c := writeCfg(t, "app: {name: Demo, base_url: \"https://x.example.com\"}\nnope: 1\n")
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "nope") || strings.Contains(err.Error(), "tamper_evidence") {
		t.Fatalf("want only the unknown key, got %v", err)
	}
}
