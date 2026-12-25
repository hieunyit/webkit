package config

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// captureDefaultLog redirects slog's default logger to a buffer for the duration of the test.
func captureDefaultLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &b
}

// N-09 phase 2: a set but short WEBKIT_KEYS_PAGE_TOKEN refuses the start by default (config.strict, COR-14), in
// every environment. The error names the key and how to generate one, never the value. Outside production the error
// comes from config.strict and names that opt-out.
func TestN09_ShortPageTokenRefusedByDefault(t *testing.T) {
	const short = "s3cr3t!8"
	for _, env := range []string{"production", "staging", "dev"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db.example.com/webkit?sslmode=verify-full")
			t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", short)
			c := writeCfg(t, "app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: "+env+"}\n")
			err := c.Validate()
			if err == nil {
				t.Fatal("a short page token must refuse the start by default")
			}
			msg := err.Error()
			wants := []string{"keys.page_token", "8 bytes", "at least 32", "openssl rand -base64 32"}
			if env != "production" {
				wants = append(wants, "WEBKIT_CONFIG_STRICT=false")
			}
			for _, want := range wants {
				if !strings.Contains(msg, want) {
					t.Errorf("error lacks %q: %s", want, msg)
				}
			}
			if strings.Contains(msg, short) {
				t.Fatalf("the error leaks the key: %s", msg)
			}
		})
	}
}

// COR-05 behaviour kept behind the opt-out: config.strict=false reports a short WEBKIT_KEYS_PAGE_TOKEN (by name,
// never by value) and starts, outside production (SEC4-05).
func TestCOR05_ShortPageTokenWarnsWhenNotStrict(t *testing.T) {
	const short = "s3cr3t!8"
	for _, env := range []string{"staging", "dev"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db.example.com/webkit?sslmode=verify-full")
			t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", short)
			t.Setenv("WEBKIT_CONFIG_STRICT", "false")
			c := writeCfg(t, "app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: "+env+"}\n")
			out := captureDefaultLog(t)
			if err := c.Validate(); err != nil {
				t.Fatalf("config.strict=false must not fail the start: %v", err)
			}
			got := out.String()
			if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "keys.page_token") || !strings.Contains(got, "32") {
				t.Fatalf("want a warning naming keys.page_token and the minimum, got %q", got)
			}
			if strings.Contains(got, short) {
				t.Fatalf("the warning leaks the key: %q", got)
			}
		})
	}
}

func TestCOR05_LongOrUnsetPageTokenIsQuiet(t *testing.T) {
	for name, v := range map[string]string{"32 bytes": strings.Repeat("k", 32), "base64 of 32 bytes": "d2Via2l0LWRldi1wYWdlLXRva2VuLWtleS0wMDAwMDE=", "unset in dev": ""} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=disable")
			t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", v)
			c := writeCfg(t, "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: dev}\n")
			out := captureDefaultLog(t)
			if err := c.Validate(); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "page_token") {
				t.Fatalf("unexpected warning: %q", out.String())
			}
		})
	}
}

// TestSEC4_05_ShortPageTokenRefusedInProductionWithoutStrict: config.strict=false does not let production start with a
// short page token key, and the error names the key, never the value.
func TestSEC4_05_ShortPageTokenRefusedInProductionWithoutStrict(t *testing.T) {
	const short = "s3cr3t!8"
	for _, strict := range []string{"true", "false"} {
		t.Run("strict="+strict, func(t *testing.T) {
			t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db.example.com/webkit?sslmode=verify-full")
			t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", short)
			t.Setenv("WEBKIT_CONFIG_STRICT", strict)
			c := writeCfg(t, "app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: production}\n")
			err := c.Validate()
			if err == nil {
				t.Fatal("production must refuse a short page token key")
			}
			msg := err.Error()
			for _, want := range []string{"keys.page_token", "8 bytes", "at least 32", "openssl rand -base64 32"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error lacks %q: %s", want, msg)
				}
			}
			if strings.Contains(msg, short) || strings.Contains(msg, "set WEBKIT_CONFIG_STRICT=false") {
				t.Fatalf("the error leaks the key or offers an opt-out that does not work: %s", msg)
			}
			if n := strings.Count(msg, "keys.page_token"); n != 1 {
				t.Fatalf("the problem is listed %d times: %s", n, msg)
			}
		})
	}
}
