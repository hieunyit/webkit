package webkit

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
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

// usersFilter is the parsed export filter: the same semantics as GET /users for status (comma list), group_id
// (current, unexpired membership) and q (substring of name/email, LIKE-escaped).
type usersFilter struct {
	statuses []string
	groupID  *uuid.UUID
	q        string
}

// ValidateFilter rejects unknown or malformed filter keys at POST /exports (422), so a filter the kind cannot apply
// is never silently dropped (which would export every user).
func (usersExport) ValidateFilter(params map[string]any) error {
	_, err := parseUsersFilter(params)
	return err
}

func parseUsersFilter(params map[string]any) (usersFilter, error) {
	var f usersFilter
	str := func(k string) (string, error) {
		v, ok := params[k]
		if !ok || v == nil {
			return "", nil
		}
		s, ok := v.(string)
		if !ok {
			return "", apierr.Validation(apierr.Field("/filter/"+k, "invalid_type", k+" must be a string"))
		}
		return strings.TrimSpace(s), nil
	}
	for k := range params {
		switch k {
		case "q", "status", "group_id":
		default:
			return f, apierr.Validation(apierr.Field("/filter/"+k, "unknown_field", "Unsupported filter: "+k))
		}
	}
	st, err := str("status")
	if err != nil {
		return f, err
	}
	if st != "" {
		for _, x := range strings.Split(st, ",") {
			f.statuses = append(f.statuses, strings.TrimSpace(x))
		}
	}
	gid, err := str("group_id")
	if err != nil {
		return f, err
	}
	if gid != "" {
		id, err := uuid.Parse(gid)
		if err != nil {
			return f, apierr.Validation(apierr.Field("/filter/group_id", "invalid_format", "Invalid group_id"))
		}
		f.groupID = &id
	}
	if f.q, err = str("q"); err != nil {
		return f, err
	}
	return f, nil
}

// Write streams users row by row (no full load), filtered as GET /users (see usersFilter).
func (u usersExport) Write(ctx context.Context, params map[string]any, emit func([]string) error) error {
	f, err := parseUsersFilter(params)
	if err != nil {
		return err
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.q) + "%"
	rows, err := u.pool().Query(ctx, `SELECT u.id::text, u.email, u.name, u.status, u.locale, u.created_at, u.last_login_at FROM core.users u
		WHERE (COALESCE(cardinality($1::text[]), 0) = 0 OR u.status = ANY($1::text[]))
		  AND ($2 = '' OR u.name ILIKE $3 OR u.email ILIKE $3)
		  AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM core.group_members gm WHERE gm.user_id = u.id AND gm.group_id = $4::uuid
		       AND (gm.expires_at IS NULL OR gm.expires_at > now())))
		ORDER BY u.created_at, u.id`, f.statuses, f.q, like, f.groupID)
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
