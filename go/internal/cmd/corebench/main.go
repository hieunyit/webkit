// Command corebench is the runner of tools/core-api-bench (plan v2 §8, PR-02): it provisions the benchmark plugin role
// through the real pluginiso.Provision and runs the query files of tools/core-api-bench/queries under the plugin roles,
// recording cold and warm latencies (p50/p95/p99), EXPLAIN (ANALYZE, BUFFERS, SETTINGS, FORMAT JSON) per query, a
// business-result check between compared variants, and a small concurrency check sized to the plugin pool quota.
//
//	corebench provision -db <migrate-role DSN of a wk_bench_* database>
//	corebench run -db <same DSN> -queries tools/core-api-bench/queries -out <dir>
//	corebench check -results <dir>/results.json -budgets tools/core-api-bench/budgets/<size>.txt
//
// It only reads: no view, function, index or migration is created or changed (the provision step creates the bench
// plugin role exactly as the migrate job provisions a plugin). See tools/core-api-bench/README.md.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
)

// benchPlugin is the plugin id of the benchmark role (webkit_plugin_corebench): every core_api view in core_read, the
// limits of tier standard. inventory (the reference plugin, provisioned by `server migrate`) runs the users_public /
// plugin-table queries with its own, unchanged grants.
const benchPlugin = "corebench"

// deployEnv makes pluginiso derive the dev password of a plugin role (local bench databases only).
const deployEnv = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: corebench provision|run|check [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "provision":
		err = provisionCmd(os.Args[2:])
	case "run":
		err = runCmd(os.Args[2:])
	case "check":
		err = checkCmd(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "corebench:", err)
		os.Exit(1)
	}
}

// ---------------------------------------------------------------------------------------------------------- provision

func provisionCmd(args []string) error {
	fs := flag.NewFlagSet("provision", flag.ExitOnError)
	dsn := fs.String("db", "", "migrate-role DSN of the bench database (must be a wk_bench_* database)")
	pool := fs.Int("pool", 4, "plugin pool size (tier standard: 4)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := benchDB(*dsn); err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	pw, err := pluginiso.Password(benchPlugin, deployEnv, os.Getenv)
	if err != nil {
		return err
	}
	g := pluginiso.Grants{ID: benchPlugin, CoreRead: pluginiso.CoreViews, PoolSize: *pool,
		Guards: pluginiso.DBGuards{StatementTimeout: 10 * time.Second, LockTimeout: 5 * time.Second, IdleInTxTimeout: 30 * time.Second}}
	if err := pluginiso.Provision(ctx, conn, g, pw); err != nil {
		return err
	}
	// The core.plugins rows the server writes at startup (approval_mode git: approved = declared), so the views gate
	// through core.plugin_may_read exactly as in production (approved core_read), not through the "no row yet" branch.
	_, err = conn.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash, approved_capabilities)
		SELECT plugin_id, true, 'active', '1.0.0', 'sha256:bench', jsonb_build_object('core_read', to_jsonb(core_read))
		  FROM core.plugin_grants WHERE plugin_id IN ('inventory', $1)
		ON CONFLICT (id) DO UPDATE SET enabled = true, state = 'active', approved_capabilities = EXCLUDED.approved_capabilities`, benchPlugin)
	if err != nil {
		return err
	}
	// A2: EXECUTE on the core_api functions follows the approval; the server re-applies it after writing the rows
	// (plugins.Manager.Prepare), so the bench does the same (without it every core_api function is 42501).
	if _, err := conn.Exec(ctx, `SELECT core.plugin_read_apply(), core.plugin_core_api_apply()`); err != nil {
		return err
	}
	fmt.Println("provisioned", pluginiso.RoleName(benchPlugin), "core_read", strings.Join(pluginiso.CoreViews, ","))
	return nil
}

// benchDB refuses any database whose name does not start with wk_bench_ (never benchmark a real database).
func benchDB(dsn string) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cfg.Database, "wk_bench_") {
		return fmt.Errorf("database %q: corebench only runs on wk_bench_* databases", cfg.Database)
	}
	return nil
}

// --------------------------------------------------------------------------------------------------------- query files

type step struct {
	SQL    string   `json:"sql"`
	Params []string `json:"params,omitempty"` // bench.params keys, or @prev.<column> (the previous step's column)
	Enrich string   `json:"enrich,omitempty"` // "<prev column>=<this column>": append this step's other columns
}

type query struct {
	File        string `json:"file"`
	Name        string `json:"name"`
	Class       string `json:"class"`
	Role        string `json:"role"` // inventory | corebench | admin
	SameAs      string `json:"same_as,omitempty"`
	Compare     string `json:"compare"` // ordered | set
	Concurrency bool   `json:"concurrency,omitempty"`
	Note        string `json:"note,omitempty"`
	Steps       []step `json:"steps"`
}

var headerRe = regexp.MustCompile(`^--\s*([a-z-]+):\s*(.*)$`)

func parseQuery(path string) (*query, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	q := &query{File: filepath.Base(path), Compare: "ordered"}
	cur := &step{}
	var sql []string
	flush := func() {
		cur.SQL = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.Join(sql, "\n")), ";"))
		q.Steps = append(q.Steps, *cur)
		cur, sql = &step{}, nil
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if t == "-- @step" {
			flush()
			continue
		}
		if m := headerRe.FindStringSubmatch(t); m != nil {
			v := strings.TrimSpace(m[2])
			switch m[1] {
			case "name":
				q.Name = v
			case "class":
				q.Class = v
			case "role":
				q.Role = v
			case "same-as":
				q.SameAs = v
			case "compare":
				q.Compare = v
			case "concurrency":
				q.Concurrency = v == "yes"
			case "note":
				q.Note = strings.TrimSpace(q.Note + " " + v)
			case "params":
				for _, p := range strings.Split(v, ",") {
					if p = strings.TrimSpace(p); p != "" {
						cur.Params = append(cur.Params, p)
					}
				}
			case "enrich":
				cur.Enrich = v
			}
			continue
		}
		if strings.HasPrefix(t, "--") {
			continue
		}
		sql = append(sql, line)
	}
	flush()
	if q.Name == "" || q.Role == "" || q.Class == "" {
		return nil, fmt.Errorf("%s: name, class and role headers are required", path)
	}
	if !slices.Contains([]string{"inventory", benchPlugin, "admin"}, q.Role) {
		return nil, fmt.Errorf("%s: role %q must be inventory, %s or admin", path, q.Role, benchPlugin)
	}
	if q.Compare != "ordered" && q.Compare != "set" {
		return nil, fmt.Errorf("%s: compare must be ordered or set", path)
	}
	return q, nil
}

// ------------------------------------------------------------------------------------------------------------ execution

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type result struct {
	Cols []string
	Rows [][]any
}

// bindValue turns a bench.params text into the Go type the platform binds (uuid.UUID, []uuid.UUID, or the string).
func bindValue(v string) any {
	if u, err := uuid.Parse(v); err == nil && len(v) == 36 {
		return u
	}
	if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
		var ids []uuid.UUID
		for _, s := range strings.Split(strings.Trim(v, "{}"), ",") {
			u, err := uuid.Parse(strings.TrimSpace(s))
			if err != nil {
				return v
			}
			ids = append(ids, u)
		}
		return ids
	}
	return v
}

func stepArgs(s step, params map[string]string, prev *result) ([]any, error) {
	var args []any
	for _, p := range s.Params {
		if col, ok := strings.CutPrefix(p, "@prev."); ok {
			if prev == nil {
				return nil, fmt.Errorf("%s: no previous step", p)
			}
			i := slices.Index(prev.Cols, col)
			if i < 0 {
				return nil, fmt.Errorf("%s: previous step has no column %s", p, col)
			}
			seen := map[uuid.UUID]bool{}
			ids := []uuid.UUID{}
			for _, r := range prev.Rows {
				b, ok := r[i].([16]byte)
				if !ok {
					return nil, fmt.Errorf("%s: only uuid columns can feed a later step", p)
				}
				if u := uuid.UUID(b); !seen[u] {
					seen[u] = true
					ids = append(ids, u)
				}
			}
			args = append(args, ids)
			continue
		}
		v, ok := params[p]
		if !ok {
			return nil, fmt.Errorf("parameter %q is not in bench.params", p)
		}
		args = append(args, bindValue(v))
	}
	return args, nil
}

func runSQL(ctx context.Context, c querier, sql string, args []any) (*result, error) {
	rows, err := c.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := &result{}
	for _, f := range rows.FieldDescriptions() {
		res.Cols = append(res.Cols, f.Name)
	}
	for rows.Next() {
		v, err := rows.Values()
		if err != nil {
			return nil, err
		}
		res.Rows = append(res.Rows, v)
	}
	return res, rows.Err()
}

// execQuery runs every step of q (a two-step query: the second step bound to the first one's ids) and returns the
// business result: the last step's rows, or with enrich the first step's rows extended with the matching row.
func execQuery(ctx context.Context, c querier, q *query, params map[string]string) (*result, error) {
	var prev, out *result
	for i, s := range q.Steps {
		args, err := stepArgs(s, params, prev)
		if err != nil {
			return nil, err
		}
		res, err := runSQL(ctx, c, s.SQL, args)
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		switch {
		case s.Enrich != "" && out != nil:
			out, err = enrich(out, res, s.Enrich)
			if err != nil {
				return nil, err
			}
		default:
			out = res
		}
		prev = res
	}
	return out, nil
}

func enrich(base, add *result, spec string) (*result, error) {
	l, r, ok := strings.Cut(spec, "=")
	li, ri := slices.Index(base.Cols, strings.TrimSpace(l)), slices.Index(add.Cols, strings.TrimSpace(r))
	if !ok || li < 0 || ri < 0 {
		return nil, fmt.Errorf("enrich %q: unknown column", spec)
	}
	byKey := map[string][]any{}
	for _, row := range add.Rows {
		byKey[fmtValue(row[ri])] = row
	}
	out := &result{Cols: slices.Clone(base.Cols)}
	for i, c := range add.Cols {
		if i != ri {
			out.Cols = append(out.Cols, c)
		}
	}
	for _, row := range base.Rows {
		n := slices.Clone(row)
		m := byKey[fmtValue(row[li])]
		for i := range add.Cols {
			if i == ri {
				continue
			}
			if m == nil {
				n = append(n, nil)
			} else {
				n = append(n, m[i])
			}
		}
		out.Rows = append(out.Rows, n)
	}
	return out, nil
}

func fmtValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case [16]byte:
		return uuid.UUID(x).String()
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	default:
		return fmt.Sprint(x)
	}
}

// fingerprint is the business result: row count and a hash of the rows (in order, or sorted for compare: set).
func fingerprint(r *result, mode string) (int, string) {
	lines := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		vs := make([]string, len(row))
		for i, v := range row {
			vs[i] = fmtValue(v)
		}
		lines = append(lines, strings.Join(vs, "\x1f"))
	}
	if mode == "set" {
		sort.Strings(lines)
	}
	h := sha256.Sum256([]byte(strings.Join(lines, "\x1e")))
	return len(lines), hex.EncodeToString(h[:8])
}

// ------------------------------------------------------------------------------------------------------------- explain

type planSummary struct {
	ExecutionMs        float64  `json:"execution_ms"`
	PlanningMs         float64  `json:"planning_ms"`
	SharedHit          int64    `json:"shared_hit"`
	SharedRead         int64    `json:"shared_read"`
	TempBlocks         int64    `json:"temp_blocks"`
	RowsRemovedFilter  int64    `json:"rows_removed_by_filter"`
	Shape              string   `json:"shape"`
	Scans              []string `json:"scans"`
	Sorts              []string `json:"sorts,omitempty"`
	AuditPartitions    int      `json:"audit_partitions_scanned,omitempty"`
	AuditPartitionsAll int      `json:"audit_partitions_total,omitempty"`
	SubplansRemoved    int      `json:"subplans_removed,omitempty"`
}

func explain(ctx context.Context, c querier, q *query, params map[string]string) ([]json.RawMessage, []planSummary, error) {
	var raws []json.RawMessage
	var sums []planSummary
	var prev *result
	for i, s := range q.Steps {
		args, err := stepArgs(s, params, prev)
		if err != nil {
			return nil, nil, err
		}
		var raw []byte
		rows, err := c.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, SETTINGS, FORMAT JSON) "+s.SQL, args...)
		if err != nil {
			return nil, nil, fmt.Errorf("explain step %d: %w", i+1, err)
		}
		for rows.Next() {
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, nil, err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, fmt.Errorf("explain step %d: %w", i+1, err)
		}
		raws = append(raws, raw)
		sum, err := summarize(raw)
		if err != nil {
			return nil, nil, err
		}
		sums = append(sums, sum)
		if i < len(q.Steps)-1 {
			if prev, err = runSQL(ctx, c, s.SQL, args); err != nil {
				return nil, nil, err
			}
		}
	}
	return raws, sums, nil
}

func summarize(raw []byte) (planSummary, error) {
	var doc []map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc) == 0 {
		return planSummary{}, fmt.Errorf("explain: unexpected JSON: %w", err)
	}
	top := doc[0]
	s := planSummary{ExecutionMs: num(top["Execution Time"]), PlanningMs: num(top["Planning Time"])}
	root, _ := top["Plan"].(map[string]any)
	scans := map[string]int{}
	var path []string
	var walk func(n map[string]any, depth int)
	walk = func(n map[string]any, depth int) {
		t, _ := n["Node Type"].(string)
		s.RowsRemovedFilter += int64(num(n["Rows Removed by Filter"]))
		s.SubplansRemoved += int(num(n["Subplans Removed"]))
		if depth == 0 { // buffers of the root are cumulative
			s.SharedHit, s.SharedRead = int64(num(n["Shared Hit Blocks"])), int64(num(n["Shared Read Blocks"]))
			s.TempBlocks = int64(num(n["Temp Read Blocks"]) + num(n["Temp Written Blocks"]))
		}
		rel, _ := n["Relation Name"].(string)
		idx, _ := n["Index Name"].(string)
		if strings.Contains(t, "Scan") && rel != "" {
			if strings.HasPrefix(rel, "audit_events") {
				s.AuditPartitions++
				rel = "audit_events_*"
			}
			d := t + " " + rel
			if idx != "" {
				d += " (" + idx + ")"
			}
			scans[d]++
		} else if strings.Contains(t, "Scan") && idx != "" {
			scans[t+" ("+idx+")"]++
		}
		if t == "Sort" || t == "Incremental Sort" {
			m, _ := n["Sort Method"].(string)
			sp, _ := n["Sort Space Type"].(string)
			s.Sorts = append(s.Sorts, strings.TrimSpace(m+" "+sp))
		}
		if len(path) < 6 && !strings.Contains(t, "Scan") && t != "Result" {
			label := t
			if st, _ := n["Strategy"].(string); st != "" && t == "Aggregate" {
				label = st + "Aggregate"
			}
			if len(path) == 0 || path[len(path)-1] != label {
				path = append(path, label)
			}
		}
		kids, _ := n["Plans"].([]any)
		for _, k := range kids {
			if m, ok := k.(map[string]any); ok {
				walk(m, depth+1)
			}
		}
	}
	if root != nil {
		walk(root, 0)
	}
	for k, v := range scans {
		if v > 1 {
			k = fmt.Sprintf("%s x%d", k, v)
		}
		s.Scans = append(s.Scans, k)
	}
	sort.Strings(s.Scans)
	s.Shape = strings.Join(path, " > ")
	if s.Shape == "" && root != nil { // a lone scan
		s.Shape, _ = root["Node Type"].(string)
	}
	return s, nil
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

// ------------------------------------------------------------------------------------------------------------------ run

type latency struct {
	N    int     `json:"n"`
	Min  float64 `json:"min_ms"`
	P50  float64 `json:"p50_ms"`
	P95  float64 `json:"p95_ms"`
	P99  float64 `json:"p99_ms"`
	Max  float64 `json:"max_ms"`
	Mean float64 `json:"mean_ms"`
}

func stats(ds []time.Duration) latency {
	if len(ds) == 0 {
		return latency{}
	}
	ms := make([]float64, len(ds))
	var sum float64
	for i, d := range ds {
		ms[i] = float64(d.Microseconds()) / 1000
		sum += ms[i]
	}
	sort.Float64s(ms)
	rank := func(p float64) float64 { return ms[max(int(math.Ceil(p*float64(len(ms))))-1, 0)] }
	r3 := func(f float64) float64 { return math.Round(f*1000) / 1000 }
	return latency{N: len(ms), Min: r3(ms[0]), P50: r3(rank(0.50)), P95: r3(rank(0.95)), P99: r3(rank(0.99)),
		Max: r3(ms[len(ms)-1]), Mean: r3(sum / float64(len(ms)))}
}

type queryResult struct {
	*query
	ColdMs     float64       `json:"cold_ms"`
	Warm       latency       `json:"warm"`
	Rows       int           `json:"rows"`
	ResultHash string        `json:"result_hash"`
	Equivalent *bool         `json:"equivalent,omitempty"`
	EquivNote  string        `json:"equivalence_note,omitempty"`
	Plans      []planSummary `json:"plans"`
	Error      string        `json:"error,omitempty"`

	day string // UTC date of the database when Rows/ResultHash were taken; "" if it changed meanwhile
}

type concResult struct {
	Name    string  `json:"name"`
	Role    string  `json:"role"`
	Pool    int     `json:"pool"`
	Workers int     `json:"workers"`
	Seconds float64 `json:"seconds"`
	Ops     int     `json:"ops"`
	QPS     float64 `json:"qps"`
	Errors  int     `json:"errors"`
	Latency latency `json:"latency"`
}

type report struct {
	StartedAt   time.Time         `json:"started_at"`
	FinishedAt  time.Time         `json:"finished_at"`
	Database    string            `json:"database"`
	PGVersion   string            `json:"pg_version"`
	Settings    map[string]string `json:"settings"`
	Dataset     map[string]string `json:"dataset"`
	TableRows   map[string]int64  `json:"table_rows"`
	TableSizeMB map[string]int64  `json:"table_size_mb"`
	Roles       map[string]string `json:"roles"`
	Client      string            `json:"client"`
	Method      map[string]any    `json:"method"`
	Queries     []*queryResult    `json:"queries"`
	Concurrency []concResult      `json:"concurrency"`
}

type runOpts struct {
	n, warmup, minN int
	budget          time.Duration
	concDur         time.Duration
	pool            int
	only            *regexp.Regexp
}

func runCmd(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dsn := fs.String("db", "", "migrate-role DSN of the bench database (wk_bench_*)")
	dir := fs.String("queries", "tools/core-api-bench/queries", "query files")
	out := fs.String("out", "", "output directory (results.json, summary.md, explain/)")
	n := fs.Int("n", 200, "warm iterations per query (upper bound)")
	minN := fs.Int("min", 30, "warm iterations per query at least, even past -budget")
	warm := fs.Int("warmup", 10, "untimed warm-up iterations per query")
	budget := fs.Duration("budget", 20*time.Second, "time budget of the warm loop of one query")
	conc := fs.Duration("conc", 10*time.Second, "duration of each concurrency run (0: skip)")
	pool := fs.Int("pool", 4, "plugin pool quota for the concurrency check (tier standard: 4)")
	stmtTimeout := fs.Duration("stmt-timeout", 0, "session statement_timeout of the plugin roles (0: the role's own 10 s guard); Large needs more for the 366-day range")
	only := fs.String("only", "", "regexp: run only the query names matching it")
	pruning := fs.Bool("check-pruning", false, "verify the nested audit 30d plan on the disposable benchmark database (requires auto_explain)")
	budgetsFile := fs.String("budgets", "", "budgets file: run only the budgeted queries and the references they are compared with (then `corebench check`)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := benchDB(*dsn); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("-out is required")
	}
	if *n < 1 || *minN < 1 || *warm < 0 || *budget <= 0 || *conc < 0 || *pool < 1 || *pool > math.MaxInt32/4 || *stmtTimeout < 0 {
		return errors.New("invalid benchmark sample counts, durations or pool size")
	}
	o := runOpts{n: *n, warmup: *warm, minN: *minN, budget: *budget, concDur: *conc, pool: *pool}
	if *only != "" {
		var err error
		o.only, err = regexp.Compile(*only)
		if err != nil {
			return fmt.Errorf("-only: %w", err)
		}
	}
	files, err := filepath.Glob(filepath.Join(*dir, "*.sql"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	var qs []*query
	for _, f := range files {
		q, err := parseQuery(f)
		if err != nil {
			return err
		}
		if o.only == nil || o.only.MatchString(q.Name) {
			qs = append(qs, q)
		}
	}
	if *budgetsFile != "" {
		if qs, err = restrictToBudgets(qs, *budgetsFile); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(*out, "explain"), 0o750); err != nil {
		return err
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { _ = admin.Close(ctx) }()
	rep, params, err := environment(ctx, admin)
	if err != nil {
		return err
	}
	rep.StartedAt = time.Now().UTC()
	rep.Method = map[string]any{"warm_iterations_max": o.n, "warm_iterations_min": o.minN, "warmup": o.warmup,
		"budget_per_query": o.budget.String(), "concurrency_seconds": o.concDur.String(), "pool_quota": o.pool,
		"timing":     "client wall time of one query (all steps, rows drained) over localhost, pgx default exec mode (cache_statement, as the platform)",
		"cold":       "first execution on a new connection (new backend: empty catalog/plan caches, statement not prepared); shared buffers and OS cache are NOT dropped",
		"explain":    "one EXPLAIN (ANALYZE, BUFFERS, SETTINGS, FORMAT JSON) per step after the warm loop, same role and parameters",
		"percentile": "nearest rank"}

	dsns := map[string]string{"admin": *dsn}
	for _, id := range []string{"inventory", benchPlugin} {
		u, err := pluginiso.URL(id, *dsn, deployEnv, os.Getenv)
		if err != nil {
			return err
		}
		if *stmtTimeout > 0 {
			pu, err := url.Parse(u)
			if err != nil {
				return err
			}
			q := pu.Query()
			q.Set("statement_timeout", strconv.FormatInt(stmtTimeout.Milliseconds(), 10))
			pu.RawQuery = q.Encode()
			u = pu.String()
		}
		dsns[id] = u
	}
	warmConns := map[string]*pgx.Conn{}
	defer func() {
		for _, c := range warmConns {
			_ = c.Close(ctx)
		}
	}()
	for role, d := range dsns {
		c, err := pgx.Connect(ctx, d)
		if err != nil {
			return fmt.Errorf("connect as %s: %w", role, err)
		}
		warmConns[role] = c
		if role != "admin" { // prove the session is the plugin role, not the migrate role
			var su string
			if err := c.QueryRow(ctx, `SELECT session_user::text`).Scan(&su); err != nil {
				return err
			}
			if su != pluginiso.RoleName(role) {
				return fmt.Errorf("session_user %s, want %s", su, pluginiso.RoleName(role))
			}
		}
	}

	failed := 0
	for _, q := range qs {
		r := measure(ctx, q, dsns[q.Role], warmConns[q.Role], params, o)
		if r.Error != "" {
			failed++
		} else {
			raws, sums, err := explain(ctx, warmConns[q.Role], q, params)
			if err != nil {
				r.Error = err.Error()
				failed++
			} else {
				r.Plans = sums
				for i, raw := range raws {
					name := q.Name
					if len(raws) > 1 {
						name = fmt.Sprintf("%s.step%d", q.Name, i+1)
					}
					if err := os.WriteFile(filepath.Join(*out, "explain", name+".json"), indentJSON(raw), 0o600); err != nil {
						return err
					}
				}
			}
		}
		rep.Queries = append(rep.Queries, r)
		fmt.Printf("%-48s cold %8.2f  p50 %8.2f  p95 %8.2f  p99 %8.2f  n=%-4d rows=%-5d %s\n", q.Name, r.ColdMs, r.Warm.P50,
			r.Warm.P95, r.Warm.P99, r.Warm.N, r.Rows, r.Error)
	}
	var total int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM pg_inherits WHERE inhparent = 'core.audit_events'::regclass`).Scan(&total); err != nil {
		return err
	}
	for _, p := range rep.Queries {
		for i := range p.Plans {
			if p.Plans[i].AuditPartitions > 0 {
				p.Plans[i].AuditPartitionsAll = total
			}
		}
	}
	today := func() (string, error) { return utcDay(ctx, admin) }
	rerun := func(r *queryResult) error {
		res, err := execQuery(ctx, warmConns[r.Role], r.query, params)
		if err != nil {
			return fmt.Errorf("%s: %w", r.Name, err)
		}
		r.Rows, r.ResultHash = fingerprint(res, r.Compare)
		return nil
	}
	if err := alignDays(rep.Queries, today, rerun); err != nil {
		return err
	}
	mismatches := checkEquivalence(rep.Queries)
	var loadFailures []error
	if o.concDur > 0 {
		for _, q := range qs {
			if !q.Concurrency {
				continue
			}
			for _, workers := range []int{o.pool, 2 * o.pool, 4 * o.pool} {
				cr, err := concurrency(ctx, q, dsns[q.Role], params, o.pool, workers, o.concDur)
				if err != nil {
					return err
				}
				rep.Concurrency = append(rep.Concurrency, cr)
				loadFailures = append(loadFailures, cr.check())
				fmt.Printf("concurrency %-36s pool %d workers %-2d qps %8.1f  p50 %7.2f  p95 %7.2f  p99 %7.2f  errors %d\n",
					q.Name, cr.Pool, cr.Workers, cr.QPS, cr.Latency.P50, cr.Latency.P95, cr.Latency.P99, cr.Errors)
			}
		}
	}
	var pruningErr error
	if *pruning {
		var scanned int
		scanned, pruningErr = auditPruning(ctx, *dsn, total)
		rep.Method["audit_30d_partitions"] = fmt.Sprintf("%d/%d", scanned, total)
		fmt.Printf("audit 30d nested plan: %d/%d partitions scanned\n", scanned, total)
	}
	rep.FinishedAt = time.Now().UTC()
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*out, "results.json"), b, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*out, "summary.md"), []byte(markdown(rep)), 0o600); err != nil {
		return err
	}
	if pruningErr != nil {
		return pruningErr
	}
	if failed > 0 || mismatches > 0 {
		return fmt.Errorf("%d queries failed, %d business-result mismatches (see %s)", failed, mismatches, *out)
	}
	return errors.Join(loadFailures...)
}

func indentJSON(raw []byte) []byte {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return raw
	}
	return b
}

func measure(ctx context.Context, q *query, dsn string, warm *pgx.Conn, params map[string]string, o runOpts) *queryResult {
	r := &queryResult{query: q}
	// cold: a new connection (new backend), first execution of the statement
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	day, err := utcDay(ctx, warm)
	if err != nil {
		_ = c.Close(ctx)
		r.Error = err.Error()
		return r
	}
	t := time.Now()
	res, err := execQuery(ctx, c, q, params)
	r.ColdMs = float64(time.Since(t).Microseconds()) / 1000
	_ = c.Close(ctx)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Rows, r.ResultHash = fingerprint(res, q.Compare)
	if after, err := utcDay(ctx, warm); err != nil {
		r.Error = err.Error()
		return r
	} else if after == day {
		r.day = day
	}
	for range o.warmup {
		if _, err := execQuery(ctx, warm, q, params); err != nil {
			r.Error = err.Error()
			return r
		}
	}
	var ds []time.Duration
	start := time.Now()
	for i := 0; i < o.n && (i < o.minN || time.Since(start) < o.budget); i++ {
		t := time.Now()
		res, err := execQuery(ctx, warm, q, params)
		ds = append(ds, time.Since(t))
		if err != nil {
			r.Error = err.Error()
			return r
		}
		if i == 0 {
			if n, h := fingerprint(res, q.Compare); n != r.Rows || h != r.ResultHash {
				now, err := utcDay(ctx, warm)
				if err != nil || now == r.day {
					r.Error = "result changed between the cold and the warm run"
					return r
				}
				r.Rows, r.ResultHash, r.day = n, h, "" // the windows moved at midnight UTC: alignDays compares again
			}
		}
	}
	r.Warm = stats(ds)
	return r
}

// utcDay is the database's current UTC date, which the "last N days" windows of the queries are relative to.
func utcDay(ctx context.Context, c *pgx.Conn) (day string, err error) {
	err = c.QueryRow(ctx, `SELECT (now() AT TIME ZONE 'UTC')::date::text`).Scan(&day)
	return day, err
}

// alignDays makes the results checkEquivalence compares come from one UTC day: a run that crosses midnight measures a
// query and its reference over different windows. Such a reference and every query compared with it are run again,
// back to back. Pairs already taken on one day are left as measured, so a real mismatch is reported.
func alignDays(qs []*queryResult, today func() (string, error), rerun func(*queryResult) error) error {
	by := map[string]*queryResult{}
	for _, q := range qs {
		by[q.Name] = q
	}
	groups := map[string][]*queryResult{}
	var order []string
	for _, q := range qs {
		ref, ok := by[q.SameAs]
		if !ok || q.Error != "" || ref.Error != "" {
			continue
		}
		if groups[ref.Name] == nil {
			groups[ref.Name] = []*queryResult{ref}
			order = append(order, ref.Name)
		}
		groups[ref.Name] = append(groups[ref.Name], q)
	}
next:
	for _, name := range order {
		g := groups[name]
		if !slices.ContainsFunc(g, func(r *queryResult) bool { return r.day == "" || r.day != g[0].day }) {
			continue
		}
		for range 2 { // the second attempt is for a midnight that falls inside the first
			before, err := today()
			if err != nil {
				return err
			}
			for _, r := range g {
				if err := rerun(r); err != nil {
					return err
				}
			}
			after, err := today()
			if err != nil {
				return err
			}
			if before == after {
				for _, r := range g {
					r.day = before
				}
				continue next
			}
		}
		return fmt.Errorf("%s: the UTC date changed during both comparisons", name)
	}
	return nil
}

// checkEquivalence compares every query with its same-as reference: same row count and hash, before any speed
// comparison is meaningful. Returns the number of mismatches.
func checkEquivalence(qs []*queryResult) int {
	by := map[string]*queryResult{}
	for _, q := range qs {
		by[q.Name] = q
	}
	bad := 0
	for _, q := range qs {
		if q.SameAs == "" {
			continue
		}
		ref, ok := by[q.SameAs]
		switch {
		case !ok:
			q.EquivNote = "reference " + q.SameAs + " not run"
		case q.Error != "" || ref.Error != "":
			q.EquivNote = "not compared: an error"
		default:
			eq := q.Rows == ref.Rows && q.ResultHash == ref.ResultHash
			q.Equivalent = &eq
			q.EquivNote = fmt.Sprintf("%d rows %s vs %s %d rows %s", q.Rows, q.ResultHash, ref.Name, ref.Rows, ref.ResultHash)
			if !eq {
				bad++
			}
		}
	}
	return bad
}

func concurrency(ctx context.Context, q *query, dsn string, params map[string]string, pool, workers int, d time.Duration) (concResult, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return concResult{}, err
	}
	cfg.MaxConns = int32(pool)
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return concResult{}, err
	}
	defer p.Close()
	if err := warmPool(ctx, p, q, params, pool); err != nil {
		return concResult{}, err
	}
	var mu sync.Mutex
	var ds []time.Duration
	errs := 0
	deadline := time.Now().Add(d)
	var wg sync.WaitGroup
	start := time.Now()
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var local []time.Duration
			e := 0
			for ctx.Err() == nil && time.Now().Before(deadline) {
				t := time.Now()
				// a pool acquire per query step, as a plugin handler on Deps.DB: queueing on the pool is included
				_, err := execQuery(ctx, p, q, params)
				local = append(local, time.Since(t))
				if err != nil {
					e++
				}
			}
			mu.Lock()
			ds = append(ds, local...)
			errs += e
			mu.Unlock()
		}()
	}
	wg.Wait()
	el := time.Since(start).Seconds()
	return concResult{Name: q.Name, Role: q.Role, Pool: pool, Workers: workers, Seconds: math.Round(el*100) / 100,
		Ops: len(ds), QPS: math.Round(float64(len(ds))/el*10) / 10, Errors: errs, Latency: stats(ds)}, nil
}

func (r concResult) check() error {
	if r.Ops == 0 || r.Errors > 0 {
		return fmt.Errorf("%s: %d workers, %d completed operations, %d errors", r.Name, r.Workers, r.Ops, r.Errors)
	}
	return nil
}

// Acquire all the connections before releasing any, so pgxpool warms each
// session instead of repeatedly returning the same idle connection.
func warmPool(ctx context.Context, p *pgxpool.Pool, q *query, params map[string]string, size int) error {
	conns := make([]*pgxpool.Conn, 0, size)
	defer func() {
		for _, conn := range conns {
			conn.Release()
		}
	}()
	for range size {
		conn, err := p.Acquire(ctx)
		if err != nil {
			return err
		}
		conns = append(conns, conn)
		if _, err := execQuery(ctx, conn, q, params); err != nil {
			return err
		}
	}
	return nil
}

func environment(ctx context.Context, c *pgx.Conn) (*report, map[string]string, error) {
	rep := &report{Settings: map[string]string{}, Dataset: map[string]string{}, TableRows: map[string]int64{},
		TableSizeMB: map[string]int64{}, Roles: map[string]string{},
		Client: fmt.Sprintf("%s %s/%s, %d CPUs visible", runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU())}
	if err := c.QueryRow(ctx, `SELECT version(), current_database()`).Scan(&rep.PGVersion, &rep.Database); err != nil {
		return nil, nil, err
	}
	kv := func(sql string, m map[string]string) error {
		rows, err := c.Query(ctx, sql)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return err
			}
			m[k] = v
		}
		return rows.Err()
	}
	if err := kv(`SELECT name, setting || coalesce(' ' || unit, '') FROM pg_settings WHERE name IN ('shared_buffers',
		'work_mem','effective_cache_size','random_page_cost','seq_page_cost','jit','max_parallel_workers_per_gather',
		'max_connections','plan_cache_mode','default_statistics_target','effective_io_concurrency','server_version',
		'lc_collate','enable_partition_pruning','huge_pages')`, rep.Settings); err != nil {
		return nil, nil, err
	}
	if err := kv(`SELECT k, v FROM bench.dataset`, rep.Dataset); err != nil {
		return nil, nil, fmt.Errorf("bench.dataset (seed first): %w", err)
	}
	if err := kv(`SELECT rolname, 'connlimit=' || rolconnlimit || ' ' || coalesce(array_to_string(rolconfig, ' '), '')
		FROM pg_roles WHERE rolname IN ('webkit_plugin_inventory', 'webkit_plugin_corebench')`, rep.Roles); err != nil {
		return nil, nil, err
	}
	for _, t := range []string{"core.users", "core.groups", "core.group_members", "inventory.resources", "core.audit_events",
		"core.jobs", "core.plugins"} {
		var n, size int64
		if err := c.QueryRow(ctx, `SELECT (SELECT count(*) FROM `+pgx.Identifier(strings.Split(t, ".")).Sanitize()+`),
			coalesce((SELECT sum(pg_total_relation_size(r)) FROM (SELECT $1::regclass AS r UNION ALL
			  SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = $1::regclass) x), 0)::bigint / (1024*1024)`, t).Scan(&n, &size); err != nil {
			return nil, nil, err
		}
		rep.TableRows[t], rep.TableSizeMB[t] = n, size
	}
	params := map[string]string{}
	if err := kv(`SELECT k, v FROM bench.params`, params); err != nil {
		return nil, nil, err
	}
	return rep, params, nil
}

// --------------------------------------------------------------------------------------------------------------- report

func markdown(r *report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# core-api-bench results: %s\n\n", r.Database)
	fmt.Fprintf(&b, "- Run: %s to %s (UTC)\n- PostgreSQL: %s\n- Client: %s\n", r.StartedAt.Format(time.RFC3339),
		r.FinishedAt.Format(time.RFC3339), r.PGVersion, r.Client)
	fmt.Fprintf(&b, "- Dataset: %s\n", mapLine(r.Dataset))
	fmt.Fprintf(&b, "- Rows: %s\n", mapLineInt(r.TableRows))
	fmt.Fprintf(&b, "- Size (MB, with indexes): %s\n", mapLineInt(r.TableSizeMB))
	fmt.Fprintf(&b, "- Settings: %s\n", mapLine(r.Settings))
	fmt.Fprintf(&b, "- Roles: %s\n\n", mapLine(r.Roles))
	b.WriteString("Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN " +
		"ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.\n\n")
	b.WriteString("| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |\n")
	b.WriteString("|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|\n")
	for _, q := range r.Queries {
		var exec float64
		var bufs int64
		var shapes, scans, parts []string
		for _, p := range q.Plans {
			exec += p.ExecutionMs
			bufs += p.SharedHit + p.SharedRead
			shapes = append(shapes, p.Shape)
			scans = append(scans, p.Scans...)
			if p.AuditPartitions > 0 {
				parts = append(parts, fmt.Sprintf("%d/%d", p.AuditPartitions, p.AuditPartitionsAll))
			}
			for _, s := range p.Sorts {
				if strings.Contains(s, "Disk") {
					scans = append(scans, "**disk sort**")
				}
			}
		}
		eq := ""
		if q.Equivalent != nil {
			eq = map[bool]string{true: "yes = " + q.SameAs, false: "**NO** vs " + q.SameAs}[*q.Equivalent]
		}
		if q.Error != "" {
			eq = "ERROR: " + q.Error
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %.2f | %.2f | %.2f | %.2f | %d | %d | %.2f | %d | %s | %s | %s | %s |\n",
			q.Name, q.Class, q.Role, q.ColdMs, q.Warm.P50, q.Warm.P95, q.Warm.P99, q.Warm.N, q.Rows, exec, bufs,
			strings.Join(shapes, " ; "), strings.Join(scans, "; "), strings.Join(parts, " "), eq)
	}
	if len(r.Concurrency) > 0 {
		b.WriteString("\n## Concurrency (one plugin pool of the quota size, latency includes waiting for a connection)\n\n")
		b.WriteString("| query | role | pool | workers | seconds | ops | qps | p50 | p95 | p99 | errors |\n|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
		for _, c := range r.Concurrency {
			fmt.Fprintf(&b, "| %s | %s | %d | %d | %.1f | %d | %.1f | %.2f | %.2f | %.2f | %d |\n", c.Name, c.Role, c.Pool,
				c.Workers, c.Seconds, c.Ops, c.QPS, c.Latency.P50, c.Latency.P95, c.Latency.P99, c.Errors)
		}
	}
	return b.String()
}

func mapLine(m map[string]string) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	parts := make([]string, len(ks))
	for i, k := range ks {
		parts[i] = k + "=" + m[k]
	}
	return strings.Join(parts, ", ")
}

func mapLineInt(m map[string]int64) string {
	s := map[string]string{}
	for k, v := range m {
		s[k] = fmt.Sprint(v)
	}
	return mapLine(s)
}
