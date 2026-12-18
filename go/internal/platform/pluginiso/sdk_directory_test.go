package pluginiso_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// PR-10 (plan v2 §5.2, §12 Agent 07): the Directory SDK and CoreStats of an isolated plugin, run as the plugin's own
// login role through Builder.BuildWith and Manager.Seal (what a plugin's Init receives). Approved / not approved /
// narrowed approval, the database refusing what a (deliberately wrong) Go-level capability list would allow,
// pagination stability with duplicate names, Vietnamese search, the batch loader, errors and the default stats range.

const (
	sdkA = "zzsdka" // every directory and stats view
	sdkB = "zzsdkb" // users_public only
)

var sdkAllViews = []string{"users_public", "users_directory", "groups_public", "group_members_public", "stats_audit_daily", "stats_logins_daily"}

type sdkEnv struct {
	t      *testing.T
	core   *pgxpool.Pool
	b      *pluginiso.Builder
	svc    *audit.Service
	getenv func(string) string
}

func sdkSetup(t *testing.T) *sdkEnv {
	t.Helper()
	core := connectDB(t)
	ctx := context.Background()
	getenv := func(string) string { return "" }
	clean := func() {
		for _, id := range []string{sdkA, sdkB} {
			for _, s := range []string{`DELETE FROM core.plugin_grants WHERE plugin_id = '` + id + `'`, `DELETE FROM core.plugins WHERE id = '` + id + `'`} {
				_, _ = core.Exec(context.Background(), s)
			}
			var exists bool
			_ = core.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, pluginiso.RoleName(id)).Scan(&exists)
			if exists {
				_, _ = core.Exec(context.Background(), `DROP OWNED BY `+pluginiso.RoleName(id))
				_, _ = core.Exec(context.Background(), `DROP ROLE `+pluginiso.RoleName(id))
			}
		}
	}
	clean()
	e := &sdkEnv{t: t, core: core, getenv: getenv}
	for id, views := range map[string][]string{sdkA: sdkAllViews, sdkB: {"users_public"}} {
		pw, err := pluginiso.Password(id, "test", getenv)
		if err != nil {
			t.Fatal(err)
		}
		m := &module.PluginManifest{ID: id, Capabilities: module.Capabilities{CoreRead: views}}
		if err := pluginiso.Provision(ctx, core, pluginiso.GrantsFor(m, nil, 2), pw); err != nil {
			t.Fatal(err)
		}
		e.approve(id, views)
	}
	am := audit.New()
	if err := am.SetRegistry(module.Registry{}); err != nil {
		t.Fatal(err)
	}
	e.svc = am.Service()
	e.svc.DB, e.svc.HMACKey, e.svc.TamperEvidence = core, []byte("testkit-audit-hmac-key-0123456789abcdef"), true
	e.b = pluginiso.New(pluginiso.Config{MainURL: os.Getenv("WEBKIT_TEST_DB"), DeployEnv: "test", Getenv: getenv})
	t.Cleanup(func() { _ = e.b.Close(ctx); clean() })
	return e
}

// approve records plugin id as enabled and active with core_read views approved, then reconciles core_api grants.
func (e *sdkEnv) approve(id string, views []string) {
	e.t.Helper()
	aj, _ := json.Marshal(map[string]any{"core_read": append([]string{}, views...)})
	if _, err := e.core.Exec(context.Background(), `INSERT INTO core.plugins (id, enabled, state, version_installed,
		approved_capabilities_hash, approved_capabilities) VALUES ($1, true, 'active', '1.0.0', 'x', $2)
		ON CONFLICT (id) DO UPDATE SET enabled = true, state = 'active', approved_capabilities = EXCLUDED.approved_capabilities`, id, aj); err != nil {
		e.t.Fatal(err)
	}
	if err := pluginiso.ApplyCoreAPI(context.Background(), e.core, ""); err != nil {
		e.t.Fatal(err)
	}
}

// deps builds and seals the Deps of id with the effective core_read of caps (what the app does with the approval).
func (e *sdkEnv) deps(id string, caps func() []string) module.Deps {
	e.t.Helper()
	m := &module.PluginManifest{ID: id}
	d, err := e.b.BuildWith(context.Background(), id, m, 2, module.Deps{DB: e.core, Audit: e.svc},
		func() module.Capabilities { return module.Capabilities{CoreRead: caps()} })
	if err != nil {
		e.t.Fatal(err)
	}
	return plugins.New(plugins.Config{}, slog.Default()).Seal(context.Background(), id, d, nil)
}

func static(v ...string) func() []string { return func() []string { return v } }

func TestPR10_DirectorySDKAsPluginRole(t *testing.T) {
	e := sdkSetup(t)
	ctx := context.Background()

	tok := "zs"
	for range 8 {
		tok += string(rune('a' + rand.IntN(26)))
	}
	names := []string{tok + " Nguyễn Văn An", norm.NFD.String(tok + " Nguyễn Văn An"), tok + " Nguyen Van Binh", tok + " ĐẶNG THỊ ÁNH",
		"Trần Thị " + tok + "bình"}
	for range 7 {
		names = append(names, tok+" Lê Duy") // duplicates: the id breaks ties
	}
	var ids []uuid.UUID
	for i, n := range names {
		id := uuid.New()
		ids = append(ids, id)
		if _, err := e.core.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, id, fmt.Sprintf("s%d.%s@example.com", i, tok), n); err != nil {
			t.Fatal(err)
		}
	}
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

	a := e.deps(sdkA, static(sdkAllViews...))
	dir := a.Directory
	if !dir.Available() || a.CoreStats == nil {
		t.Fatal("isolated plugin: Directory / CoreStats not wired")
	}
	var who string
	if err := a.DB.QueryRow(ctx, `SELECT current_user`).Scan(&who); err != nil || who != pluginiso.RoleName(sdkA) {
		t.Fatalf("plugin pool runs as %q (%v)", who, err)
	}

	// Vietnamese search: diacritics, case, NFD, last word
	for q, want := range map[string]int{tok + " nguyen van": 3, strings.ToUpper(tok) + " NGUYỄN VĂN AN": 2, norm.NFD.String(tok + " Nguyễn"): 3,
		tok + " dang thi anh": 1, tok + "binh": 1, tok + " le duy": 7} {
		p, err := dir.Users.Search(ctx, q, module.PageRequest{})
		if err != nil || len(p.Items) != want || p.HasMore() {
			t.Errorf("Search %q: %d items, next %q, %v; want %d", q, len(p.Items), p.Next, err, want)
		}
		for _, u := range p.Items {
			if u.CreatedAt.IsZero() {
				t.Errorf("Search %q: %s without created_at", q, u.Name)
			}
		}
	}
	// pagination with 7 equal names, page size 2: every user exactly once, in (folded name, id) order
	var seen []uuid.UUID
	p := module.PageRequest{Limit: 2}
	for pages := 0; ; pages++ {
		pg, err := dir.Users.Search(ctx, tok, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range pg.Items {
			seen = append(seen, u.ID)
		}
		if !pg.HasMore() {
			break
		}
		if pages > 20 {
			t.Fatal("pagination does not end")
		}
		p.After = pg.Next
	}
	// the token starts every name, or the last word of "Trần Thị <tok>bình" (one-word query)
	uniq := map[uuid.UUID]bool{}
	for _, id := range seen {
		uniq[id] = true
	}
	if len(seen) != len(names) || len(uniq) != len(seen) {
		t.Fatalf("paged search returned %d users (%v), want each of the %d once", len(seen), seen, len(names))
	}
	// Page: the directory, from a cursor of Search (same order), at most 100 a page
	pg, err := dir.Users.Page(ctx, module.PageRequest{Limit: 500})
	if err != nil || len(pg.Items) == 0 || len(pg.Items) > module.DirectoryMaxLimit {
		t.Fatalf("Page limit 500: %d items, %v", len(pg.Items), err)
	}

	// Get / GetMany / LoadUsers (chunks of 500, one query each)
	u0, err := dir.Users.Get(ctx, ids[0])
	if err != nil || u0.Name != names[0] {
		t.Fatalf("Get: %+v %v", u0, err)
	}
	if _, err := dir.Users.Get(ctx, uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get unknown: %v", err)
	}
	many := append(slices.Clone(ids), ids...)
	for range 600 {
		many = append(many, uuid.New())
	}
	if _, err := dir.Users.GetMany(ctx, many); !errors.Is(err, module.ErrInvalidArgument) {
		t.Fatalf("GetMany 600+ ids: %v, want ErrInvalidArgument", err)
	}
	got, err := module.LoadUsers(ctx, dir.Users, many)
	if err != nil || len(got) != len(ids) {
		t.Fatalf("LoadUsers: %d, %v", len(got), err)
	}
	names2, err := module.UserNames(ctx, dir.Users, ids[:2])
	if err != nil || names2[ids[1]] != names[1] {
		t.Fatalf("UserNames: %v %v", names2, err)
	}

	// groups and memberships (expired memberships never returned)
	gp, err := dir.Groups.Search(ctx, "ha noi "+tok, module.PageRequest{})
	if err != nil || len(gp.Items) != 2 {
		t.Fatalf("Groups.Search: %v %v", gp.Items, err)
	}
	if g, err := dir.Groups.Get(ctx, group); err != nil || g.Source == "" {
		t.Fatalf("Groups.Get: %+v %v", g, err)
	}
	var members []uuid.UUID
	mp := module.PageRequest{Limit: 5}
	for {
		pg, err := dir.Memberships.MembersPage(ctx, group, mp)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range pg.Items {
			members = append(members, m.UserID)
		}
		if !pg.HasMore() {
			break
		}
		mp.After = pg.Next
	}
	if len(members) != len(ids) || !slices.IsSortedFunc(members, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) }) {
		t.Fatalf("MembersPage: %d members (sorted %v), want %d", len(members), slices.IsSortedFunc(members, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) }), len(ids))
	}
	ug, err := dir.Memberships.UserGroupsPage(ctx, ids[0], module.PageRequest{})
	if err != nil || len(ug.Items) != 1 || ug.Items[0].GroupID != group {
		t.Fatalf("UserGroupsPage (expired excluded): %v %v", ug.Items, err)
	}
	if ok, err := dir.Memberships.HasMember(ctx, group, ids[3]); err != nil || !ok {
		t.Fatalf("HasMember: %v %v", ok, err)
	}
	if ok, err := dir.Memberships.HasMember(ctx, other, ids[0]); err != nil || ok {
		t.Fatalf("HasMember expired: %v %v", ok, err)
	}

	// errors
	if _, err := dir.Users.Search(ctx, "  ", module.PageRequest{}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Errorf("empty search: %v", err)
	}
	if _, err := dir.Users.Search(ctx, strings.Repeat("a", 101), module.PageRequest{}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Errorf("101 characters (SQL 22023): %v", err)
	}
	if _, err := dir.Users.Page(ctx, module.PageRequest{After: "bm90LWEtY3Vyc29y"}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Errorf("forged cursor: %v", err)
	}
	one, err := dir.Users.Search(ctx, tok, module.PageRequest{Limit: 1})
	if err != nil || !one.HasMore() {
		t.Fatalf("Search limit 1: %v %v", one, err)
	}
	if _, err := dir.Groups.Page(ctx, module.PageRequest{After: one.Next}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Errorf("a users cursor on groups: %v", err)
	}
	dctx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	if _, err := dir.Users.Search(dctx, tok, module.PageRequest{}); !errors.Is(err, module.ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expired deadline: %v", err)
	}
	cctx, cancel2 := context.WithCancel(ctx)
	cancel2()
	if _, err := dir.Users.Search(cctx, tok, module.PageRequest{}); !errors.Is(err, context.Canceled) || errors.Is(err, module.ErrUnavailable) {
		t.Errorf("cancelled: %v", err)
	}

	// statistics: the default range (30 days up to today) and an explicit one
	if _, err := a.CoreStats.AuditRange(ctx, module.StatsRange{}); err != nil {
		t.Errorf("AuditRange default: %v", err)
	}
	if _, err := a.CoreStats.LoginsRange(ctx, module.StatsRange{From: time.Now().AddDate(0, 0, -7)}); err != nil {
		t.Errorf("LoginsRange: %v", err)
	}
	if _, err := a.CoreStats.AuditRange(ctx, module.StatsRange{From: time.Now().AddDate(-2, 0, 0), To: time.Now()}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Errorf("AuditRange 2 years: %v", err)
	}

	// B (users_public only): Get works without created_at; everything else is a PermissionError
	b := e.deps(sdkB, static("users_public"))
	if u, err := b.Directory.Users.Get(ctx, ids[0]); err != nil || !u.CreatedAt.IsZero() || u.Name != names[0] {
		t.Fatalf("B Get through users_public: %+v %v", u, err)
	}
	denied := func(who, what string, err error, perm string) {
		t.Helper()
		var pe *module.PermissionError
		if !errors.Is(err, module.ErrPermissionDenied) || !errors.As(err, &pe) || pe.Permission != perm {
			t.Errorf("%s %s: %v, want PermissionError %s", who, what, err, perm)
		}
	}
	checkAll := func(who string, d module.Deps) {
		strict := !strings.Contains(who, "Go caps wrong")
		t.Helper()
		_, err := d.Directory.Users.Search(ctx, tok, module.PageRequest{})
		denied(who, "Users.Search", err, "core_read:users_directory")
		_, err = d.Directory.Users.Page(ctx, module.PageRequest{})
		denied(who, "Users.Page", err, "core_read:users_directory")
		_, err = d.Directory.Groups.Search(ctx, tok, module.PageRequest{})
		denied(who, "Groups.Search", err, "core_read:groups_public")
		// a view read: the role may keep SELECT (it follows the provisioned core_read), the approval is the row gate of
		// core.plugin_may_read; with a wrong Go list the answer is "no row", never the row
		if _, err = d.Directory.Groups.Get(ctx, group); strict || !errors.Is(err, module.ErrNotFound) {
			denied(who, "Groups.Get", err, "core_read:groups_public")
		}
		_, err = d.Directory.Memberships.MembersPage(ctx, group, module.PageRequest{})
		denied(who, "MembersPage", err, "core_read:group_members_public")
		_, err = d.Directory.Memberships.HasMember(ctx, group, ids[0])
		denied(who, "HasMember", err, "core_read:group_members_public")
		_, err = d.CoreStats.AuditRange(ctx, module.StatsRange{})
		denied(who, "AuditRange", err, "core_read:stats_audit_daily")
		_, err = d.CoreStats.LoginsRange(ctx, module.StatsRange{})
		denied(who, "LoginsRange", err, "core_read:stats_logins_daily")
	}
	checkAll("B", b)
	// the SDK never exceeds the runtime grants: B's Go-level list claims every view, the database still refuses
	checkAll("B (Go caps wrong)", e.deps(sdkB, static(sdkAllViews...)))
	if _, err := e.deps(sdkB, static(sdkAllViews...)).Directory.Users.GetMany(ctx, ids); err == nil {
		t.Error("B with a wrong Go list read users_directory")
	}

	// A, approval narrowed to users_public: the effective list refuses first, the database too
	e.approve(sdkA, []string{"users_public"})
	checkAll("A narrowed", e.deps(sdkA, static("users_public")))
	checkAll("A narrowed (Go caps wrong)", e.deps(sdkA, static(sdkAllViews...)))
	// A not approved at all
	e.approve(sdkA, []string{})
	checkAll("A not approved", e.deps(sdkA, static()))
	checkAll("A not approved (Go caps wrong)", e.deps(sdkA, static(sdkAllViews...)))
	if _, err := e.deps(sdkA, static()).Directory.Users.Get(ctx, ids[0]); !errors.Is(err, module.ErrPermissionDenied) {
		t.Errorf("A not approved Get: %v", err)
	}
	// approval restored: the same pool answers again (no restart)
	e.approve(sdkA, sdkAllViews)
	if _, err := e.deps(sdkA, static(sdkAllViews...)).Directory.Users.Search(ctx, tok, module.PageRequest{}); err != nil {
		t.Errorf("A approved again: %v", err)
	}
}

// TestPR10_TrustedHasNoDirectory: BuildTrusted (core role) gives no Directory / CoreStats.
func TestPR10_TrustedHasNoDirectory(t *testing.T) {
	e := sdkSetup(t)
	m := &module.PluginManifest{ID: sdkB}
	d, err := e.b.BuildTrusted(context.Background(), sdkB+"t", m, 1, module.Deps{DB: e.core,
		Directory: pluginiso.NewDirectorySDK(nil, nil).Directory(), CoreStats: pluginiso.NewDirectorySDK(nil, nil).Stats()}, func() module.Capabilities { return module.Capabilities{CoreRead: sdkAllViews} })
	if err != nil {
		t.Fatal(err)
	}
	if d.Directory.Available() || d.Directory.Users != nil || d.CoreStats != nil {
		t.Fatal("trusted plugin got the Directory SDK")
	}
}
