package moduletest_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	unorm "golang.org/x/text/unicode/norm"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/module/moduletest"
)

func TestPR10_FoldName(t *testing.T) {
	for in, want := range map[string]string{"Nguyễn Văn An": "nguyen van an", unorm.NFD.String("Nguyễn"): "nguyen",
		" ĐẶNG THỊ ÁNH ": "dang thi anh", "Anna Müller": "anna muller", "Søren": "søren"} {
		if got := moduletest.FoldName(in); got != want {
			t.Errorf("FoldName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPR10_FakeDirectory(t *testing.T) {
	ctx := context.Background()
	f := moduletest.NewDirectory()
	an := f.AddUser("Nguyễn Văn An")
	f.AddUser(unorm.NFD.String("Nguyễn Văn Bình"))
	f.AddUser("Trần Thị Ánh")
	for range 5 {
		f.AddUser("Lê Duy")
	}
	g := f.AddGroup("Phòng Hà Nội")
	f.AddMember(g.ID, an.ID)
	d := f.Directory()

	for q, want := range map[string]int{"nguyen van": 2, "NGUYỄN": 2, "anh": 1, "binh": 1, "van an": 1, "van": 2, "thi anh": 1, "uyen": 0, "le duy": 5, an.ID.String(): 1} {
		p, err := d.Users.Search(ctx, q, module.PageRequest{})
		if err != nil || len(p.Items) != want {
			t.Errorf("Search %q: %d %v, want %d", q, len(p.Items), err, want)
		}
	}
	// keyset pages over equal names: each once, stable order
	var seen []uuid.UUID
	p := module.PageRequest{Limit: 2}
	for {
		pg, err := d.Users.Search(ctx, "le", p)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range pg.Items {
			seen = append(seen, u.ID)
		}
		if !pg.HasMore() {
			break
		}
		p.After = pg.Next
	}
	if s := slices.Clone(seen); len(seen) != 5 || len(slices.Compact(sortIDs(s))) != 5 {
		t.Fatalf("pages: %v", seen)
	}
	if gp, err := d.Groups.Search(ctx, "ha noi", module.PageRequest{}); err != nil || len(gp.Items) != 1 {
		t.Fatalf("Groups.Search: %v %v", gp, err)
	}
	if ok, err := d.Memberships.HasMember(ctx, g.ID, an.ID); !ok || err != nil {
		t.Fatalf("HasMember: %v %v", ok, err)
	}
	if mp, err := d.Memberships.MembersPage(ctx, g.ID, module.PageRequest{}); err != nil || len(mp.Items) != 1 {
		t.Fatalf("MembersPage: %v %v", mp, err)
	}
	if _, err := d.Users.Get(ctx, uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get unknown: %v", err)
	}
	if _, err := d.Users.Search(ctx, " ", module.PageRequest{}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Fatalf("empty search: %v", err)
	}
	if _, err := d.Users.Page(ctx, module.PageRequest{After: "garbage"}); !errors.Is(err, module.ErrInvalidArgument) {
		t.Fatalf("bad cursor: %v", err)
	}

	// N+1 check: LoadUsers is one call per 500 ids
	ids := make([]uuid.UUID, 0, 1200)
	for range 1200 {
		ids = append(ids, uuid.New())
	}
	before := f.Calls()
	if _, err := module.LoadUsers(ctx, d.Users, append(ids, an.ID)); err != nil {
		t.Fatal(err)
	}
	if n := f.Calls() - before; n != 3 {
		t.Fatalf("LoadUsers of 1201 ids: %d calls, want 3", n)
	}

	// capabilities
	f.Deny("users_directory")
	if _, err := d.Users.Search(ctx, "an", module.PageRequest{}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("denied Search: %v", err)
	}
	if u, err := d.Users.Get(ctx, an.ID); err != nil || !u.CreatedAt.IsZero() {
		t.Fatalf("Get through users_public: %+v %v", u, err)
	}
	f.Deny("users_public")
	if _, err := d.Users.Get(ctx, an.ID); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("Get without either view: %v", err)
	}
	f.FailWith(fmt.Errorf("db down: %w", module.ErrUnavailable))
	if _, err := d.Groups.Page(ctx, module.PageRequest{}); !errors.Is(err, module.ErrUnavailable) {
		t.Fatalf("FailWith: %v", err)
	}
}

func sortIDs(s []uuid.UUID) []uuid.UUID {
	sort.Slice(s, func(i, j int) bool { return s[i].String() < s[j].String() })
	return s
}

func TestPR10_FakeCoreStats(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	day := func(n int) time.Time { return time.Date(2026, 12, 18+n, 0, 0, 0, 0, time.UTC) }
	s := &moduletest.CoreStats{Now: func() time.Time { return now },
		Audit:  []module.AuditDayCount{{Day: day(0), N: 5}, {Day: day(-30), N: 9}, {Day: day(-29), N: 4}, {Day: day(-29), N: 6}},
		Logins: []module.LoginDayCount{{Day: day(1), N: 1}, {Day: day(-1), N: 2}}}
	a, err := s.AuditRange(context.Background(), module.StatsRange{})
	if err != nil || len(a) != 2 { // today and day -29 with N >= 5; day -30 is outside the default 30 days
		t.Fatalf("AuditRange: %v %v", a, err)
	}
	l, err := s.LoginsRange(context.Background(), module.StatsRange{})
	if err != nil || len(l) != 1 {
		t.Fatalf("LoginsRange: %v %v", l, err)
	}
}

// Example_enrichment is the "enrichment two-step" of plan v2 §4.3 as a plugin writes it: read a page of the plugin's
// own rows, then one batch read of the owners' names (never a JOIN with the directory, never a query per row).
func Example_enrichment() {
	ctx := context.Background()
	fake := moduletest.NewDirectory()
	owner := fake.AddUser("Nguyễn Văn An")
	deps := module.Deps{Directory: fake.Directory()}

	type item struct {
		Name    string
		OwnerID uuid.UUID
	}
	items := []item{{"Laptop", owner.ID}, {"Phone", owner.ID}, {"Desk", uuid.Nil}} // a page of the plugin's rows

	ownerIDs := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ownerIDs = append(ownerIDs, it.OwnerID)
	}
	names, err := module.UserNames(ctx, deps.Directory.Users, ownerIDs) // deduplicated, chunked, uuid.Nil skipped
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, it := range items {
		fmt.Printf("%s: %q\n", it.Name, names[it.OwnerID])
	}
	fmt.Println("queries:", fake.Calls())
	// Output:
	// Laptop: "Nguyễn Văn An"
	// Phone: "Nguyễn Văn An"
	// Desk: ""
	// queries: 1
}

// Example_picker is a user picker: search, then the next page with the returned cursor.
func Example_picker() {
	ctx := context.Background()
	fake := moduletest.NewDirectory()
	for _, n := range []string{"Nguyễn Văn An", "Nguyen Van Binh", "Trần Thị Ánh"} {
		fake.AddUser(n)
	}
	users := fake.Directory().Users

	page, err := users.Search(ctx, "nguyen van", module.PageRequest{Limit: 1})
	for err == nil {
		for _, u := range page.Items {
			fmt.Println(u.Name)
		}
		if !page.HasMore() {
			break
		}
		page, err = users.Search(ctx, "nguyen van", module.PageRequest{After: page.Next, Limit: 1})
	}
	if errors.Is(err, module.ErrPermissionDenied) {
		fmt.Println("needs capabilities.core_read: users_directory")
	}
	// Output:
	// Nguyễn Văn An
	// Nguyen Van Binh
}

// D3: stored names and queries fold whitespace the same way core.name_fold does (runs of blanks, tabs, newlines are one
// space; outer blanks go), so a name typed with extra blanks is found by the plain query and the reverse.
func TestD3_FakeDirectoryWhitespace(t *testing.T) {
	ctx := context.Background()
	f := moduletest.NewDirectory()
	f.AddUser("  Nguyễn  Văn \t An ")
	f.AddUser("Tab\tName")
	f.AddGroup("Phòng   Hà\nNội")
	d := f.Directory()
	for q, want := range map[string]int{"van an": 1, "nguyen   van": 1, "văn\tan": 1, "an": 1, "tab name": 1, "name": 1} {
		if p, err := d.Users.Search(ctx, q, module.PageRequest{}); err != nil || len(p.Items) != want {
			t.Errorf("Users.Search %q: %d %v, want %d", q, len(p.Items), err, want)
		}
	}
	if p, err := d.Groups.Search(ctx, "ha noi", module.PageRequest{}); err != nil || len(p.Items) != 1 {
		t.Errorf("Groups.Search: %v %v", p.Items, err)
	}
	if got := moduletest.FoldName(" A \t\n B C "); got != "a b c" {
		t.Errorf("FoldName = %q", got)
	}
}
