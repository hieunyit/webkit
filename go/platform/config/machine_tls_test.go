package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func machineTLSFiles(t *testing.T) (cert, key, ca, caKey string) {
	t.Helper()
	d := t.TempDir()
	mk := func(n string) string {
		p := filepath.Join(d, n)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	return mk("cert.pem"), mk("key.pem"), mk("ca.pem"), mk("ca-key.pem")
}

func loadTLSCfg(t *testing.T) *Config {
	t.Helper()
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@db/webkit?sslmode=disable")
	c, err := loadDeployEnv(t, "app: {name: Demo, base_url: \"https://x.example.com\", deploy_env: dev}\n")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMachineTLS_UnsetIsValidAndOff(t *testing.T) {
	c := loadTLSCfg(t)
	if c.MachineTLSConfigured() {
		t.Fatal("unset must not configure machine TLS")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("unset must validate: %v", err)
	}
}

func TestMachineTLS_AllSetFromEnv(t *testing.T) {
	cert, key, ca, caKey := machineTLSFiles(t)
	t.Setenv("WEBKIT_TLS_CERT_FILE", cert)
	t.Setenv("WEBKIT_TLS_KEY_FILE", key)
	t.Setenv("WEBKIT_MACHINE_CA_FILE", ca)
	t.Setenv("WEBKIT_MACHINE_CA_KEY_FILE", caKey)
	c := loadTLSCfg(t)
	if c.TLS.CertFile != cert || c.TLS.KeyFile != key || c.MachineCA.File != ca || c.MachineCA.KeyFile != caKey || !c.MachineTLSConfigured() {
		t.Fatalf("env not bound: %+v %+v", c.TLS, c.MachineCA)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("complete config must validate: %v", err)
	}
}

func TestMachineTLS_PartialFailsFast(t *testing.T) {
	cert, key, ca, caKey := machineTLSFiles(t)
	all := map[string]string{"WEBKIT_TLS_CERT_FILE": cert, "WEBKIT_TLS_KEY_FILE": key, "WEBKIT_MACHINE_CA_FILE": ca, "WEBKIT_MACHINE_CA_KEY_FILE": caKey}
	for missing := range all {
		t.Run(missing, func(t *testing.T) {
			for k, v := range all {
				if k != missing {
					t.Setenv(k, v)
				}
			}
			err := loadTLSCfg(t).Validate()
			if err == nil || !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "all or nothing") {
				t.Fatalf("missing %s must fail naming it, got %v", missing, err)
			}
		})
	}
}

func TestMachineTLS_UnreadablePathFails(t *testing.T) {
	cert, key, ca, caKey := machineTLSFiles(t)
	t.Setenv("WEBKIT_TLS_CERT_FILE", cert)
	t.Setenv("WEBKIT_TLS_KEY_FILE", key)
	t.Setenv("WEBKIT_MACHINE_CA_FILE", filepath.Join(t.TempDir(), "missing.pem"))
	t.Setenv("WEBKIT_MACHINE_CA_KEY_FILE", caKey)
	err := loadTLSCfg(t).Validate()
	if err == nil || !strings.Contains(err.Error(), "machine_ca.file") || !strings.Contains(err.Error(), "not readable") {
		t.Fatalf("got %v", err)
	}
	t.Setenv("WEBKIT_MACHINE_CA_FILE", filepath.Dir(ca)) // a directory is not a file
	err = loadTLSCfg(t).Validate()
	if err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("got %v", err)
	}
}
