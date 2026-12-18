package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B1: app.deploy_env is one normalized enum. Every spelling of production enforces the production checks
// (sslmode=verify-full, WEBKIT_KEYS_PAGE_TOKEN, rediss://), whatever module asks; unknown values stop the load.

func loadDeployEnv(t *testing.T, yml string) (*Config, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	if err := os.WriteFile(p, []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestB1_DeployEnvProductionSpellingsFromYAML(t *testing.T) {
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=disable")
	for _, v := range []string{"production", "prod", "Production", "PROD", " production ", `""`} {
		t.Run(v, func(t *testing.T) {
			c, err := loadDeployEnv(t, "app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: "+v+"}\n")
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if !c.IsProduction() || c.IsDev() || c.App.DeployEnv != "production" || c.Env() != EnvProduction {
				t.Fatalf("deploy_env %s: IsProduction=%v DeployEnv=%q", v, c.IsProduction(), c.App.DeployEnv)
			}
			err = c.Validate()
			if err == nil || !strings.Contains(err.Error(), "sslmode must be verify-full") || !strings.Contains(err.Error(), "WEBKIT_KEYS_PAGE_TOKEN") {
				t.Fatalf("deploy_env %s must enforce the production checks, got %v", v, err)
			}
		})
	}
}

func TestB1_DeployEnvFromEnvVar(t *testing.T) {
	cases := map[string]DeployEnv{"Prod": EnvProduction, " PRODUCTION": EnvProduction, "": EnvProduction,
		"Staging": EnvStaging, "DEV": EnvDev, "development": EnvDevelopment, "Local": EnvLocal, "test": EnvTest, "CI": EnvCI}
	for raw, want := range cases {
		t.Setenv("WEBKIT_APP_DEPLOY_ENV", raw)
		c, err := loadDeployEnv(t, "app: {name: Demo, deploy_env: staging}\n")
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if c.Env() != want || c.App.DeployEnv != string(want) || c.IsProduction() != (want == EnvProduction) || c.IsDev() != (want == EnvDev) {
			t.Fatalf("%q: got %q (IsProduction=%v IsDev=%v), want %q", raw, c.App.DeployEnv, c.IsProduction(), c.IsDev(), want)
		}
	}
}

func TestB1_DeployEnvUnknownValueRejected(t *testing.T) {
	for _, v := range []string{"prd", "uat", "qa", "pre-production", "dev2"} {
		_, err := loadDeployEnv(t, "app: {name: Demo, deploy_env: "+v+"}\n")
		if err == nil || !strings.Contains(err.Error(), "app.deploy_env") || !strings.Contains(err.Error(), "production, staging, test, ci, local, development, dev") {
			t.Fatalf("deploy_env %s must be rejected, got %v", v, err)
		}
	}
	t.Setenv("WEBKIT_APP_DEPLOY_ENV", "qa")
	if _, err := loadDeployEnv(t, "app: {name: Demo}\n"); err == nil || !strings.Contains(err.Error(), "WEBKIT_APP_DEPLOY_ENV") {
		t.Fatalf("env value must be rejected naming the env var, got %v", err)
	}
}

func TestB1_ParseDeployEnv(t *testing.T) {
	for raw, want := range map[string]DeployEnv{"": EnvProduction, "prod": EnvProduction, " Dev ": EnvDev, "CI": EnvCI} {
		if got, err := ParseDeployEnv(raw); err != nil || got != want {
			t.Errorf("ParseDeployEnv(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := ParseDeployEnv("prd"); err == nil {
		t.Error("unknown value must fail")
	}
	// Fail closed: callers that only hold a string treat unknown values as production.
	for _, v := range []string{"", "prod", "Production", "prd"} {
		if !IsProductionEnv(v) {
			t.Errorf("IsProductionEnv(%q) must be true", v)
		}
	}
	for _, v := range []string{"staging", "DEV", "test"} {
		if IsProductionEnv(v) {
			t.Errorf("IsProductionEnv(%q) must be false", v)
		}
	}
	for _, v := range []string{"dev", "Development", "local", "test", "ci"} {
		if e, _ := ParseDeployEnv(v); !e.AllowsDerivedSecrets() {
			t.Errorf("%q allows derived dev secrets", v)
		}
	}
	for _, v := range []string{"production", "staging"} {
		if e, _ := ParseDeployEnv(v); e.AllowsDerivedSecrets() {
			t.Errorf("%q must not allow derived dev secrets", v)
		}
	}
	// A bare Config{} built in a Go test stays non-production (docs/DECISIONS.md, api.validate_requests).
	if (&Config{}).IsProduction() {
		t.Error("bare Config{} is not production")
	}
	var bare Config
	bare.App.DeployEnv = "Prod"
	if !bare.IsProduction() {
		t.Error("bare Config with deploy_env Prod is production")
	}
}
