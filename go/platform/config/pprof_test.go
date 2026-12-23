package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PRF-01: off by default; production refuses pprof unless the ops endpoints have their own listener.
func TestPRF01_PprofNeedsSeparateOpsListenerInProduction(t *testing.T) {
	load := func(yaml string) *Config {
		t.Helper()
		p := filepath.Join(t.TempDir(), "webkit.yaml")
		if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if load("app:\n  name: t\n").Observability.Pprof {
		t.Error("pprof must be off by default")
	}
	for _, tc := range []struct {
		env, ops string
		refused  bool
	}{
		{"production", "-", true}, {"production", "", true}, {"prod", "-", true},
		{"production", ":9090", false}, {"dev", "-", false},
	} {
		c := load("app:\n  deploy_env: " + tc.env + "\nserver:\n  ops_addr: \"" + tc.ops + "\"\nobservability:\n  pprof: true\n")
		if !c.Observability.Pprof {
			t.Fatal("observability.pprof not read")
		}
		// Other keys are missing on purpose, so Validate fails anyway: only the pprof message counts.
		err := c.Validate()
		if got := err != nil && strings.Contains(err.Error(), "observability.pprof"); got != tc.refused {
			t.Errorf("%s ops_addr=%q: refused=%v, want %v (%v)", tc.env, tc.ops, got, tc.refused, err)
		}
	}
	t.Setenv("WEBKIT_OBSERVABILITY_PPROF", "true")
	if !load("app:\n  name: t\n").Observability.Pprof {
		t.Error("env WEBKIT_OBSERVABILITY_PPROF not read")
	}
}
