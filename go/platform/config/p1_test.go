package config

import (
	"testing"
	"time"
)

// TestP_P4a_PoolKeysFromYAMLAndEnv: the new db.* pool keys load from webkit.yaml and env.
func TestP_P4a_PoolKeysFromYAMLAndEnv(t *testing.T) {
	t.Setenv("WEBKIT_DB_HEALTH_CHECK_PERIOD", "15s")
	c := writeCfg(t, "db:\n  max_conns: 20\n  min_conns: 2\n  max_conn_lifetime: 45m\n  max_conn_idle_time: 2m\n")
	if c.DB.MaxConns != 20 || c.DB.MinConns != 2 || c.DB.MaxConnLifetime != 45*time.Minute || c.DB.MaxConnIdleTime != 2*time.Minute || c.DB.HealthCheckPeriod != 15*time.Second {
		t.Fatalf("db = %+v", c.DB)
	}
}
