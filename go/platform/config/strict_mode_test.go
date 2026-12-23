package config

import (
	"strings"
	"testing"
)

// COR-08: config.strict=true turns every COR-07 warning into a start error listing all of them; strict=false only logs.
func TestCOR08_StrictFailsOnEveryWarning(t *testing.T) {
	const short = "s3cr3t!8"
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=disable")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", short)
	t.Setenv("WEBKIT_POLICIES_SESSION_IDLE", "half an hour")
	yml := `app: {name: Demo, base_url: "http://localhost:8080", deploy_env: dev}
http:
  max_body_byte: 10
limits:
  import_max_rows: abc
seed:
  roles: admin
`
	for _, strict := range []string{"true", "false"} {
		t.Run("strict="+strict, func(t *testing.T) {
			t.Setenv("WEBKIT_CONFIG_STRICT", strict)
			c := writeCfg(t, yml)
			if c.Strict != (strict == "true") {
				t.Fatalf("Strict = %v", c.Strict)
			}
			out := captureDefaultLog(t)
			err := c.Validate()
			if strict == "false" {
				if err != nil {
					t.Fatalf("strict=false must only warn: %v", err)
				}
				if !strings.Contains(out.String(), "http.max_body_byte") {
					t.Fatalf("warnings not logged: %q", out.String())
				}
				return
			}
			if err == nil {
				t.Fatal("strict=true must refuse the start")
			}
			msg := err.Error()
			for _, want := range []string{
				"http.max_body_byte: unknown key", "(webkit.yaml line 3)", "did you mean http.max_body_bytes",
				"limits.import_max_rows: not a valid int", "(webkit.yaml line 5)",
				"policies.session_idle: not a valid duration", "(env WEBKIT_POLICIES_SESSION_IDLE)",
				"seed.roles: ignored, it has no effect",
				"keys.page_token: WEBKIT_KEYS_PAGE_TOKEN is 8 bytes",
				"(config.strict)",
			} {
				if !strings.Contains(msg, want) {
					t.Errorf("error lacks %q: %s", want, msg)
				}
			}
			if strings.Contains(msg, short) || strings.Contains(msg, "half an hour") {
				t.Fatalf("the error leaks a value: %s", msg)
			}
			if strings.Contains(out.String(), "level=WARN") {
				t.Errorf("strict errors must not also be logged as warnings: %q", out.String())
			}
		})
	}
}

// COR-08: a clean configuration starts under strict, and strict is off unless asked for.
func TestCOR08_StrictCleanConfigAndDefault(t *testing.T) {
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=disable")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", strings.Repeat("k", 32))
	c := writeCfg(t, "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: dev}\n")
	if c.Strict {
		t.Fatal("config.strict must default to false")
	}
	c = writeCfg(t, "config: {strict: true}\napp: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: dev}\n")
	if !c.Strict {
		t.Fatal("config.strict from webkit.yaml not applied")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("clean config must pass under strict: %v", err)
	}
}
