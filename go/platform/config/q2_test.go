package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Q2: db.query_exec_mode (validated), db.listen_url (secret: env only, TLS-checked in production), connection-budget
// keys with their defaults.
func TestQ2_DBKeys(t *testing.T) {
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@bouncer/db")
	c := writeCfg(t, "app: {name: D, base_url: \"http://x\", deploy_env: dev}\n")
	if c.DB.QueryExecMode != "cache_statement" || c.DB.ListenURL != "" || c.DB.ExpectedReplicas != 1 || c.DB.ReservedConns != 3 || c.DB.AllowOvercommit {
		t.Fatalf("defaults %+v", c.DB)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBKIT_DB_LISTEN_URL", "postgres://u:p@postgres/db")
	t.Setenv("WEBKIT_DB_EXPECTED_REPLICAS", "6")
	c = writeCfg(t, "app: {name: D, base_url: \"http://x\", deploy_env: dev}\ndb: {query_exec_mode: simple_protocol, allow_overcommit: true}\n")
	if c.DB.QueryExecMode != "simple_protocol" || c.DB.ListenURL != "postgres://u:p@postgres/db" || c.DB.ExpectedReplicas != 6 || !c.DB.AllowOvercommit {
		t.Fatalf("set %+v", c.DB)
	}
	if err := writeCfg(t, "app: {name: D, base_url: \"http://x\", deploy_env: dev}\ndb: {query_exec_mode: prepared}\n").Validate(); err == nil || !strings.Contains(err.Error(), "query_exec_mode") {
		t.Fatalf("bad exec mode accepted: %v", err)
	}
	if _, err := Load(writeFile(t, "db:\n  listen_url: postgres://u:p@h/db\n")); err == nil || !strings.Contains(err.Error(), "WEBKIT_DB_LISTEN_URL") {
		t.Fatalf("listen_url in yaml accepted: %v", err)
	}
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=verify-full")
	t.Setenv("WEBKIT_DB_LISTEN_URL", "postgres://u:p@h/db?sslmode=disable")
	if err := writeCfg(t, "app: {name: D, base_url: \"https://x.example.com\"}\n").Validate(); err == nil || !strings.Contains(err.Error(), "db.listen_url") {
		t.Fatalf("plaintext listen_url accepted in production: %v", err)
	}
}

func writeFile(t *testing.T, yml string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	if err := os.WriteFile(p, []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProductionPrivacyDSNRequiresVerifiedTLS(t *testing.T) {
	t.Setenv("WEBKIT_APP_DEPLOY_ENV", "production")
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=verify-full")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", strings.Repeat("k", 32))
	t.Setenv("WEBKIT_DB_PRIVACY_URL", "postgres://webkit_privacy:privacy-test-secret@db/webkit?sslmode=require")
	if err := writeCfg(t, "app: {name: D, base_url: \"https://x.example.com\"}\n").Validate(); err == nil || !strings.Contains(err.Error(), "WEBKIT_DB_PRIVACY_URL") || strings.Contains(err.Error(), "privacy-test-secret") {
		t.Fatalf("expected privacy TLS error without credentials, got %v", err)
	}
	t.Setenv("WEBKIT_DB_PRIVACY_URL", "postgres://webkit_privacy:p@db/webkit?sslmode=verify-full")
	if err := writeCfg(t, "app: {name: D, base_url: \"https://x.example.com\"}\n").Validate(); err != nil {
		t.Fatal(err)
	}
}
