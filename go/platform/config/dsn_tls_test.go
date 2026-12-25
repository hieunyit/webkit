package config

import (
	"strings"
	"testing"
)

// Review 3 (high): pgx applies the LAST sslmode and turns a trailing ssl=true into sslmode=require, so a check that
// reads the first sslmode let a production DSN connect without TLS or without certificate verification.
func TestProductionMainDSNsUseEffectiveTLS(t *testing.T) {
	t.Setenv("WEBKIT_APP_DEPLOY_ENV", "production")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", strings.Repeat("k", 32))
	const ok = "postgres://u:p@db/webkit?sslmode=verify-full"
	bad := []string{
		"postgres://u:p@db/webkit?sslmode=verify-full&sslmode=disable",
		"postgres://u:p@db/webkit?sslmode=verify-full&ssl=true",
		"host=db user=u password=p dbname=webkit sslmode=verify-full sslmode=disable",
	}
	for _, key := range []struct{ env, cfg string }{{"WEBKIT_DB_URL", "db.url"}, {"WEBKIT_DB_MIGRATE_URL", "db.migrate_url"}, {"WEBKIT_DB_LISTEN_URL", "db.listen_url"}} {
		for _, dsn := range bad {
			t.Run(key.cfg+" "+dsn, func(t *testing.T) {
				t.Setenv("WEBKIT_DB_URL", ok)
				t.Setenv(key.env, dsn)
				err := writeCfg(t, "app: {name: D, base_url: \"https://x.example.com\"}\n").Validate()
				if err == nil || !strings.Contains(err.Error(), key.cfg) {
					t.Fatalf("%s=%q must be refused in production, got %v", key.cfg, dsn, err)
				}
				if strings.Contains(err.Error(), "u:p@") || strings.Contains(err.Error(), "password=p") {
					t.Fatalf("error leaks credentials: %v", err)
				}
			})
		}
	}
	t.Setenv("WEBKIT_DB_URL", ok)
	t.Setenv("WEBKIT_DB_MIGRATE_URL", ok)
	t.Setenv("WEBKIT_DB_LISTEN_URL", ok)
	if err := writeCfg(t, "app: {name: D, base_url: \"https://x.example.com\"}\n").Validate(); err != nil {
		t.Fatal(err)
	}
}
