package config

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// TST-10: webkit.yaml is parsed at boot. Any content must end in a config or an error, never a panic, and an accepted
// file must not carry a secret key.
func FuzzLoad(f *testing.F) {
	for _, s := range []string{
		"",
		"app:\n  name: demo\n  base_url: https://example.test\n",
		"db:\n  max_conns: -1\n  statement_timeout: not-a-duration\n",
		"server:\n  trusted_proxies: [10.0.0.0/8, \"::1\", junk]\n",
		"sso:\n  providers:\n    - id: a\n      type: oidc\n",
		"plugins:\n  integrations:\n    x: {base_url: \"https://example.test\"}\n",
		"a: &a [*a]\n",
		"? [a, b]\n: c\n",
		"- just\n- a list\n",
		"db:\n  url: postgres://u:p@h/d\n",
		"\t:::",
	} {
		f.Add([]byte(s))
	}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.Cleanup(func() { slog.SetDefault(prev) })
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "webkit.yaml")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(path)
		if err != nil {
			return
		}
		if c == nil || !c.Loaded() {
			t.Fatal("no error but config not loaded")
		}
		for k := range c.flat {
			if isSecretKey(k) {
				t.Fatalf("secret key %q accepted", k)
			}
		}
		_ = c.Validate() // may reject, must not panic
	})
}
