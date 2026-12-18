package pluginiso

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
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
	// Direct reads core.users / core.groups / core.group_members with the same statements the core_api functions run
	// (same matching, order, keyset, limits, errors) instead of calling the functions: for a trusted plugin, whose pool
	// is the core role. The role has no EXECUTE on core_api and gets none (plan v2 A3); the approved core_read in Caps
	// is the only row gate, the Go counterpart of core.plugin_may_read. No Stats (the functions refuse a core role).
	Direct bool
}

// NewDirectorySDK returns the SDK on pool with the effective core_read of caps.
func NewDirectorySDK(pool *pgxpool.Pool, caps func() []string) DirectorySDK {
	return DirectorySDK{Pool: pool, Caps: caps}
}

// NewTrustedDirectorySDK returns the SDK of a trusted (in-process) plugin on pool, which must be on the core role:
// the same readers as NewDirectorySDK, answering from core.* directly (DirectorySDK.Direct).
func NewTrustedDirectorySDK(pool dirQuerier, caps func() []string) DirectorySDK {
	return DirectorySDK{Pool: pool, Caps: caps, Direct: true}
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

// paged builds one page with a look-ahead row (no COUNT, plan v2 B2): it asks for n+1 rows, returns n and sets Next
// only when the extra row exists, so the last page never has a Next and a following empty page cannot happen. When
// n is already the largest LIMIT one query may carry (hardMax: the SQL ceiling of a core_api function), a full page is
// followed by one probe query of one row after its last row. fetch(limit, nil) reads from the caller's cursor,
// fetch(1, &last) from after last.
func paged[T any](n, hardMax int, fetch func(limit int, after *T) ([]T, error), next func(T) module.Cursor) (module.Page[T], error) {
	rows, err := fetch(min(n+1, hardMax), nil)
	if err != nil {
		return module.Page[T]{Items: []T{}}, err
	}
	more := len(rows) > n
	if more {
		rows = rows[:n]
	} else if len(rows) == n && n >= hardMax && n > 0 {
		probe, err := fetch(1, &rows[n-1])
		if err != nil {
			return module.Page[T]{Items: []T{}}, err
		}
		more = len(probe) > 0
	}
	p := module.Page[T]{Items: rows}
	if p.Items == nil {
		p.Items = []T{}
	}
	if more && len(rows) > 0 {
		p.Next = next(rows[len(rows)-1])
	}
	return p, nil
}

// fetchMax is the largest LIMIT of one query for a call whose page size is capped at ceiling: the function ceiling for
// the isolated SDK, one more for the direct queries (they have no ceiling, so the look-ahead row always fits).
func (s DirectorySDK) fetchMax(ceiling int) int {
	if s.Direct {
		return ceiling + 1
	}
	return ceiling
}

// sqlArgs numbers the parameters of a generated statement (an unreferenced parameter has no type).
type sqlArgs []any

func (a *sqlArgs) add(v any) string {
	*a = append(*a, v)
	return fmt.Sprintf("$%d", len(*a))
}

var uuidText = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// searchSpec is a search text prepared for the direct queries, with the checks core.core_api_search_term and the
// uuid branch of the core_api functions make (the isolated SDK sends the raw text, the function checks it).
type searchSpec struct {
	raw  string
	id   uuid.UUID // a query that is a uuid finds that row (first page only)
	isID bool
	term string // folded, LIKE-escaped; empty for the isolated SDK
}

func (s DirectorySDK) prepSearch(ctx context.Context, q string) (searchSpec, error) {
	if err := searchText(q); err != nil {
		return searchSpec{}, err
	}
	sp := searchSpec{raw: q}
	if !s.Direct {
		return sp, nil
	}
	if t := strings.Trim(q, " "); uuidText.MatchString(t) {
		sp.id, sp.isID = uuid.MustParse(t), true
		return sp, nil
	}
	var folded string
	cctx, cancel := s.ctx(ctx)
	defer cancel()
	if err := s.Pool.QueryRow(cctx, `SELECT core.name_fold(btrim(regexp_replace($1::text, '\s+', ' ', 'g')))`, q).Scan(&folded); err != nil {
		return sp, mapDirErr(ctx, "", err)
	}
	if n := utf8.RuneCountInString(folded); n == 0 || n > 100 {
		return sp, fmt.Errorf("directory: search text must have 1 to 100 characters: %w", module.ErrInvalidArgument)
	}
	sp.term = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(folded)
	return sp, nil
}

// queryNoScan is query for the direct search statements: inside a transaction with sequential and bitmap scans off
// (what the core_api search functions set on themselves) and with an unnamed statement, so the planner sees the
// values and a LIKE prefix stays an index range. Without a transaction source (unit tests) it is plain query.
func queryNoScan[T any](ctx context.Context, s DirectorySDK, perm string, scan func(pgx.CollectableRow) (T, error), sql string, args []any) ([]T, error) {
	b, ok := s.Pool.(interface {
		Begin(context.Context) (pgx.Tx, error)
	})
	if !ok {
		return query(ctx, s, perm, scan, sql, args...)
	}
	cctx, cancel := s.ctx(ctx)
	defer cancel()
	tx, err := b.Begin(cctx)
	if err != nil {
		return nil, mapDirErr(ctx, perm, err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, set := range []string{`SET LOCAL enable_seqscan = off`, `SET LOCAL enable_bitmapscan = off`} {
		if _, err := tx.Exec(cctx, set); err != nil {
			return nil, mapDirErr(ctx, perm, err)
		}
	}
	rows, err := tx.Query(cctx, sql, append([]any{pgx.QueryExecModeExec}, args...)...)
	if err != nil {
		return nil, mapDirErr(ctx, perm, err)
	}
	out, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, mapDirErr(ctx, perm, err)
	}
	return out, nil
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
	rel := func(view, cols string) string {
		if u.s.Direct {
			return `SELECT id, name, status, ` + cols + ` FROM core.users WHERE id = ANY($1)`
		}
		return `SELECT id, name, status, ` + cols + ` FROM core_api.` + view + ` WHERE id = ANY($1)`
	}
	switch {
	case u.s.has("users_directory"):
		return rel("users_directory", "created_at"), "core_read:users_directory", nil
	case u.s.has("users_public"):
		return rel("users_public", "NULL::timestamptz"), "core_read:users_public", nil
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

const permUsersDir = "core_read:users_directory"

// likeEscape matches the backslash escapes of searchSpec.term; the walk compares the unescaped text.
var likeEscape = regexp.MustCompile(`\\(.)`)

// wordSearch is the statement of core_api.users_search / groups_search (202612281300_directory_word_search.sql) over the
// core tables, for the trusted adapter that must not EXECUTE core_api functions (decision A3): the same matching, order and
// keyset, and the same choice of path (prefix range; word-suffix index when the term has fewer than probe entries; else
// an in-order walk of the name index bounded at walk entries, and the word-suffix index when the walk finds fewer than
// limit). It is a mirror: TestA3_TrustedDirectoryParity compares it with the functions.
type wordSearch struct {
	tbl, words, idCol string // users / user_name_words / user_id
	cols, outCols     string
	probe, walk       int
}

func (w wordSearch) sql(term string, name, id any, limit int) (string, []any) {
	var a sqlArgs
	like := a.add(term+"%") + "::text"
	raw := a.add(" "+likeEscape.ReplaceAllString(term, "$1")) + "::text"
	lim := a.add(limit) + "::int"
	keyP, keyW, keyT := "", "", ""
	if name != nil {
		n, i := a.add(name), a.add(id)
		cur := fmt.Sprintf(`(core.name_fold(t.name) COLLATE "C", t.id) > (core.name_fold(%s::text) COLLATE "C", %s::uuid)`, n, i)
		keyP, keyW = " AND "+cur, " WHERE "+cur
		keyT = fmt.Sprintf(` AND (w.key, w.%s) > (core.name_fold(%s::text) COLLATE "C", %s::uuid)`, w.idCol, n, i)
	}
	fold := `core.name_fold(t.name) COLLATE "C"`
	ncols := strings.Count(w.cols, ",") + 3 // the position of k in the select list: t.id, the columns, then k
	return fmt.Sprintf(`WITH probe AS (SELECT count(*) AS c FROM (SELECT 1 FROM core.%[1]s w WHERE w.suffix LIKE %[2]s AND w.key NOT LIKE %[2]s%[3]s LIMIT %[4]d) p),
hits AS (SELECT x.id FROM (SELECT t.id, %[5]s AS k FROM core.%[6]s t%[7]s ORDER BY 2, 1 LIMIT %[8]d) x
          WHERE (SELECT c FROM probe) >= %[4]d AND strpos(x.k, %[9]s) > 0 AND x.k NOT LIKE %[2]s LIMIT %[10]s),
mode AS (SELECT NOT ((SELECT c FROM probe) >= %[4]d AND (SELECT count(*) FROM hits) >= %[10]s) AS words)
SELECT s.id, %[11]s FROM (
 (SELECT t.id, %[12]s, %[5]s AS k FROM core.%[6]s t WHERE %[5]s LIKE %[2]s%[13]s ORDER BY %[14]d, 1 LIMIT %[10]s)
 UNION ALL (SELECT t.id, %[12]s, %[5]s FROM core.%[6]s t WHERE t.id IN (SELECT id FROM hits) AND NOT (SELECT words FROM mode))
 UNION ALL (SELECT t.id, %[12]s, x.key FROM (SELECT DISTINCT w.key, w.%[15]s FROM core.%[1]s w
             WHERE (SELECT words FROM mode) AND w.suffix LIKE %[2]s AND w.key NOT LIKE %[2]s%[3]s ORDER BY 1, 2 LIMIT %[10]s) x
            JOIN core.%[6]s t ON t.id = x.%[15]s)
) s ORDER BY s.k, s.id LIMIT %[10]s`,
		w.words, like, keyT, w.probe, fold, w.tbl, keyW, w.walk, raw, lim, w.outCols, w.cols, keyP, ncols, w.idCol), a
}

var usersWord = wordSearch{tbl: "users", words: "user_name_words", idCol: "user_id", cols: "t.name, t.status, t.created_at",
	outCols: "s.name, s.status, s.created_at", probe: 1500, walk: 20000}

func usersSearchSQL(term string, name, id any, limit int) (string, []any) {
	return usersWord.sql(term, name, id, limit)
}

func (u dirUsers) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	empty := module.Page[module.DirectoryUser]{Items: []module.DirectoryUser{}}
	if err := u.s.need("users_directory"); err != nil {
		return empty, err
	}
	sp, err := u.s.prepSearch(ctx, q)
	if err != nil {
		return empty, err
	}
	name, id, err := keyset(p, curUsers)
	if err != nil {
		return empty, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	return paged(n, u.s.fetchMax(module.DirectoryMaxLimit), func(limit int, after *module.DirectoryUser) ([]module.DirectoryUser, error) {
		nm, idv := name, id
		if after != nil {
			nm, idv = after.Name, after.ID
		}
		switch {
		case !u.s.Direct:
			return query(ctx, u.s, permUsersDir, scanDirUser, `SELECT id, name, status, created_at FROM core_api.users_search($1, $2, $3, $4)`, q, nm, idv, limit)
		case sp.isID:
			if nm != nil {
				return nil, nil
			}
			return query(ctx, u.s, permUsersDir, scanDirUser, `SELECT id, name, status, created_at FROM core.users WHERE id = $1`, sp.id)
		}
		sql, args := usersSearchSQL(sp.term, nm, idv, limit)
		return queryNoScan(ctx, u.s, permUsersDir, scanDirUser, sql, args)
	}, userNext)
}

func (u dirUsers) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	empty := module.Page[module.DirectoryUser]{Items: []module.DirectoryUser{}}
	if err := u.s.need("users_directory"); err != nil {
		return empty, err
	}
	name, id, err := keyset(p, curUsers)
	if err != nil {
		return empty, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	return paged(n, u.s.fetchMax(module.DirectoryMaxLimit), func(limit int, after *module.DirectoryUser) ([]module.DirectoryUser, error) {
		nm, idv := name, id
		if after != nil {
			nm, idv = after.Name, after.ID
		}
		if !u.s.Direct {
			return query(ctx, u.s, permUsersDir, scanDirUser, `SELECT id, name, status, created_at FROM core_api.users_page($1, $2, $3)`, nm, idv, limit)
		}
		if nm == nil {
			return query(ctx, u.s, permUsersDir, scanDirUser, `SELECT id, name, status, created_at FROM core.users u
 ORDER BY core.name_fold(u.name) COLLATE "C", u.id LIMIT $1::int`, limit)
		}
		return query(ctx, u.s, permUsersDir, scanDirUser, `SELECT id, name, status, created_at FROM core.users u
 WHERE (core.name_fold(u.name) COLLATE "C", u.id) > (core.name_fold($1::text) COLLATE "C", $2::uuid)
 ORDER BY core.name_fold(u.name) COLLATE "C", u.id LIMIT $3::int`, nm, idv, limit)
	}, userNext)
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
	sql := `SELECT id, name, source FROM core_api.groups_public WHERE id = ANY($1)`
	if g.s.Direct {
		sql = `SELECT id, name, source FROM core.groups WHERE id = ANY($1)`
	}
	rows, err := query(ctx, g.s, permGroups, scanDirGroup, sql, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]module.DirectoryGroup, len(rows))
	for _, x := range rows {
		out[x.ID] = x
	}
	return out, nil
}

var groupsWord = wordSearch{tbl: "groups", words: "group_name_words", idCol: "group_id", cols: "t.name, t.source",
	outCols: "s.name, s.source", probe: 600, walk: 10000}

func groupsSearchSQL(term string, name, id any, limit int) (string, []any) {
	return groupsWord.sql(term, name, id, limit)
}

func (g dirGroups) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	empty := module.Page[module.DirectoryGroup]{Items: []module.DirectoryGroup{}}
	if err := g.s.need("groups_public"); err != nil {
		return empty, err
	}
	sp, err := g.s.prepSearch(ctx, q)
	if err != nil {
		return empty, err
	}
	name, id, err := keyset(p, curGroups)
	if err != nil {
		return empty, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	return paged(n, g.s.fetchMax(module.DirectoryMaxLimit), func(limit int, after *module.DirectoryGroup) ([]module.DirectoryGroup, error) {
		nm, idv := name, id
		if after != nil {
			nm, idv = after.Name, after.ID
		}
		switch {
		case !g.s.Direct:
			return query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core_api.groups_search($1, $2, $3, $4)`, q, nm, idv, limit)
		case sp.isID:
			if nm != nil {
				return nil, nil
			}
			return query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core.groups WHERE id = $1`, sp.id)
		}
		sql, args := groupsSearchSQL(sp.term, nm, idv, limit)
		return queryNoScan(ctx, g.s, permGroups, scanDirGroup, sql, args)
	}, groupNext)
}

func (g dirGroups) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	empty := module.Page[module.DirectoryGroup]{Items: []module.DirectoryGroup{}}
	if err := g.s.need("groups_public"); err != nil {
		return empty, err
	}
	name, id, err := keyset(p, curGroups)
	if err != nil {
		return empty, err
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	return paged(n, g.s.fetchMax(module.DirectoryMaxLimit), func(limit int, after *module.DirectoryGroup) ([]module.DirectoryGroup, error) {
		nm, idv := name, id
		if after != nil {
			nm, idv = after.Name, after.ID
		}
		if !g.s.Direct {
			return query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core_api.groups_page($1, $2, $3)`, nm, idv, limit)
		}
		if nm == nil {
			return query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core.groups g
 ORDER BY core.name_fold(g.name) COLLATE "C", g.id LIMIT $1::int`, limit)
		}
		return query(ctx, g.s, permGroups, scanDirGroup, `SELECT id, name, source FROM core.groups g
 WHERE (core.name_fold(g.name) COLLATE "C", g.id) > (core.name_fold($1::text) COLLATE "C", $2::uuid)
 ORDER BY core.name_fold(g.name) COLLATE "C", g.id LIMIT $3::int`, nm, idv, limit)
	}, groupNext)
}

// ---- memberships ----

type dirMemberships struct{ s DirectorySDK }

const permMembers = "core_read:group_members_public"

func scanMembership(r pgx.CollectableRow) (module.GroupMembership, error) {
	var m module.GroupMembership
	return m, r.Scan(&m.GroupID, &m.UserID)
}

// membershipPage: fn is the core_api function, col the key column of core.group_members ("user_id" for the members of
// a group, "group_id" for the groups of a user) and by the filtered one.
func (d dirMemberships) membershipPage(ctx context.Context, fn, by, col string, kind byte, of uuid.UUID, p module.PageRequest,
	next func(module.GroupMembership) uuid.UUID) (module.Page[module.GroupMembership], error) {
	empty := module.Page[module.GroupMembership]{Items: []module.GroupMembership{}}
	if err := d.s.need("group_members_public"); err != nil {
		return empty, err
	}
	var after any
	if p.After != "" {
		id, _, err := decodeCursor(p.After, kind, false)
		if err != nil {
			return empty, err
		}
		after = id
	}
	n := module.ClampLimit(p.Limit, module.DirectoryMaxMembershipLimit)
	return paged(n, d.s.fetchMax(module.DirectoryMaxMembershipLimit), func(limit int, last *module.GroupMembership) ([]module.GroupMembership, error) {
		a := after
		if last != nil {
			a = next(*last)
		}
		if !d.s.Direct {
			return query(ctx, d.s, permMembers, scanMembership, `SELECT group_id, user_id FROM core_api.`+fn+`($1, $2, $3)`, of, a, limit)
		}
		const live = ` AND (m.expires_at IS NULL OR m.expires_at > now())`
		if a == nil {
			return query(ctx, d.s, permMembers, scanMembership, `SELECT group_id, user_id FROM core.group_members m
 WHERE m.`+by+` = $1`+live+` ORDER BY m.`+col+` LIMIT $2::int`, of, limit)
		}
		return query(ctx, d.s, permMembers, scanMembership, `SELECT group_id, user_id FROM core.group_members m
 WHERE m.`+by+` = $1 AND m.`+col+` > $2::uuid`+live+` ORDER BY m.`+col+` LIMIT $3::int`, of, a, limit)
	}, func(m module.GroupMembership) module.Cursor { return encodeCursor(kind, next(m), "") })
}

func (d dirMemberships) MembersPage(ctx context.Context, groupID uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return d.membershipPage(ctx, "group_members_page", "group_id", "user_id", curMembers, groupID, p, func(m module.GroupMembership) uuid.UUID { return m.UserID })
}

func (d dirMemberships) UserGroupsPage(ctx context.Context, userID uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return d.membershipPage(ctx, "user_groups_page", "user_id", "group_id", curUserGroups, userID, p, func(m module.GroupMembership) uuid.UUID { return m.GroupID })
}

func (d dirMemberships) HasMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error) {
	if err := d.s.need("group_members_public"); err != nil {
		return false, err
	}
	cctx, cancel := d.s.ctx(ctx)
	defer cancel()
	sql := `SELECT core_api.group_has_member($1, $2)`
	if d.s.Direct {
		sql = `SELECT EXISTS (SELECT 1 FROM core.group_members m WHERE m.group_id = $1 AND m.user_id = $2 AND (m.expires_at IS NULL OR m.expires_at > now()))`
	}
	var ok bool
	if err := d.s.Pool.QueryRow(cctx, sql, groupID, userID).Scan(&ok); err != nil {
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
