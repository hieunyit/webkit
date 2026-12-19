package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type planNode struct {
	Relation string     `json:"Relation Name"`
	Loops    int        `json:"Actual Loops"`
	Children []planNode `json:"Plans"`
}

func (p planNode) collect(scanned map[string]bool) {
	if p.Loops > 0 && strings.HasPrefix(p.Relation, "audit_events_") {
		scanned[p.Relation] = true
	}
	for _, child := range p.Children {
		child.collect(scanned)
	}
}

// The outer EXPLAIN only shows a Function Scan. Capture the nested plan on a
// disposable connection after the timed runs. No global or role settings change.
func auditPruning(ctx context.Context, dsn string, total int) (int, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return 0, err
	}
	scanned := map[string]bool{}
	cfg.OnNotice = func(_ *pgconn.PgConn, msg *pgconn.Notice) {
		_, raw, ok := strings.Cut(msg.Message, "plan:")
		if !ok {
			return
		}
		var data struct {
			Plan planNode `json:"Plan"`
		}
		if json.Unmarshal([]byte(raw), &data) == nil {
			data.Plan.collect(scanned)
		}
	}
	c, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close(ctx) }()
	_, err = c.Exec(ctx, `LOAD 'auto_explain';
 SET auto_explain.log_level='notice';
 SET auto_explain.log_format='json';
 SET auto_explain.log_analyze=on;
 SET auto_explain.log_nested_statements=on;
 SET auto_explain.log_min_duration=0;
 SET SESSION AUTHORIZATION webkit_plugin_corebench;`)
	if err != nil {
		return 0, err
	}
	var rows int
	err = c.QueryRow(ctx, `SELECT count(*) FROM core_api.stats_audit_range((now() AT TIME ZONE 'UTC')::date - 30, (now() AT TIME ZONE 'UTC')::date + 1)`).Scan(&rows)
	if err != nil {
		return 0, err
	}
	if rows == 0 || len(scanned) == 0 || len(scanned) >= total {
		return len(scanned), fmt.Errorf("audit 30d: expected data and partition pruning, got %d buckets, %d/%d partitions", rows, len(scanned), total)
	}
	return len(scanned), nil
}
