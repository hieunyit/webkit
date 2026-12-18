package pluginiso

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
)

// Directory SDK of an isolated plugin (PR-10, module/directory.go): the core_api directory functions and views on
// the plugin's OWN pool, so every call runs as webkit_plugin_<id> and the grants of PR-04 and core.plugin_may_read
// decide. Before the query, the effective (approved) core_read of the plugin is checked, which only refuses earlier
// what the database refuses too (a narrowed approval loses EXECUTE and the row gate); it never allows anything.

// dirQuerier is the plugin pool (*pgxpool.Pool); an interface for the unit tests.
type dirQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DirectorySDK builds the readers of module.Directory and module.CoreStats for one plugin.
type DirectorySDK struct {
	Pool dirQuerier
	// Caps returns the effective core_read list (manifest narrowed to the approval) on every call.
	Caps func() []string
	// Timeout of one call when ctx has no earlier deadline (default module.DirectoryTimeout).
	Timeout time.Duration
	// Now is the clock of the default statistics range (default time.Now).
	Now func() time.Time
}

// NewDirectorySDK returns the SDK on pool with the effective core_read of caps.
func NewDirectorySDK(pool *pgxpool.Pool, caps func() []string) DirectorySDK {
	return DirectorySDK{Pool: pool, Caps: caps}
}

// Directory returns the three readers.
func (s DirectorySDK) Directory() module.Directory {
	return module.Directory{Users: dirUsers{s}, Groups: dirGroups{s}, Memberships: dirMemberships{s}}
}

// Stats returns the statistics reader.
func (s DirectorySDK) Stats() module.CoreStats { return coreStats{s} }

func (s DirectorySDK) has(view string) bool {
	return s.Caps != nil && slices.Contains(s.Caps(), view)
}

func (s DirectorySDK) need(view string) error {
	if !s.has(view) {
		return &module.PermissionError{Permission: "core_read:" + view}
	}
	return nil
}

func (s DirectorySDK) ctx(ctx context.Context) (context.Context, context.CancelFunc) {
	t := s.Timeout
	if t <= 0 {
		t = module.DirectoryTimeout
	}
	if d, ok := ctx.Deadline(); ok && time.Until(d) <= t {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, t)
}

// mapDirErr turns a driver error into the SDK's error model: 42501 -> *module.PermissionError(perm), 22023/22021/
// 22P02/54000 -> module.ErrInvalidArgument, timeouts -> module.ErrUnavailable + context.DeadlineExceeded,
// connection and resource errors -> module.ErrUnavailable, a cancellation by the caller -> context.Canceled.
func mapDirErr(parent context.Context, perm string, err error) error {
	if err == nil {
		return nil
	}
	if parent.Err() != nil && errors.Is(parent.Err(), context.Canceled) {
		return fmt.Errorf("directory: %w", context.Canceled)
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch {
		case pe.Code == "42501":
			return &module.PermissionError{Permission: perm}
		case pe.Code == "22023" || pe.Code == "22021" || pe.Code == "22P02" || pe.Code == "54000":
			return fmt.Errorf("directory: %s: %w", strings.TrimPrefix(pe.Message, "core_api: "), module.ErrInvalidArgument)
		case pe.Code == "57014": // statement_timeout or a cancel sent because the call's deadline passed
			return fmt.Errorf("directory: %w: %w", module.ErrUnavailable, context.DeadlineExceeded)
		case strings.HasPrefix(pe.Code, "08"), strings.HasPrefix(pe.Code, "53"), strings.HasPrefix(pe.Code, "57P"):
			return fmt.Errorf("directory: %s: %w", pe.Code, module.ErrUnavailable)
		}
		return fmt.Errorf("directory: %w", err)
	}
	if errors.Is(err, context.DeadlineExceeded) || pgconn.Timeout(err) {
		return fmt.Errorf("directory: %w: %w", module.ErrUnavailable, context.DeadlineExceeded)
	}
	var ce *pgconn.ConnectError
	if errors.As(err, &ce) || pgconn.SafeToRetry(err) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("directory: %w", module.ErrUnavailable)
	}
	return fmt.Errorf("directory: %w", err)
}

// ---- cursors: base64url(version 1, kind, 16-byte id, name bytes); not signed: a cursor only positions the
// plugin's own keyset walk, which the plugin could start anywhere with raw SQL anyway. ----

const (
	curUsers       = 'u'
	curGroups      = 'g'
	curMembers     = 'm'
	curUserGroups  = 'n'
	curVersion     = 1
	curMaxNameSize = 1024
)

func encodeCursor(kind byte, id uuid.UUID, name string) module.Cursor {
	b := make([]byte, 0, 18+len(name))
	b = append(b, curVersion, kind)
	b = append(b, id[:]...)
	b = append(b, name...)
	return module.Cursor(base64.RawURLEncoding.EncodeToString(b))
}

func decodeCursor(c module.Cursor, kind byte, named bool) (uuid.UUID, string, error) {
	bad := fmt.Errorf("directory: malformed cursor: %w", module.ErrInvalidArgument)
	b, err := base64.RawURLEncoding.DecodeString(string(c))
	if err != nil || len(b) < 18 || b[0] != curVersion || b[1] != kind || len(b) > 18+curMaxNameSize {
		return uuid.Nil, "", bad
	}
	id, _ := uuid.FromBytes(b[2:18])
	name := string(b[18:])
	if (named && (name == "" || !utf8.ValidString(name))) || (!named && name != "") || id == uuid.Nil {
		return uuid.Nil, "", bad
	}
	return id, name, nil
}

// keyset returns the (name, id) SQL arguments of a page request (NULL, NULL for the first page).
func keyset(p module.PageRequest, kind byte) (any, any, error) {
	if p.After == "" {
		return nil, nil, nil
	}
	id, name, err := decodeCursor(p.After, kind, true)
	if err != nil {
		return nil, nil, err
	}
	return name, id, nil
}

func searchText(q string) error {
	if strings.TrimSpace(q) == "" || !utf8.ValidString(q) {
		return fmt.Errorf("directory: search text must not be empty: %w", module.ErrInvalidArgument)
	}
	return nil
}

func batchIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup || id == uuid.Nil {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) > module.DirectoryMaxBatch {
		return nil, fmt.Errorf("directory: %d ids, at most %d per call (module.LoadUsers chunks): %w",
			len(out), module.DirectoryMaxBatch, module.ErrInvalidArgument)
	}
	return out, nil
}

// query runs sql and scans every row with scan.
func query[T any](ctx context.Context, s DirectorySDK, perm string, scan func(pgx.CollectableRow) (T, error), sql string, args ...any) ([]T, error) {
	cctx, cancel := s.ctx(ctx)
	defer cancel()
	rows, err := s.Pool.Query(cctx, sql, args...)
	if err != nil {
		return nil, mapDirErr(ctx, perm, err)
	}
	out, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, mapDirErr(ctx, perm, err)
	}
	return out, nil
}

func page[T any](items []T, limit int, next func(T) module.Cursor) module.Page[T] {
	p := module.Page[T]{Items: items}
	if p.Items == nil {
		p.Items = []T{}
	}
	if len(items) == limit && limit > 0 {
		p.Next = next(items[len(items)-1])
	}
	return p
}

// ---- users ----

type dirUsers struct{ s DirectorySDK }

func scanDirUser(r pgx.CollectableRow) (module.DirectoryUser, error) {
	var u module.DirectoryUser
	var created *time.Time
	if err := r.Scan(&u.ID, &u.Name, &u.Status, &created); err != nil {
		return u, err
	}
	if created != nil {
		u.CreatedAt = created.UTC()
	}
	return u, nil
}

// byID picks users_directory (with created_at) or users_public, else the PermissionError of users_public.
func (u dirUsers) byID() (string, string, error) {
	switch {
	case u.s.has("users_directory"):
		return `SELECT id, name, status, created_at FROM core_api.users_directory WHERE id = ANY($1)`, "core_read:users_directory", nil
	case u.s.has("users_public"):
		return `SELECT id, name, status, NULL::timestamptz FROM core_api.users_public WHERE id = ANY($1)`, "core_read:users_public", nil
	}
	return "", "", &module.PermissionError{Permission: "core_read:users_public"}
}

func (u dirUsers) Get(ctx context.Context, id uuid.UUID) (module.DirectoryUser, error) {
	m, err := u.GetMany(ctx, []uuid.UUID{id})
	if err != nil {
		return module.DirectoryUser{}, err
	}
	x, ok := m[id]
	if !ok {
		return module.DirectoryUser{}, module.ErrNotFound
	}
	return x, nil
}

func (u dirUsers) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]module.DirectoryUser, error) {
	sql, perm, err := u.byID()
	if err != nil {
		return nil, err
	}
	ids, err = batchIDs(ids)
	if err != nil || len(ids) == 0 {
		return map[uuid.UUID]module.DirectoryUser{}, err
	}
	rows, err := query(ctx, u.s, perm, scanDirUser, sql, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]module.DirectoryUser, len(rows))
	for _, x := range rows {
		out[x.ID] = x
	}
	return out, nil
}

func userNext(x module.DirectoryUser) module.Cursor { return encodeCursor(curUsers, x.ID, x.Name) }

func (u dirUsers) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	const perm = "core_read:users_directory"
	if err := u.s.need("users_directory"); err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	if err := searchText(q); err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	name, id, err := keyset(p, curUsers)
	if err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	rows, err := query(ctx, u.s, perm, scanDirUser,
		`SELECT id, name, status, created_at FROM core_api.users_search($1, $2, $3, $4)`, q, name, id, n)
	if err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	return page(rows, n, userNext), nil
}

func (u dirUsers) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	const perm = "core_read:users_directory"
	if err := u.s.need("users_directory"); err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	name, id, err := keyset(p, curUsers)
	if err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	rows, err := query(ctx, u.s, perm, scanDirUser,
		`SELECT id, name, status, created_at FROM core_api.users_page($1, $2, $3)`, name, id, n)
	if err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	return page(rows, n, userNext), nil
}

// ---- groups ----

type dirGroups struct{ s DirectorySDK }

const permGroups = "core_read:groups_public"

func scanDirGroup(r pgx.CollectableRow) (module.DirectoryGroup, error) {
	var g module.DirectoryGroup
	return g, r.Scan(&g.ID, &g.Name, &g.Source)
}

func groupNext(x module.DirectoryGroup) module.Cursor { return encodeCursor(curGroups, x.ID, x.Name) }

func (g dirGroups) Get(ctx context.Context, id uuid.UUID) (module.DirectoryGroup, error) {
	m, err := g.GetMany(ctx, []uuid.UUID{id})
	if err != nil {
		return module.DirectoryGroup{}, err
	}
	x, ok := m[id]
	if !ok {
		return module.DirectoryGroup{}, module.ErrNotFound
	}
	return x, nil
}

func (g dirGroups) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]module.DirectoryGroup, error) {
	if err := g.s.need("groups_public"); err != nil {
		return nil, err
	}
	ids, err := batchIDs(ids)
	if err != nil || len(ids) == 0 {
		return map[uuid.UUID]module.DirectoryGroup{}, err
	}
	rows, err := query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core_api.groups_public WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]module.DirectoryGroup, len(rows))
	for _, x := range rows {
		out[x.ID] = x
	}
	return out, nil
}

func (g dirGroups) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	if err := g.s.need("groups_public"); err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	if err := searchText(q); err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	name, id, err := keyset(p, curGroups)
	if err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	rows, err := query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core_api.groups_search($1, $2, $3, $4)`, q, name, id, n)
	if err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	return page(rows, n, groupNext), nil
}

func (g dirGroups) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	if err := g.s.need("groups_public"); err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	name, id, err := keyset(p, curGroups)
	if err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	rows, err := query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core_api.groups_page($1, $2, $3)`, name, id, n)
	if err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	return page(rows, n, groupNext), nil
}

// ---- memberships ----

type dirMemberships struct{ s DirectorySDK }

const permMembers = "core_read:group_members_public"

func scanMembership(r pgx.CollectableRow) (module.GroupMembership, error) {
	var m module.GroupMembership
	return m, r.Scan(&m.GroupID, &m.UserID)
}

func (d dirMemberships) membershipPage(ctx context.Context, fn string, kind byte, of uuid.UUID, p module.PageRequest,
	next func(module.GroupMembership) uuid.UUID) (module.Page[module.GroupMembership], error) {
	if err := d.s.need("group_members_public"); err != nil {
		return module.Page[module.GroupMembership]{}, err
	}
	var after any
	if p.After != "" {
		id, _, err := decodeCursor(p.After, kind, false)
		if err != nil {
			return module.Page[module.GroupMembership]{}, err
		}
		after = id
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxMembershipLimit)
	rows, err := query(ctx, d.s, permMembers, scanMembership, `SELECT group_id, user_id FROM core_api.`+fn+`($1, $2, $3)`, of, after, n)
	if err != nil {
		return module.Page[module.GroupMembership]{}, err
	}
	return page(rows, n, func(m module.GroupMembership) module.Cursor { return encodeCursor(kind, next(m), "") }), nil
}

func (d dirMemberships) MembersPage(ctx context.Context, groupID uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return d.membershipPage(ctx, "group_members_page", curMembers, groupID, p, func(m module.GroupMembership) uuid.UUID { return m.UserID })
}

func (d dirMemberships) UserGroupsPage(ctx context.Context, userID uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return d.membershipPage(ctx, "user_groups_page", curUserGroups, userID, p, func(m module.GroupMembership) uuid.UUID { return m.GroupID })
}

func (d dirMemberships) HasMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error) {
	if err := d.s.need("group_members_public"); err != nil {
		return false, err
	}
	cctx, cancel := d.s.ctx(ctx)
	defer cancel()
	var ok bool
	if err := d.s.Pool.QueryRow(cctx, `SELECT core_api.group_has_member($1, $2)`, groupID, userID).Scan(&ok); err != nil {
		return false, mapDirErr(ctx, permMembers, err)
	}
	return ok, nil
}

// ---- statistics ----

type coreStats struct{ s DirectorySDK }

func (c coreStats) now() time.Time {
	if c.s.Now != nil {
		return c.s.Now()
	}
	return time.Now()
}

func (c coreStats) AuditRange(ctx context.Context, r module.StatsRange) ([]module.AuditDayCount, error) {
	const perm = "core_read:stats_audit_daily"
	if err := c.s.need("stats_audit_daily"); err != nil {
		return nil, err
	}
	from, to, err := r.Resolve(c.now())
	if err != nil {
		return nil, err
	}
	return query(ctx, c.s, perm, func(r pgx.CollectableRow) (module.AuditDayCount, error) {
		var x module.AuditDayCount
		err := r.Scan(&x.Day, &x.Module, &x.Action, &x.Result, &x.N)
		x.Day = x.Day.UTC()
		return x, err
	}, `SELECT day, module, action, result, n FROM core_api.stats_audit_range($1::date, $2::date)`,
		from.Format(time.DateOnly), to.Format(time.DateOnly))
}

func (c coreStats) LoginsRange(ctx context.Context, r module.StatsRange) ([]module.LoginDayCount, error) {
	const perm = "core_read:stats_logins_daily"
	if err := c.s.need("stats_logins_daily"); err != nil {
		return nil, err
	}
	from, to, err := r.Resolve(c.now())
	if err != nil {
		return nil, err
	}
	return query(ctx, c.s, perm, func(r pgx.CollectableRow) (module.LoginDayCount, error) {
		var x module.LoginDayCount
		err := r.Scan(&x.Day, &x.Result, &x.N)
		x.Day = x.Day.UTC()
		return x, err
	}, `SELECT day, result, n FROM core_api.stats_logins_range($1::date, $2::date)`,
		from.Format(time.DateOnly), to.Format(time.DateOnly))
}
