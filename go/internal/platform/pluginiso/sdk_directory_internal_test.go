package pluginiso

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/module"
)

// PR-10 unit tests of the Directory SDK without a database: cursors, limit clamping, error mapping and the
// capability pre-check (no query is sent for a view the plugin is not approved for).

type recQuerier struct {
	sql  []string
	args [][]any
	err  error
}

func (q *recQuerier) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	q.sql, q.args = append(q.sql, sql), append(q.args, args)
	if q.err != nil {
		return nil, q.err
	}
	return nil, errors.New("recQuerier: no rows")
}

func (q *recQuerier) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	q.sql, q.args = append(q.sql, sql), append(q.args, args)
	return errRow{q.err}
}

type errRow struct{ err error }

func (r errRow) Scan(...any) error {
	if r.err != nil {
		return r.err
	}
	return errors.New("recQuerier: no row")
}

func TestPR10_CursorRoundTrip(t *testing.T) {
	id := uuid.New()
	for _, name := range []string{"Nguyễn Văn An", "a|b", strings.Repeat("x", curMaxNameSize)} {
		c := encodeCursor(curUsers, id, name)
		gid, gname, err := decodeCursor(c, curUsers, true)
		if err != nil || gid != id || gname != name {
			t.Fatalf("round trip %q: %v %q %v", name, gid, gname, err)
		}
		if _, _, err := decodeCursor(c, curGroups, true); !errors.Is(err, module.ErrInvalidArgument) {
			t.Fatalf("users cursor accepted for groups: %v", err)
		}
	}
	m := encodeCursor(curMembers, id, "")
	if gid, _, err := decodeCursor(m, curMembers, false); err != nil || gid != id {
		t.Fatalf("membership cursor: %v", err)
	}
	for name, c := range map[string]module.Cursor{
		"not base64": "!!!", "short": "AXU", "too long": encodeCursor(curUsers, id, strings.Repeat("x", curMaxNameSize+1)),
		"nil id": encodeCursor(curUsers, uuid.Nil, "a"), "no name": encodeCursor(curUsers, id, ""),
		"bad utf8": encodeCursor(curUsers, id, "\xff"), "version": module.Cursor("Anut" + string(encodeCursor(curUsers, id, "a"))[4:]),
	} {
		if _, _, err := decodeCursor(c, curUsers, true); !errors.Is(err, module.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
	}
	if _, _, err := decodeCursor(encodeCursor(curMembers, id, "x"), curMembers, false); !errors.Is(err, module.ErrInvalidArgument) {
		t.Error("membership cursor with a name accepted")
	}
}

func TestPR10_LimitsSentToSQL(t *testing.T) {
	all := func() []string {
		return []string{"users_directory", "users_public", "groups_public", "group_members_public"}
	}
	ctx := context.Background()
	for _, c := range []struct {
		limit, want int
		members     bool
	}{{0, 51, false}, {-3, 51, false}, {7, 8, false}, {99, 100, false}, {100, 100, false}, {101, 100, false}, {10000, 100, false},
		{0, 51, true}, {199, 200, true}, {200, 200, true}, {201, 200, true}} {
		q := &recQuerier{}
		d := DirectorySDK{Pool: q, Caps: all}.Directory()
		if c.members {
			_, _ = d.Memberships.MembersPage(ctx, uuid.New(), module.PageRequest{Limit: c.limit})
		} else {
			_, _ = d.Users.Page(ctx, module.PageRequest{Limit: c.limit})
		}
		// B2: one row more than the page (the look-ahead), capped at the SQL ceiling
		if len(q.args) != 1 || q.args[0][len(q.args[0])-1] != c.want {
			t.Errorf("limit %d (members %v): sent %v, want %d", c.limit, c.members, q.args, c.want)
		}
	}
	// GetMany: duplicates and uuid.Nil dropped before the query; more than 500 distinct refused without a query
	q := &recQuerier{}
	u := DirectorySDK{Pool: q, Caps: all}.Directory().Users
	id := uuid.New()
	_, _ = u.GetMany(ctx, []uuid.UUID{id, id, uuid.Nil})
	if len(q.args) != 1 || len(q.args[0][0].([]uuid.UUID)) != 1 {
		t.Fatalf("GetMany dedupe: %v", q.args)
	}
	ids := make([]uuid.UUID, module.DirectoryMaxBatch+1)
	for i := range ids {
		ids[i] = uuid.New()
	}
	if _, err := u.GetMany(ctx, ids); !errors.Is(err, module.ErrInvalidArgument) || len(q.sql) != 1 {
		t.Fatalf("GetMany 501: %v (%d queries)", err, len(q.sql))
	}
	if m, err := u.GetMany(ctx, nil); err != nil || m == nil || len(q.sql) != 1 {
		t.Fatalf("GetMany empty: %v %v", m, err)
	}
	// view choice: users_directory when approved, else users_public
	q2 := &recQuerier{}
	_, _ = DirectorySDK{Pool: q2, Caps: func() []string { return []string{"users_public"} }}.Directory().Users.Get(ctx, id)
	if len(q2.sql) != 1 || !strings.Contains(q2.sql[0], "core_api.users_public") {
		t.Fatalf("Get with users_public only: %v", q2.sql)
	}
}

func TestPR10_PreCheckSendsNothing(t *testing.T) {
	ctx := context.Background()
	q := &recQuerier{}
	s := DirectorySDK{Pool: q, Caps: func() []string { return nil }}
	d := s.Directory()
	id := uuid.New()
	errs := []error{}
	add := func(_ any, err error) { errs = append(errs, err) }
	add(d.Users.Get(ctx, id))
	add(d.Users.GetMany(ctx, []uuid.UUID{id}))
	add(d.Users.Search(ctx, "a", module.PageRequest{}))
	add(d.Users.Page(ctx, module.PageRequest{}))
	add(d.Groups.Get(ctx, id))
	add(d.Groups.Search(ctx, "a", module.PageRequest{}))
	add(d.Groups.Page(ctx, module.PageRequest{}))
	add(d.Memberships.MembersPage(ctx, id, module.PageRequest{}))
	add(d.Memberships.UserGroupsPage(ctx, id, module.PageRequest{}))
	add(d.Memberships.HasMember(ctx, id, id))
	add(s.Stats().AuditRange(ctx, module.StatsRange{}))
	add(s.Stats().LoginsRange(ctx, module.StatsRange{}))
	for i, err := range errs {
		if !errors.Is(err, module.ErrPermissionDenied) {
			t.Errorf("call %d: %v, want ErrPermissionDenied", i, err)
		}
	}
	if len(q.sql) != 0 {
		t.Fatalf("queries sent without the capability: %v", q.sql)
	}
	// nil Caps refuses too (never "everything")
	if _, err := (DirectorySDK{Pool: q}).Directory().Users.Page(ctx, module.PageRequest{}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("nil Caps: %v", err)
	}
}

func TestPR10_ErrorMapping(t *testing.T) {
	bg := context.Background()
	cancelled, cancel := context.WithCancel(bg)
	cancel()
	pg := func(code string) error { return &pgconn.PgError{Code: code, Message: "core_api: boom"} }
	for name, c := range map[string]struct {
		ctx   context.Context
		err   error
		check func(error) bool
	}{
		"42501": {bg, pg("42501"), func(e error) bool { return errors.Is(e, module.ErrPermissionDenied) }},
		"22023": {bg, pg("22023"), func(e error) bool {
			return errors.Is(e, module.ErrInvalidArgument) && strings.Contains(e.Error(), "boom")
		}},
		"54000": {bg, pg("54000"), func(e error) bool { return errors.Is(e, module.ErrInvalidArgument) }},
		"57014": {bg, pg("57014"), func(e error) bool {
			return errors.Is(e, module.ErrUnavailable) && errors.Is(e, context.DeadlineExceeded)
		}},
		"08006": {bg, pg("08006"), func(e error) bool { return errors.Is(e, module.ErrUnavailable) }},
		"53300": {bg, pg("53300"), func(e error) bool { return errors.Is(e, module.ErrUnavailable) }},
		"57P01": {bg, pg("57P01"), func(e error) bool { return errors.Is(e, module.ErrUnavailable) }},
		"other code": {bg, pg("XX000"), func(e error) bool {
			return !errors.Is(e, module.ErrUnavailable) && strings.Contains(e.Error(), "XX000")
		}},
		"deadline": {bg, fmt.Errorf("x: %w", context.DeadlineExceeded), func(e error) bool {
			return errors.Is(e, module.ErrUnavailable) && errors.Is(e, context.DeadlineExceeded)
		}},
		"cancelled":   {cancelled, pg("57014"), func(e error) bool { return errors.Is(e, context.Canceled) && !errors.Is(e, module.ErrUnavailable) }},
		"connect":     {bg, &pgconn.ConnectError{}, func(e error) bool { return errors.Is(e, module.ErrUnavailable) }},
		"plain error": {bg, errors.New("plain"), func(e error) bool { return !errors.Is(e, module.ErrUnavailable) }},
	} {
		if got := mapDirErr(c.ctx, "core_read:x", c.err); !c.check(got) {
			t.Errorf("%s: %v", name, got)
		}
	}
	var pe *module.PermissionError
	if !errors.As(mapDirErr(bg, "core_read:users_directory", pg("42501")), &pe) || pe.Permission != "core_read:users_directory" {
		t.Fatal("42501 does not name the capability")
	}
	if mapDirErr(bg, "", nil) != nil {
		t.Fatal("nil mapped")
	}
}

// TestB2_PagedLookAhead: Next only when a row follows the page, for 0, 1, 49, 50, 51, 99, 100, 101 rows at page size 50
// and at the SQL ceiling of 100 (where the look-ahead is a one-row probe), with no COUNT: every page is walked.
func TestB2_PagedLookAhead(t *testing.T) {
	next := func(x int) module.Cursor { return module.Cursor(fmt.Sprint(x)) }
	for _, c := range []struct{ size, hardMax int }{{50, 100}, {100, 100}, {50, 101}, {100, 101}} {
		for _, total := range []int{0, 1, 49, 50, 51, 99, 100, 101, 200, 201} {
			queries := 0
			fetch := func(limit int, after *int) ([]int, error) {
				queries++
				if limit > c.hardMax {
					t.Fatalf("limit %d above the ceiling %d", limit, c.hardMax)
				}
				start := 0
				if after != nil {
					start = *after + 1
				}
				var out []int
				for i := start; i < total && len(out) < limit; i++ {
					out = append(out, i)
				}
				return out, nil
			}
			cur, seen, pages := (*int)(nil), 0, 0
			for {
				pg, err := paged(c.size, c.hardMax, func(limit int, after *int) ([]int, error) {
					if after == nil {
						after = cur
					}
					return fetch(limit, after)
				}, next)
				if err != nil {
					t.Fatal(err)
				}
				if pg.Items == nil {
					t.Fatalf("size %d max %d total %d: nil Items", c.size, c.hardMax, total)
				}
				pages++
				seen += len(pg.Items)
				if len(pg.Items) == 0 && pages > 1 {
					t.Fatalf("size %d max %d total %d: empty last page", c.size, c.hardMax, total)
				}
				if pg.HasMore() != (seen < total) {
					t.Fatalf("size %d max %d total %d page %d: HasMore %v with %d of %d seen", c.size, c.hardMax, total, pages, pg.HasMore(), seen, total)
				}
				if !pg.HasMore() {
					break
				}
				last := pg.Items[len(pg.Items)-1]
				cur = &last
			}
			if seen != total {
				t.Fatalf("size %d max %d total %d: saw %d", c.size, c.hardMax, total, seen)
			}
			if want := max(1, (total+c.size-1)/c.size); pages != want {
				t.Errorf("size %d max %d total %d: %d pages, want %d", c.size, c.hardMax, total, pages, want)
			}
		}
	}
}

// The look-ahead is one query for a page below the ceiling; at the ceiling a full page costs one probe, a short one none.
func TestB2_PagedQueryCount(t *testing.T) {
	count := func(size, hardMax, rows int) int {
		n := 0
		_, _ = paged(size, hardMax, func(limit int, after *int) ([]int, error) {
			n++
			return make([]int, min(limit, rows)), nil
		}, func(int) module.Cursor { return "c" })
		return n
	}
	if n := count(50, 100, 80); n != 1 {
		t.Errorf("below the ceiling: %d queries", n)
	}
	if n := count(100, 100, 100); n != 2 {
		t.Errorf("full page at the ceiling: %d queries, want 2 (probe)", n)
	}
	if n := count(100, 100, 40); n != 1 {
		t.Errorf("short page at the ceiling: %d queries", n)
	}
	if n := count(100, 101, 100); n != 1 {
		t.Errorf("direct reader at 100: %d queries, want 1", n)
	}
}
