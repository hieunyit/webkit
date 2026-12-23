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

// COR-05: a set but short WEBKIT_KEYS_PAGE_TOKEN is reported (by name, never by value) and is not yet an error.
func TestCOR05_ShortPageTokenWarnsOnly(t *testing.T) {
	const short = "s3cr3t!8"
	for _, env := range []string{"production", "staging", "dev"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db.example.com/webkit?sslmode=verify-full")
			t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", short)
			c := writeCfg(t, "app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: "+env+"}\n")
			out := captureDefaultLog(t)
			if err := c.Validate(); err != nil {
				t.Fatalf("phase 1 must not fail the start: %v", err)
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
