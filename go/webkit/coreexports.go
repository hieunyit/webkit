package webkit

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
)

// coreExports contributes the framework's own export kinds (core.users) so the UI can fall back to POST /exports when a
// synchronous CSV exceeds the 5,000-row limit.
type coreExports struct {
	module.Base
	pool func() *pgxpool.Pool
}

func (coreExports) Name() string { return "coreexports" }
func (coreExports) IsCore()      {}
func (c coreExports) Extensions() module.Extensions {
	return module.Extensions{ExportKinds: []module.ExportKind{usersExport{c.pool}}}
}

type usersExport struct{ pool func() *pgxpool.Pool }

func (usersExport) Code() string       { return "core.users" }
func (usersExport) Permission() string { return "user:manage" }
func (usersExport) Columns() []module.ColumnDef {
	cols := []struct{ k, vi, en string }{{"id", "ID", "ID"}, {"email", "Email", "Email"}, {"name", "Tên", "Name"}, {"status", "Trạng thái", "Status"},
		{"locale", "Ngôn ngữ", "Locale"}, {"created_at", "Ngày tạo", "Created at"}, {"last_login_at", "Đăng nhập gần nhất", "Last login"}}
	out := make([]module.ColumnDef, len(cols))
	for i, c := range cols {
		out[i] = module.ColumnDef{Key: c.k, Label: module.I18n{"vi": c.vi, "en": c.en}}
	}
	return out
}

// Write streams users row by row (no full load). Params: status (exact) and q (substring of name/email, LIKE-escaped).
func (u usersExport) Write(ctx context.Context, params map[string]any, emit func([]string) error) error {
	status, _ := params["status"].(string)
	q, _ := params["q"].(string)
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
	rows, err := u.pool().Query(ctx, `SELECT id::text, email, name, status, locale, created_at, last_login_at FROM core.users
		WHERE ($1 = '' OR status = $1) AND ($2 = '' OR name ILIKE $3 OR email ILIKE $3) ORDER BY created_at, id`, status, q, like)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, email, name, st, loc string
		var created time.Time
		var last *time.Time
		if err := rows.Scan(&id, &email, &name, &st, &loc, &created, &last); err != nil {
			return err
		}
		ll := ""
		if last != nil {
			ll = last.UTC().Format(time.RFC3339)
		}
		if err := emit([]string{id, email, name, st, loc, created.UTC().Format(time.RFC3339), ll}); err != nil {
			return err
		}
	}
	return rows.Err()
}
