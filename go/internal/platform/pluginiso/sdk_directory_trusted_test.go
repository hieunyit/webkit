package pluginiso_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// Plan v2 A3 and B2 (PR-15A): the Directory SDK of a trusted plugin answers from core.* on the core role with the
// statements of the core_api functions, and every page reads one row ahead. The isolated SDK (the plugin's own role,
// the functions) and the trusted one must give the same results and the same errors on the same data.

// noCoreAPI is the core pool as the trusted SDK sees it, failing the test on any statement that names core_api: the
// trusted path must not need EXECUTE on the functions (the app role has none in a split-role deployment).
type noCoreAPI struct {
	*pgxpool.Pool
	t *testing.T
}

func (p noCoreAPI) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "core_api") {
		p.t.Errorf("trusted directory statement uses core_api: %s", sql)
	}
	return p.Pool.Query(ctx, sql, args...)
}

func (p noCoreAPI) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "core_api") {
		p.t.Errorf("trusted directory statement uses core_api: %s", sql)
	}
	return p.Pool.QueryRow(ctx, sql, args...)
}

// trusted returns the sealed Deps of a trusted plugin: the direct SDK on the core pool with the core_read of caps.
func (e *sdkEnv) trusted(caps ...string) module.Deps {
	e.t.Helper()
	sdk := pluginiso.NewTrustedDirectorySDK(noCoreAPI{e.core, e.t}, static(caps...))
	return plugins.New(plugins.Config{}, nil).Seal(context.Background(), "zztrusted", module.Deps{Directory: sdk.Directory()}, nil)
}

func sameErr(a, b error) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if a == nil {
		return true
	}
	var pa, pb *module.PermissionError
	okA, okB := errors.As(a, &pa), errors.As(b, &pb)
	if okA || okB {
		return okA && okB && pa.Permission == pb.Permission
	}
	for _, s := range []error{module.ErrInvalidArgument, module.ErrNotFound, module.ErrUnavailable} {
		if errors.Is(a, s) != errors.Is(b, s) {
			return false
		}
	}
	return true
}

type dirOp struct {
	name string
	run  func(d module.Directory) (any, error)
}

// compare runs every op on both Directories and requires the same value and the same error class.
func compare(t *testing.T, label string, iso, tru module.Directory, ops []dirOp) {
	t.Helper()
	for _, op := range ops {
		ra, ea := op.run(iso)
		rb, eb := op.run(tru)
		if !sameErr(ea, eb) {
			t.Errorf("%s %s: isolated error %v, trusted error %v", label, op.name, ea, eb)
			continue
		}
		if ea == nil && !reflect.DeepEqual(ra, rb) {
			t.Errorf("%s %s: isolated %+v, trusted %+v", label, op.name, ra, rb)
		}
	}
}

func TestA3_TrustedDirectoryParity(t *testing.T) {
	e := sdkSetup(t)
	ctx := context.Background()
	tok := "zt"
	for range 8 {
		tok += string(rune('a' + rand.IntN(26)))
	}
	names := []string{tok + " Nguyễn Văn An", tok + " Nguyen Van Binh", tok + " ĐẶNG THỊ ÁNH", "Trần Thị " + tok + "bình", tok + "_50% off",
		tok + "  Dup   Space  Name", tok + "\tTab\tName", tok + "\u00a0Nbsp\u00a0Name", "  " + tok + " Lead Blank "}
	for range 5 {
		names = append(names, tok+" Lê Duy")
	}
	var ids []uuid.UUID
	for i, n := range names {
		id := uuid.New()
		ids = append(ids, id)
		if _, err := e.core.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, id, fmt.Sprintf("t%d.%s@example.com", i, tok), n); err != nil {
			t.Fatal(err)
		}
	}
	// B1: middle words, a repeated word, and fillers that saturate the in-order walk (users 20,000 / groups 10,000 entries are
	// too many to insert here; the probe threshold of 1,500 / 600 is what the fillers cross: the walk and the word index
	// give the same rows, which is what is compared)
	mid := []string{"Lê " + tok + " Hoa", "Phạm Văn " + tok + " Long " + tok + "x Thành", tok + " Văn An Khang"}
	for i, n := range mid {
		id := uuid.New()
		ids = append(ids, id)
		if _, err := e.core.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, id, fmt.Sprintf("m%d.%s@example.com", i, tok), n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.core.Exec(ctx, `INSERT INTO core.users (id, email, name)
		SELECT gen_random_uuid(), 'f' || g || '.' || $1 || '@example.com', 'Filler ' || $1 || ' common' || ' ' || g FROM generate_series(1, 1600) g`, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := e.core.Exec(ctx, `INSERT INTO core.groups (id, name)
		SELECT gen_random_uuid(), 'Filler ' || $1 || ' common ' || g FROM generate_series(1, 700) g`, tok); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.users WHERE email LIKE '%.' || $1 || '@example.com' AND name LIKE 'Filler %'`, tok)
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.groups WHERE name LIKE 'Filler ' || $1 || ' %'`, tok)
	})
	group, other := uuid.New(), uuid.New()
	for _, g := range []uuid.UUID{group, other} {
		if _, err := e.core.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, g, "Phòng Hà Nội "+tok+" "+g.String()[:4]); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range ids {
		if _, err := e.core.Exec(ctx, `INSERT INTO core.group_members (group_id, user_id) VALUES ($1, $2)`, group, u); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.core.Exec(ctx, `INSERT INTO core.group_members (group_id, user_id, expires_at) VALUES ($1, $2, now() - interval '1 day')`, other, ids[0]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.groups WHERE id = ANY($1)`, []uuid.UUID{group, other})
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.users WHERE id = ANY($1)`, ids)
	})

	// a cursor taken from the isolated SDK must work on the trusted one (same encoding, same order)
	iso := e.deps(sdkA, static(sdkAllViews...)).Directory
	tru := e.trusted(sdkAllViews...).Directory
	if !tru.Available() {
		t.Fatal("trusted Directory not wired")
	}
	first, err := iso.Users.Search(ctx, tok, module.PageRequest{Limit: 2})
	if err != nil || !first.HasMore() {
		t.Fatalf("first page: %+v %v", first, err)
	}
	// D3: whitespace in a stored name is folded like the query's (runs of blanks, tabs and newlines are one space), on
	// every path: isolated, trusted, and the fake that moduletest gives to plugin tests
	for _, c := range []struct{ q, want string }{{"dup space name", "Dup"}, {"space name", "Dup"}, {tok + " dup   space", "Dup"}, {"tab name", "Tab"}, {"lead blank", "Lead"}} {
		for who, d := range map[string]module.Directory{"isolated": iso, "trusted": tru} {
			pg, err := d.Users.Search(ctx, c.q, module.PageRequest{})
			if err != nil || len(pg.Items) != 1 || !strings.Contains(pg.Items[0].Name, c.want) {
				t.Errorf("D3 %s Users.Search(%q): %+v %v", who, c.q, pg.Items, err)
			}
		}
	}
	missing := uuid.New()
	var ops []dirOp
	add := func(name string, f func(d module.Directory) (any, error)) { ops = append(ops, dirOp{name, f}) }
	for _, q := range []string{tok + " nguyen van", "van an", "VĂN AN KHANG", "hoa", "long " + tok + "x", tok + "x thanh", "an", "common", "common 1", "filler " + tok + " common", "van", "ha noi", "noi " + tok, strings.ToUpper(tok) + " NGUYỄN VĂN AN", tok + " dang thi anh", tok + "binh", tok + " le duy",
		tok + "_50%", tok + " 50%", "dup space", "space name", "dup   space  name", "tab name", "tab\tname", "nbsp name", "nbsp\u00a0name", "lead blank", tok + " lead", "  " + tok + "   le   duy ", tok, tok + "zzz", "", "   ", strings.Repeat("a", 101), strings.Repeat("a", 100),
		ids[0].String(), strings.ToUpper(ids[1].String()), " " + ids[2].String() + " ", missing.String()} {
		for _, limit := range []int{0, 1, 3, 100, 101} {
			q, limit := q, limit
			add(fmt.Sprintf("Users.Search(%q, %d)", q, limit), func(d module.Directory) (any, error) {
				return d.Users.Search(ctx, q, module.PageRequest{Limit: limit})
			})
			add(fmt.Sprintf("Groups.Search(%q, %d)", q, limit), func(d module.Directory) (any, error) {
				return d.Groups.Search(ctx, q, module.PageRequest{Limit: limit})
			})
		}
	}
	add("Users.Search from a cursor", func(d module.Directory) (any, error) {
		return d.Users.Search(ctx, tok, module.PageRequest{Limit: 3, After: first.Next})
	})
	add("Users.Search uuid with a cursor", func(d module.Directory) (any, error) {
		return d.Users.Search(ctx, ids[0].String(), module.PageRequest{After: first.Next})
	})
	add("Users.Page", func(d module.Directory) (any, error) { return d.Users.Page(ctx, module.PageRequest{Limit: 7}) })
	add("Users.Page from a cursor", func(d module.Directory) (any, error) {
		return d.Users.Page(ctx, module.PageRequest{Limit: 7, After: first.Next})
	})
	add("Users.Page limit 100", func(d module.Directory) (any, error) { return d.Users.Page(ctx, module.PageRequest{Limit: 100}) })
	add("Groups.Page", func(d module.Directory) (any, error) { return d.Groups.Page(ctx, module.PageRequest{Limit: 5}) })
	add("Users.Page forged cursor", func(d module.Directory) (any, error) {
		return d.Users.Page(ctx, module.PageRequest{After: "bm90LWEtY3Vyc29y"})
	})
	add("Groups.Page with a users cursor", func(d module.Directory) (any, error) {
		return d.Groups.Page(ctx, module.PageRequest{After: first.Next})
	})
	add("Users.Get", func(d module.Directory) (any, error) { return d.Users.Get(ctx, ids[0]) })
	add("Users.Get unknown", func(d module.Directory) (any, error) { return d.Users.Get(ctx, missing) })
	add("Users.GetMany", func(d module.Directory) (any, error) {
		return d.Users.GetMany(ctx, append(slices.Clone(ids), ids[0], uuid.Nil, missing))
	})
	add("Users.GetMany none", func(d module.Directory) (any, error) { return d.Users.GetMany(ctx, nil) })
	add("Groups.Get", func(d module.Directory) (any, error) { return d.Groups.Get(ctx, group) })
	add("Groups.Get unknown", func(d module.Directory) (any, error) { return d.Groups.Get(ctx, missing) })
	add("Groups.GetMany", func(d module.Directory) (any, error) {
		return d.Groups.GetMany(ctx, []uuid.UUID{group, other, missing})
	})
	add("MembersPage", func(d module.Directory) (any, error) {
		return d.Memberships.MembersPage(ctx, group, module.PageRequest{Limit: 4})
	})
	add("MembersPage all", func(d module.Directory) (any, error) {
		return d.Memberships.MembersPage(ctx, group, module.PageRequest{})
	})
	add("MembersPage expired excluded", func(d module.Directory) (any, error) {
		return d.Memberships.MembersPage(ctx, other, module.PageRequest{})
	})
	add("UserGroupsPage", func(d module.Directory) (any, error) {
		return d.Memberships.UserGroupsPage(ctx, ids[0], module.PageRequest{})
	})
	add("UserGroupsPage limit 1", func(d module.Directory) (any, error) {
		return d.Memberships.UserGroupsPage(ctx, ids[0], module.PageRequest{Limit: 1})
	})
	add("HasMember", func(d module.Directory) (any, error) { return d.Memberships.HasMember(ctx, group, ids[1]) })
	add("HasMember expired", func(d module.Directory) (any, error) { return d.Memberships.HasMember(ctx, other, ids[0]) })
	add("HasMember unknown", func(d module.Directory) (any, error) { return d.Memberships.HasMember(ctx, missing, missing) })
	add("LoadUsers", func(d module.Directory) (any, error) { return module.LoadUsers(ctx, d.Users, ids) })
	compare(t, "approved", iso, tru, ops)

	// full walks of the paginated reads, page size 2, compared page by page (items and cursors)
	for _, w := range []struct {
		name string
		page func(d module.Directory, p module.PageRequest) (any, module.Cursor, error)
	}{
		{"Users.Search", func(d module.Directory, p module.PageRequest) (any, module.Cursor, error) {
			pg, err := d.Users.Search(ctx, tok, p)
			return pg, pg.Next, err
		}},
		{"Groups.Search", func(d module.Directory, p module.PageRequest) (any, module.Cursor, error) {
			pg, err := d.Groups.Search(ctx, "ha noi "+tok, p)
			return pg, pg.Next, err
		}},
		{"MembersPage", func(d module.Directory, p module.PageRequest) (any, module.Cursor, error) {
			pg, err := d.Memberships.MembersPage(ctx, group, p)
			return pg, pg.Next, err
		}},
	} {
		p := module.PageRequest{Limit: 2}
		for i := 0; ; i++ {
			a, na, ea := w.page(iso, p)
			b, _, eb := w.page(tru, p)
			if ea != nil || eb != nil || !reflect.DeepEqual(a, b) {
				t.Fatalf("%s page %d: isolated %+v (%v), trusted %+v (%v)", w.name, i, a, ea, b, eb)
			}
			if na == "" || i > 20 {
				break
			}
			p.After = na
		}
	}

	// The same errors without the capability, whatever the database would answer: nothing approved, one view only,
	// and an isolated plugin whose Go list is empty while its role is fully granted.
	denied := []dirOp{}
	for _, o := range ops {
		if strings.HasPrefix(o.name, "Users.Page limit") || strings.HasPrefix(o.name, "LoadUsers") || strings.Contains(o.name, "uuid with") {
			continue
		}
		denied = append(denied, o)
	}
	none := e.trusted().Directory
	compare(t, "none", e.deps(sdkA, static()).Directory, none, denied)
	compare(t, "users_public", e.deps(sdkB, static("users_public")).Directory, e.trusted("users_public").Directory, denied)
	for _, c := range []struct {
		label string
		d     module.Directory
		perm  string
		call  func(d module.Directory) error
	}{
		{"Search", none, "core_read:users_directory", func(d module.Directory) error {
			_, err := d.Users.Search(ctx, tok, module.PageRequest{})
			return err
		}},
		{"Page", none, "core_read:users_directory", func(d module.Directory) error { _, err := d.Users.Page(ctx, module.PageRequest{}); return err }},
		{"Groups.Get", none, "core_read:groups_public", func(d module.Directory) error { _, err := d.Groups.Get(ctx, group); return err }},
		{"HasMember", none, "core_read:group_members_public", func(d module.Directory) error {
			_, err := d.Memberships.HasMember(ctx, group, ids[0])
			return err
		}},
		{"Users.Get", none, "core_read:users_public", func(d module.Directory) error { _, err := d.Users.Get(ctx, ids[0]); return err }},
	} {
		var pe *module.PermissionError
		if err := c.call(c.d); !errors.Is(err, module.ErrPermissionDenied) || !errors.As(err, &pe) || pe.Permission != c.perm {
			t.Errorf("trusted without capability, %s: %v, want PermissionError %s", c.label, err, c.perm)
		}
	}
	// users_public only: Get works without created_at, like the isolated SDK (compared above); Search is denied.
	if u, err := e.trusted("users_public").Directory.Users.Get(ctx, ids[0]); err != nil || !u.CreatedAt.IsZero() {
		t.Errorf("trusted Get through users_public: %+v %v", u, err)
	}
}

// TestA3_BuildTrustedWiresDirectory: BuildTrusted gives the Directory on the trusted pool (core role), no CoreStats,
// and the capability check follows the effective core_read.
func TestA3_BuildTrustedWiresDirectory(t *testing.T) {
	e := sdkSetup(t)
	ctx := context.Background()
	caps := []string{"users_directory"}
	m := &module.PluginManifest{ID: sdkB}
	d, err := e.b.BuildTrusted(ctx, sdkB+"t", m, 1, module.Deps{DB: e.core,
		CoreStats: pluginiso.NewDirectorySDK(nil, nil).Stats()}, func() module.Capabilities { return module.Capabilities{CoreRead: caps} })
	if err != nil {
		t.Fatal(err)
	}
	if !d.Directory.Available() || d.CoreStats != nil {
		t.Fatalf("trusted Deps: Directory.Available %v, CoreStats %v", d.Directory.Available(), d.CoreStats)
	}
	var who string
	if err := d.DB.QueryRow(ctx, `SELECT current_user`).Scan(&who); err != nil || who == pluginiso.RoleName(sdkB) {
		t.Fatalf("trusted pool role %q (%v): must be the core role", who, err)
	}
	if _, err := d.Directory.Users.Page(ctx, module.PageRequest{Limit: 1}); err != nil {
		t.Fatalf("approved Page: %v", err)
	}
	if _, err := d.Directory.Groups.Page(ctx, module.PageRequest{Limit: 1}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("groups_public not approved: %v", err)
	}
	caps = nil // an approval withdrawn applies on the next call
	if _, err := d.Directory.Users.Page(ctx, module.PageRequest{Limit: 1}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("approval withdrawn: %v", err)
	}
}

// TestB2_PaginationEdges: pages of 50 over 0, 1, 49, 50, 51, 99, 100, 101 rows (users, groups, members), and of the
// largest page sizes (100 users, 200 members), on the isolated and the trusted SDK: Next only when a row follows, no
// empty last page.
func TestB2_PaginationEdges(t *testing.T) {
	e := sdkSetup(t)
	ctx := context.Background()
	tok := "zp"
	for range 8 {
		tok += string(rune('a' + rand.IntN(26)))
	}
	counts := []int{0, 1, 49, 50, 51, 99, 100, 101}
	var userIDs []uuid.UUID
	var groupIDs []uuid.UUID
	for _, n := range counts {
		for i := range n {
			id := uuid.New()
			userIDs = append(userIDs, id)
			if _, err := e.core.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, id,
				fmt.Sprintf("%s.%03d.%03d@example.com", tok, n, i), fmt.Sprintf("%s%03d x%03d", tok, n, i)); err != nil {
				t.Fatal(err)
			}
		}
		for i := range n {
			id := uuid.New()
			groupIDs = append(groupIDs, id)
			if _, err := e.core.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, id, fmt.Sprintf("%sg%03d x%03d", tok, n, i)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// members: groups of 0..201 members out of a pool of 201 users
	pool := make([]uuid.UUID, 201)
	for i := range pool {
		pool[i] = uuid.New()
		if _, err := e.core.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, pool[i],
			fmt.Sprintf("%s.pool.%03d@example.com", tok, i), fmt.Sprintf("%spool x%03d", tok, i)); err != nil {
			t.Fatal(err)
		}
	}
	userIDs = append(userIDs, pool...)
	mg := map[int]uuid.UUID{}
	for _, n := range append(slices.Clone(counts), 199, 200, 201) {
		g := uuid.New()
		mg[n] = g
		groupIDs = append(groupIDs, g)
		if _, err := e.core.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, g, fmt.Sprintf("%sm%03d", tok, n)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.core.Exec(ctx, `INSERT INTO core.group_members (group_id, user_id) SELECT $1, u FROM unnest($2::uuid[]) u`, g, pool[:n]); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.groups WHERE id = ANY($1)`, groupIDs)
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.users WHERE id = ANY($1)`, userIDs)
	})

	// walk reads every page and returns the page sizes, failing on Next without a following row.
	walk := func(t *testing.T, label string, size, total int, fetch func(module.PageRequest) (int, module.Cursor, error)) {
		t.Helper()
		var sizes []int
		p := module.PageRequest{Limit: size}
		for i := 0; ; i++ {
			n, next, err := fetch(p)
			if err != nil {
				t.Fatalf("%s: %v", label, err)
			}
			sizes = append(sizes, n)
			if next == "" || i > 10 {
				break
			}
			p.After = next
		}
		var want []int
		for left := total; ; left -= size {
			want = append(want, min(left, size))
			if left <= size {
				break
			}
		}
		if !slices.Equal(sizes, want) {
			t.Errorf("%s: %d rows at page size %d: pages %v, want %v", label, total, size, sizes, want)
		}
	}
	for impl, d := range map[string]module.Directory{
		"isolated": e.deps(sdkA, static(sdkAllViews...)).Directory,
		"trusted":  e.trusted(sdkAllViews...).Directory,
	} {
		for _, n := range counts {
			label := fmt.Sprintf("%s %d", impl, n)
			walk(t, label+" users", 50, n, func(p module.PageRequest) (int, module.Cursor, error) {
				pg, err := d.Users.Search(ctx, fmt.Sprintf("%s%03d", tok, n), p)
				return len(pg.Items), pg.Next, err
			})
			walk(t, label+" groups", 50, n, func(p module.PageRequest) (int, module.Cursor, error) {
				pg, err := d.Groups.Search(ctx, fmt.Sprintf("%sg%03d", tok, n), p)
				return len(pg.Items), pg.Next, err
			})
			walk(t, label+" members", 50, n, func(p module.PageRequest) (int, module.Cursor, error) {
				pg, err := d.Memberships.MembersPage(ctx, mg[n], p)
				return len(pg.Items), pg.Next, err
			})
			walk(t, label+" users (limit 100)", 100, n, func(p module.PageRequest) (int, module.Cursor, error) {
				pg, err := d.Users.Search(ctx, fmt.Sprintf("%s%03d", tok, n), p)
				return len(pg.Items), pg.Next, err
			})
		}
		// the SQL ceilings: a full page of 200 members is followed by a probe, not by a guess
		for _, n := range []int{199, 200, 201} {
			walk(t, fmt.Sprintf("%s %d members (limit 200)", impl, n), 200, n, func(p module.PageRequest) (int, module.Cursor, error) {
				pg, err := d.Memberships.MembersPage(ctx, mg[n], p)
				return len(pg.Items), pg.Next, err
			})
		}
		// UserGroupsPage: the user of the first 201-member group belongs to every member group of its prefix
		pg, err := d.Memberships.UserGroupsPage(ctx, pool[0], module.PageRequest{Limit: 3})
		if err != nil || len(pg.Items) != 3 || !pg.HasMore() {
			t.Errorf("%s UserGroupsPage: %+v %v", impl, pg, err)
		}
	}
}
