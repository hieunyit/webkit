package pluginiso_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// A plugin entry is MACed and hashed over its numbers as PostgreSQL gives them back from jsonb: floats PostgreSQL
// writes without an exponent (1e21, 1e-7), integers above 2^53 and decimals with trailing zeros are chained and
// verify; none is quarantined as forged nor reported to the breaker.
func TestPluginEntryNumbersSurviveJSONB(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	start := headSeq(t, e)
	values := []any{1e21, 1e-7, 1.5e300, 5e-324, int64(9007199254740993), int64(math.MinInt64), uint64(math.MaxUint64),
		json.Number("1.10"), json.Number("1e3"), json.Number("12.3400e-1"), json.RawMessage(`1.10`), math.Copysign(0, -1),
		[]any{1e-7, json.Number("1e3")}}
	var targets []uuid.UUID
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		for _, v := range values {
			id := uuid.New()
			targets = append(targets, id)
			if err := e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: id,
				Changes: map[string]any{"n": v}}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var reported []string
	e.audit.OnForged = func(p string) { reported = append(reported, p) }
	defer func() { e.audit.OnForged = nil }()
	forged := counterValue(t, metrics.AuditPluginForged.WithLabelValues(pid))
	drain(t, e)
	if d := counterValue(t, metrics.AuditPluginForged.WithLabelValues(pid)) - forged; d != 0 || len(reported) != 0 {
		t.Fatalf("honest entries taken for forgeries: forged +%v, reported %v", d, reported)
	}
	var chained, quarantined int
	if err := e.core.QueryRow(ctx, `SELECT (SELECT count(*) FROM core.audit_events WHERE target_id = ANY($1)),
		(SELECT count(*) FROM core.audit_plugin_quarantine WHERE target_id = ANY($1))`, targets).Scan(&chained, &quarantined); err != nil {
		t.Fatal(err)
	}
	if chained != len(values) || quarantined != 0 {
		t.Fatalf("chained %d of %d, quarantined %d", chained, len(values), quarantined)
	}
	verifySince(t, e, start)
}

// webkit_audit_events_total counts a plugin entry once, when the drain that chains it has committed: not when it is
// queued, not for a plugin transaction that rolled back.
func TestPluginEntryCountedOnceAfterChaining(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	recorded := func() float64 { return counterValue(t, metrics.AuditEvents.WithLabelValues(audit.ResultSuccess)) }
	write := func(rollback bool) {
		t.Helper()
		err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
			if err := e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: uuid.New()}); err != nil {
				return err
			}
			if rollback {
				return errRollback
			}
			return nil
		})
		if err != nil && !errors.Is(err, errRollback) {
			t.Fatal(err)
		}
	}
	before := recorded()
	write(true)
	write(false)
	if d := recorded() - before; d != 0 {
		t.Fatalf("counted %v entries before any was chained", d)
	}
	drain(t, e)
	if d := recorded() - before; d != 1 {
		t.Fatalf("one chained entry counted %v times", d)
	}
}

var errRollback = errors.New("rollback")

func counterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

// A plugin that filled its share of a drain batch (DrainPluginPerPlugin) has more entries queued: one drain (the one a
// request runs after its commit, read-your-writes) goes on until they are chained, not only until the batch is full.
func TestDrainContinuesPastThePerPluginShare(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.core.Exec(ctx, `DELETE FROM core.audit_plugin_pending`)
	if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
		for range audit.DrainPluginPerPlugin + 1 {
			if err := e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "item", TargetID: uuid.New()}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	n, err := e.audit.DrainPlugin(ctx)
	if err != nil || n != audit.DrainPluginPerPlugin+1 || pendingCount(t, e) != 0 {
		t.Fatalf("one drain chained %d (err %v), %d left queued", n, err, pendingCount(t, e))
	}
}
