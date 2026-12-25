package metrics

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Q2 #6: webkit_db_pool_* cover the core pool (no plugin label) and each plugin pool (plugin="<id>"); the connection
// budget and the bulk-read batching are exported.
func TestQ2_PoolMetricsPerPluginAndBudget(t *testing.T) {
	ctx := context.Background()
	lazy := func(n string) *pgxpool.Pool { // pgxpool.New does not connect: Stat works without a server
		cfg, err := pgxpool.ParseConfig("postgres://u:p@127.0.0.1:1/x?pool_max_conns=" + n)
		if err != nil {
			t.Fatal(err)
		}
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	core, plug := lazy("10"), lazy("2")
	SetPluginPoolSource(func() []PluginPoolStat {
		st := plug.Stat()
		return []PluginPoolStat{{Plugin: "crm", Max: float64(st.MaxConns()), Stat: st}}
	})
	defer SetPluginPoolSource(nil)
	c := New()
	c.RegisterDBPool(core)
	c.RegisterConnBudget(57, 97, 0.59)
	c.RegisterBulkReadBatcher(func() (int64, int64) { return 1000, 4 })
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body, _ := io.ReadAll(rec.Body)
	for _, want := range []string{
		`webkit_db_pool_max_conns{plugin=""} 10`,
		`webkit_db_pool_max_conns{plugin="crm"} 2`,
		`webkit_db_pool_wait_duration_seconds_total{plugin="crm"} 0`,
		`webkit_plugin_db_pool_max{plugin="crm"} 2`,
		`webkit_db_connection_budget_planned 57`,
		`webkit_db_connection_budget_limit 97`,
		`webkit_db_connection_budget_ratio 0.59`,
		`webkit_bulk_read_counted_reads_total 1000`,
		`webkit_bulk_read_flushes_total 4`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("missing %s", want)
		}
	}
}
