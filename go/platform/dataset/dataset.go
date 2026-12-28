// Package dataset builds and runs the SQL of a module.DatasetProvider (R2, docs/en/guides/reporting.md).
//
// A provider maps every metric, dimension and filter of its module.DatasetSpec to a trusted SQL expression (Source);
// Run turns a normalized module.DatasetQuery into one parameterized GROUP BY query: only names the spec allowlists
// reach the SQL text (through the provider's own expressions), every user value is a bind parameter, the time range
// applies to a raw timestamp column (so partitions are pruned and indexes used) and Limit+1 rows are fetched to set
// Truncated.
//
//	src := dataset.Source{
//		From:    "inventory.resources r",
//		Where:   []string{"r.scope_id = ANY($1)"}, // the actor's scopes (module.Authz.ScopeFilter)
//		Args:    []any{ids},
//		Columns: map[string]string{"kind": "r.kind", "status": "r.status"},
//		Metrics: map[string]string{"count": "count(*)"},
//	}
//	return dataset.Run(ctx, pool, spec, q, src)
package dataset

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/hieunyit/webkit/go/module"
)

// Querier is the part of *pgxpool.Pool, *pgx.Conn and pgx.Tx that Run needs.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Source maps a dataset onto SQL. Every string is trusted SQL written by the provider, never user input.
type Source struct {
	// From is the FROM clause (table or view with alias, joins allowed).
	From string
	// Where are fixed predicates ANDed together (e.g. the actor's scope); they may use $1..$len(Args).
	Where []string
	Args  []any
	// Columns maps each dimension and filter name to its SQL expression. A date dimension must be a date-typed
	// expression (e.g. "(a.occurred_at AT TIME ZONE 'UTC')::date").
	Columns map[string]string
	// Metrics maps each metric name to an aggregate expression ("count(*)", "sum(x.n)", "count(DISTINCT x.id)").
	Metrics map[string]string
	// Time is the raw timestamptz column the query range [From, To) applies to; required when the spec has a
	// TimeDimension.
	Time string
	// MinCount, when > 0, drops buckets built from fewer than MinCount rows (HAVING count(*) >= MinCount): small-count
	// suppression for viewers whose numbers could single out one person or event (k-anonymity style).
	MinCount int
}

// Build returns the SQL and arguments of q (normalized by spec.Normalize) over src.
func Build(spec module.DatasetSpec, q module.DatasetQuery, src Source) (string, []any, error) {
	args := append([]any(nil), src.Args...)
	bind := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	col := func(name string) (string, error) {
		if e, ok := src.Columns[name]; ok && e != "" {
			return e, nil
		}
		return "", fmt.Errorf("dataset %s: no SQL column for %q", spec.ID, name)
	}
	// The inner query groups on the raw expressions (a date, not its text: the planner's group estimate, hence a
	// hash aggregate instead of an external sort, comes from the column statistics); the outer one formats them.
	var sel, outer, group []string
	for i, g := range q.GroupBy {
		e, err := col(g)
		if err != nil {
			return "", nil, err
		}
		d, _ := spec.Dimension(g)
		sel = append(sel, e+" AS "+quoteIdent(g))
		outer = append(outer, castOut(d.Type, "s."+quoteIdent(g))+" AS "+quoteIdent(g))
		group = append(group, strconv.Itoa(i+1))
	}
	for _, n := range q.Metrics {
		e, ok := src.Metrics[n]
		if !ok || e == "" {
			return "", nil, fmt.Errorf("dataset %s: no SQL for metric %q", spec.ID, n)
		}
		m, _ := spec.Metric(n)
		cast := "::bigint"
		if m.Type == module.DatasetNumber {
			cast = "::float8"
		}
		sel = append(sel, "("+e+")"+cast+" AS "+quoteIdent(n))
		outer = append(outer, "s."+quoteIdent(n))
	}
	where := append([]string(nil), src.Where...)
	if spec.TimeDimension != "" {
		if src.Time == "" {
			return "", nil, fmt.Errorf("dataset %s: Source.Time is required with a time dimension", spec.ID)
		}
		if q.From == nil || q.To == nil {
			return "", nil, fmt.Errorf("dataset %s: the query is not normalized (no time range)", spec.ID)
		}
		where = append(where, src.Time+" >= "+bind(*q.From), src.Time+" < "+bind(*q.To))
	}
	for _, f := range q.Filters {
		e, err := col(f.Field)
		if err != nil {
			return "", nil, err
		}
		fs, _ := spec.Filter(f.Field)
		vals := make([]any, len(f.Values))
		for i, v := range f.Values {
			tv, err := typed(fs.Type, v)
			if err != nil {
				return "", nil, &module.DatasetQueryError{Pointer: "/filters", Code: "invalid_format", Message: err.Error()}
			}
			vals[i] = tv
		}
		switch f.Op {
		case module.FilterEq:
			where = append(where, e+" = "+bind(vals[0]))
		case module.FilterNe:
			where = append(where, e+" IS DISTINCT FROM "+bind(vals[0]))
		case module.FilterGte:
			where = append(where, e+" >= "+bind(vals[0]))
		case module.FilterLte:
			where = append(where, e+" <= "+bind(vals[0]))
		case module.FilterIn:
			where = append(where, e+" = ANY("+bind(typedSlice(fs.Type, vals))+")")
		default:
			return "", nil, fmt.Errorf("dataset %s: unknown op %q", spec.ID, f.Op)
		}
	}
	var b strings.Builder
	if len(sel) == 0 {
		return "", nil, fmt.Errorf("dataset %s: nothing selected", spec.ID)
	}
	b.WriteString("SELECT " + strings.Join(outer, ", ") + " FROM (SELECT ")
	b.WriteString(strings.Join(sel, ", "))
	b.WriteString(" FROM ")
	b.WriteString(src.From)
	if len(where) > 0 {
		b.WriteString(" WHERE ")
		b.WriteString("(" + strings.Join(where, ") AND (") + ")")
	}
	if len(group) > 0 {
		b.WriteString(" GROUP BY ")
		b.WriteString(strings.Join(group, ", "))
	}
	if src.MinCount > 0 {
		b.WriteString(" HAVING count(*) >= " + bind(int64(src.MinCount)))
	}
	b.WriteString(") s")
	var order []string
	for _, o := range q.OrderBy {
		dir := " ASC"
		if o.Desc {
			dir = " DESC"
		}
		order = append(order, "s."+quoteIdent(o.Field)+dir+" NULLS LAST")
	}
	if len(order) > 0 {
		b.WriteString(" ORDER BY " + strings.Join(order, ", "))
	}
	limit := q.Limit
	if limit <= 0 {
		limit = spec.EffectiveMaxRows()
	}
	b.WriteString(" LIMIT " + bind(int64(limit)+1))
	return b.String(), args, nil
}

// Run builds q over src, executes it on db and returns the result (at most q.Limit rows; Truncated when more matched).
func Run(ctx context.Context, db Querier, spec module.DatasetSpec, q module.DatasetQuery, src Source) (*module.DatasetResult, error) {
	sql, args, err := Build(spec, q, src)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := &module.DatasetResult{Columns: spec.Columns(q), Rows: [][]any{}}
	limit := q.Limit
	if limit <= 0 {
		limit = spec.EffectiveMaxRows()
	}
	for rows.Next() {
		if len(res.Rows) == limit {
			res.Truncated = true
			break
		}
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make([]any, len(vals))
		for i, v := range vals {
			row[i] = jsonValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
	return res, rows.Err()
}

// castOut renders a dimension so it scans as a JSON-friendly value (date and uuid as text).
func castOut(t module.DatasetFieldType, e string) string {
	switch t {
	case module.DatasetDate:
		return "to_char(" + e + ", 'YYYY-MM-DD')"
	case module.DatasetUUID:
		return "(" + e + ")::text"
	case module.DatasetInteger:
		return "(" + e + ")::bigint"
	case module.DatasetNumber:
		return "(" + e + ")::float8"
	default:
		return e
	}
}

func typed(t module.DatasetFieldType, v string) (any, error) {
	switch t {
	case module.DatasetInteger:
		return strconv.ParseInt(v, 10, 64)
	case module.DatasetNumber:
		return strconv.ParseFloat(v, 64)
	case module.DatasetBoolean:
		return strconv.ParseBool(v)
	case module.DatasetDate:
		d, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return nil, err
		}
		return pgtype.Date{Time: d, Valid: true}, nil
	case module.DatasetUUID:
		return uuid.Parse(v)
	default:
		return v, nil
	}
}

func typedSlice(t module.DatasetFieldType, vals []any) any {
	switch t {
	case module.DatasetInteger:
		out := make([]int64, len(vals))
		for i, v := range vals {
			out[i] = v.(int64)
		}
		return out
	case module.DatasetNumber:
		out := make([]float64, len(vals))
		for i, v := range vals {
			out[i] = v.(float64)
		}
		return out
	case module.DatasetBoolean:
		out := make([]bool, len(vals))
		for i, v := range vals {
			out[i] = v.(bool)
		}
		return out
	case module.DatasetDate:
		out := make([]pgtype.Date, len(vals))
		for i, v := range vals {
			out[i] = v.(pgtype.Date)
		}
		return out
	case module.DatasetUUID:
		out := make([]uuid.UUID, len(vals))
		for i, v := range vals {
			out[i] = v.(uuid.UUID)
		}
		return out
	default:
		out := make([]string, len(vals))
		for i, v := range vals {
			out[i] = v.(string)
		}
		return out
	}
}

// jsonValue converts a scanned value to string, int64, float64, bool or nil.
func jsonValue(v any) any {
	switch x := v.(type) {
	case nil, string, int64, float64, bool:
		return x
	case int32:
		return int64(x)
	case int16:
		return int64(x)
	case float32:
		return float64(x)
	case [16]byte:
		return uuid.UUID(x).String()
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	case pgtype.Numeric:
		f, err := x.Float64Value()
		if err != nil || !f.Valid {
			return nil
		}
		return f.Float64
	case *big.Int:
		f, _ := new(big.Float).SetInt(x).Float64()
		if math.IsInf(f, 0) {
			return nil
		}
		return f
	default:
		return fmt.Sprint(x)
	}
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
