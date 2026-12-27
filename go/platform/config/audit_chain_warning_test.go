package config

import (
	"errors"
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

// A set but empty audit.tamper_evidence refuses the start and names the key, strict or not; an absent key is none.
func TestAuditTamperEvidenceEmpty(t *testing.T) {
	const env = "WEBKIT_AUDIT_TAMPER_EVIDENCE"
	str := func(s string) *string { return &s }
	for _, tc := range []struct {
		name, yaml string
		env        *string
		refused    bool
	}{
		{name: "absent key"},
		{name: "empty yaml", yaml: `""`, refused: true},
		{name: "null yaml", yaml: "null", refused: true},
		{name: "empty env", env: str(""), refused: true},
		{name: "empty env over yaml none", yaml: "none", env: str(""), refused: true},
		{name: "empty env over yaml hash_chain", yaml: "hash_chain", env: str(""), refused: true},
		{name: "env over empty yaml", yaml: `""`, env: str("none")},
	} {
		for _, strict := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/strict=%v", tc.name, strict), func(t *testing.T) {
				t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=verify-full")
				t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
				t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "0123456789abcdef0123456789abcdef")
				t.Setenv("WEBKIT_CONFIG_STRICT", fmt.Sprint(strict))
				t.Setenv(env, "")
				if tc.env != nil {
					t.Setenv(env, *tc.env)
				} else if err := os.Unsetenv(env); err != nil { // t.Setenv restores it
					t.Fatal(err)
				}
				yml := "app: {name: Demo, base_url: \"https://x.example.com\"}\n"
				if tc.yaml != "" {
					yml += "audit: {tamper_evidence: " + tc.yaml + "}\n"
				}
				c := writeCfg(t, yml)
				err := c.Validate()
				if !tc.refused {
					if err != nil || c.Audit.TamperEvidence != "none" {
						t.Fatalf("want a start with the chain off, got %q, %v", c.Audit.TamperEvidence, err)
					}
					return
				}
				var verr *ValidationError
				if !errors.As(err, &verr) || len(verr.Problems) != 1 {
					t.Fatalf("want one problem, got %v", err)
				}
				for _, s := range []string{"audit.tamper_evidence", "empty", "none or hash_chain", "remove", env} {
					if !strings.Contains(verr.Problems[0], s) {
						t.Errorf("problem lacks %q: %q", s, verr.Problems[0])
					}
				}
			})
		}
	}
}
