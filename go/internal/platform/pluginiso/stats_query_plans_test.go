package pluginiso_test

import (
	"slices"
	"testing"
)

// B8 (202612290800): the date-range aggregates always plan their audit query with the call's range. Since the pools
// no longer force custom plans, a generic plan of stats_logins_range read every audit event of the range through the
// occurred_at index (measured 2-3x slower, docs/PERF.md); the function-level setting wins over the session's
// plan_cache_mode, whatever a pool or db.url sets.
func TestB8_StatsRangeFunctionsPlanPerCall(t *testing.T) {
	pool := connectDB(t)
	for _, fn := range []string{"core_api.stats_logins_range(date,date)", "core_api.stats_audit_range(date,date)"} {
		var cfg []string
		if err := pool.QueryRow(t.Context(), `SELECT coalesce(proconfig, '{}') FROM pg_proc WHERE oid = $1::regprocedure`, fn).
			Scan(&cfg); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(cfg, "plan_cache_mode=force_custom_plan") || !slices.Contains(cfg, "search_path=pg_catalog, pg_temp") {
			t.Errorf("%s: proconfig %v, want plan_cache_mode=force_custom_plan (and the search_path)", fn, cfg)
		}
	}
}
