package me

// Hand-written SQL: the two keyset-paginated lists below build their ORDER BY / seek predicate / key columns
// from pagination.SortCol at request time (platform/pagination), which sqlc cannot express. Everything static
// in this component lives in queries/*.sql and the generated store package.

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/platform/pagination"
)

type sessionRow struct {
	hash                  []byte
	ip, userAgent, method string
	created, seen         time.Time
	keys                  []*string
}

// sessionPage returns up to limit active sessions of the user after the keyset position.
func (m *Module) sessionPage(ctx context.Context, userID uuid.UUID, cols []pagination.SortCol, after []*string, limit int) ([]sessionRow, error) {
	args := []any{userID}
	add := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	seek := pagination.KeysetWhere(cols, after, add)
	rows, err := m.s().DB.Query(ctx, `SELECT id_hash,ip,user_agent,created_at,last_seen_at,auth_method`+pagination.SelectKeys(cols)+`
		FROM core.sessions s WHERE user_id=$1 AND state='active' AND expires_at>now() AND `+seek+`
		ORDER BY `+pagination.OrderBy(cols)+` LIMIT `+add(limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sessionRow
	for rows.Next() {
		x := sessionRow{keys: make([]*string, len(cols))}
		if err := rows.Scan(&x.hash, &x.ip, &x.userAgent, &x.created, &x.seen, &x.method, &x.keys[0], &x.keys[1]); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

type loginRow struct {
	at                    time.Time
	ip, userAgent, method string
	keys                  []*string
}

// loginPage returns up to limit login events of the last 30 days after the keyset position.
func (m *Module) loginPage(ctx context.Context, userID uuid.UUID, cols []pagination.SortCol, after []*string, limit int) ([]loginRow, error) {
	args := []any{userID}
	add := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	seek := pagination.KeysetWhere(cols, after, add)
	rows, err := m.s().DB.Query(ctx, `SELECT at,ip,user_agent,method`+pagination.SelectKeys(cols)+`
		FROM core.login_events le WHERE user_id=$1 AND at > now() - interval '30 days' AND `+seek+`
		ORDER BY `+pagination.OrderBy(cols)+` LIMIT `+add(limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []loginRow
	for rows.Next() {
		x := loginRow{keys: make([]*string, len(cols))}
		if err := rows.Scan(&x.at, &x.ip, &x.userAgent, &x.method, &x.keys[0], &x.keys[1]); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
