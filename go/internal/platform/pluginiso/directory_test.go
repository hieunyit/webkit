package pluginiso_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

// PR-07 / PR-08 (plan v2 §4.2, §12 Agent 05 acceptance): behaviour of the core_api directory functions of
// 202612271000_core_api_directory.sql. Privileges and lifecycle are in the lifecycle matrix (lifecycle_matrix_test.go); here
// the core role calls them (core.plugin_may_read is true for it) inside a transaction that is rolled back. Every name
// carries a random token so other rows of the test database never match.

type dirRow struct {
	ID   uuid.UUID
	Name string
}

func dirQuery(t *testing.T, tx pgx.Tx, sql string, args ...any) []dirRow {
	t.Helper()
	rows, err := tx.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dirRow, error) {
		var d dirRow
		return d, r.Scan(&d.ID, &d.Name)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func dirNames(rows []dirRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return fmt.Sprint(err)
}

func TestCoreAPIDirectoryFunctions(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tok := "zq"
	for range 8 {
		tok += string(rune('a' + rand.IntN(26)))
	}
	// the token starts every name (full-name prefix) or is glued to the last word (last-word prefix)
	nfd := norm.NFD.String(tok + " Nguyễn Văn An")
	names := []string{
		tok + " Nguyễn Văn An", // NFC
		nfd,                    // decomposed (an IdP that sends NFD)
		tok + " Nguyen Van An", // written without diacritics
		tok + " ĐẶNG THỊ ÁNH",
		"Trần Thị " + tok + "bình", // last word
		"Anna " + tok + "müller",   // last word
	}
	if nfd == names[0] {
		t.Fatal("test data: NFD form equals NFC")
	}
	// B1: the token is a middle word, and twice in one name (one row, not two)
	names = append(names, "Lê "+tok+" Hoa", "Phạm Văn "+tok+" Long "+tok+"x Thành")
	for range 7 { // same name: pagination must stay stable on the id tie-breaker
		names = append(names, tok+" Lê Duy")
	}
	ids := map[string][]uuid.UUID{}
	for i, n := range names {
		id := uuid.New()
		ids[n] = append(ids[n], id)
		if _, err := tx.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, id, fmt.Sprintf("u%d.%s@example.com", i, tok), n); err != nil {
			t.Fatal(err)
		}
	}
	// the token only in the e-mail: a search never looks at e-mails
	if _, err := tx.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, 'Hidden Person')`, uuid.New(), tok+"x@example.com"); err != nil {
		t.Fatal(err)
	}

	search := func(q string, limit any) []dirRow {
		return dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, $2)`, q, limit)
	}
	all := search(tok, 100)
	if len(all) != len(names) {
		t.Fatalf("search %q: %d rows %q, want %d (never the e-mail match)", tok, len(all), dirNames(all), len(names))
	}

	// Vietnamese with and without diacritics, upper case, NFC / NFD input: the same three users
	for _, q := range []string{tok + " Nguyễn Văn An", tok + " nguyen van an", strings.ToUpper(tok) + "  NGUYEN   VAN AN ", norm.NFD.String(tok + " Nguyễn Văn"), tok + " nguy"} {
		got := search(q, 100)
		if len(got) != 3 {
			t.Errorf("search %q: %q, want the NFC, NFD and unaccented Nguyễn Văn An", q, dirNames(got))
		}
	}
	for q, want := range map[string]string{tok + " dang thi anh": tok + " ĐẶNG THỊ ÁNH", tok + " đặng THỊ ánh": tok + " ĐẶNG THỊ ÁNH",
		tok + "mul": "Anna " + tok + "müller", tok + "MÜLLER": "Anna " + tok + "müller", tok + "binh": "Trần Thị " + tok + "bình",
		norm.NFD.String(tok + "bình"): "Trần Thị " + tok + "bình"} {
		got := search(q, 100)
		if len(got) != 1 || got[0].Name != want {
			t.Errorf("search %q: %q, want only %q", q, dirNames(got), want)
		}
	}
	// B1: a prefix of the name or of any of its words (consecutive words for a multi-word query), never a substring;
	// only the rows of this test (their names carry the token) are counted, other rows of the database may match too
	mine := func(q string) []dirRow {
		var out []dirRow
		for _, r := range search(q, 100) {
			if strings.Contains(strings.ToLower(r.Name), tok) {
				out = append(out, r)
			}
		}
		return out
	}
	for q, want := range map[string]int{
		"van an": 3, "VĂN AN": 3, "van a": 3, "van": 4, "nguyen van an": 3, "nguyen an": 0, "uyen": 0, "van " + tok: 1, "an": 5,
		"thi": 2, "thi anh": 1, "thi " + tok + "binh": 1, "binh": 0, "hoa": 1, tok + " hoa": 1, "long " + tok + "x": 1,
		"long " + tok + "x thanh": 1, "long thanh": 0, "duy": 7, tok[2:]: 0, tok + "x": 1, tok: len(names),
	} {
		if got := mine(q); len(got) != want {
			t.Errorf("search %q: %q, want %d rows of this test", q, dirNames(got), want)
		}
	}
	// the order is (folded name, id), a name with the word twice is one row
	inOrder := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, 100) ORDER BY core.name_fold(name) COLLATE "C", id`, tok)
	if !slices.Equal(inOrder, search(tok, 100)) {
		t.Errorf("search %q is not in (folded name, id) order", tok)
	}
	if got := mine(tok + "x"); len(got) != 1 || got[0].Name != "Phạm Văn "+tok+" Long "+tok+"x Thành" {
		t.Errorf("search %qx: %q", tok, dirNames(got))
	}
	// the last word of the name: still found (it was a separate branch before B1)
	if got := mine(tok + "mul"); len(got) != 1 {
		t.Errorf("last word: %q", dirNames(got))
	}
	// LIKE wildcards are literal
	for _, r := range search("%", 100) {
		if !strings.Contains(r.Name, "%") {
			t.Errorf("search %%: wildcard not escaped: %q", r.Name)
		}
	}
	for _, r := range search("_", 100) {
		if !strings.Contains(r.Name, "_") {
			t.Errorf("search _: wildcard not escaped: %q", r.Name)
		}
	}
	// a uuid finds that user (first page only)
	id := ids["Trần Thị "+tok+"bình"][0]
	if got := search(id.String(), 10); len(got) != 1 || got[0].ID != id {
		t.Errorf("search by id: %v", got)
	}

	// keyset pagination: pages of 2 give the single page, in order, without duplicates (7 equal names)
	var paged []dirRow
	var afterName *string
	var afterID *uuid.UUID
	for range 20 {
		page := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, $2, $3, 2)`, tok, afterName, afterID)
		if len(page) > 2 {
			t.Fatalf("page of %d rows, limit 2", len(page))
		}
		if len(page) == 0 {
			break
		}
		paged = append(paged, page...)
		last := page[len(page)-1]
		afterName, afterID = &last.Name, &last.ID
	}
	if !slices.Equal(paged, all) {
		t.Errorf("search pages of 2:\n %v\nsingle page:\n %v", paged, all)
	}
	var dup []uuid.UUID
	for _, r := range all {
		if r.Name == tok+" Lê Duy" {
			dup = append(dup, r.ID)
		}
	}
	want := slices.Clone(ids[tok+" Lê Duy"])
	slices.SortFunc(want, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	if !slices.Equal(dup, want) {
		t.Errorf("equal names: ids %v, want all 7 in id order %v", dup, want)
	}

	// users_page: the page after a cursor is the continuation of the directory order
	first := dirQuery(t, tx, `SELECT id, name FROM core_api.users_page(NULL, NULL, 100)`)
	if len(first) == 0 || len(first) > 100 {
		t.Fatalf("users_page: %d rows", len(first))
	}
	mid := first[len(first)/2]
	next := dirQuery(t, tx, `SELECT id, name FROM core_api.users_page($1, $2, 100)`, mid.Name, mid.ID)
	if n := len(first) - len(first)/2 - 1; n > 0 && (len(next) < n || !slices.Equal(next[:n], first[len(first)/2+1:])) {
		t.Errorf("users_page after %v does not continue the first page", mid)
	}

	// hard limits and argument checks (22023), never more rows than the limit
	for _, c := range []struct{ sql, state string }{
		{`SELECT * FROM core_api.users_search('a', NULL, NULL, 101)`, "22023"},
		{`SELECT * FROM core_api.users_search('a', NULL, NULL, 0)`, "22023"},
		{`SELECT * FROM core_api.users_search('  ', NULL, NULL, 10)`, "22023"},
		{`SELECT * FROM core_api.users_search(NULL, NULL, NULL, 10)`, "22023"},
		{`SELECT * FROM core_api.users_search('a', 'x', NULL, 10)`, "22023"},
		{`SELECT * FROM core_api.users_page(NULL, gen_random_uuid(), 10)`, "22023"},
		{`SELECT * FROM core_api.users_page(NULL, NULL, 101)`, "22023"},
		{`SELECT * FROM core_api.groups_page(NULL, NULL, 101)`, "22023"},
		{`SELECT * FROM core_api.groups_search('a', NULL, NULL, -1)`, "22023"},
		{`SELECT * FROM core_api.group_members_page(gen_random_uuid(), NULL, 201)`, "22023"},
		{`SELECT * FROM core_api.user_groups_page(gen_random_uuid(), NULL, 201)`, "22023"},
	} {
		_, err := tx.Exec(ctx, "SAVEPOINT s")
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, c.sql)
		if got := sqlState(err); got != c.state {
			t.Errorf("%s: %s, want %s", c.sql, got, c.state)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, NULL)`, tok); len(got) != len(names) {
		t.Errorf("NULL limit (50): %d rows", len(got))
	}
	if got := search(tok, 3); len(got) != 3 {
		t.Errorf("limit 3: %d rows", len(got))
	}

	// groups: folded search and pages; memberships: expired ones are never returned
	g1, g2 := uuid.New(), uuid.New()
	for g, n := range map[uuid.UUID]string{g1: "Phòng Hà Nội " + tok, g2: "Ban Đà Nẵng " + tok} {
		if _, err := tx.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, g, n); err != nil {
			t.Fatal(err)
		}
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.groups_search($1, NULL, NULL, 10)`, "ha noi "+tok); len(got) != 1 || got[0].ID != g1 {
		t.Errorf("groups_search ha noi: %v", got)
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.groups_search($1, NULL, NULL, 10)`, "da nang "+tok); len(got) != 1 || got[0].ID != g2 {
		t.Errorf("groups_search da nang: %v", got)
	}
	gp := dirQuery(t, tx, `SELECT id, name FROM core_api.groups_search($1, NULL, NULL, 1)`, tok)
	gp2 := dirQuery(t, tx, `SELECT id, name FROM core_api.groups_search($1, $2, $3, 1)`, tok, gp[0].Name, gp[0].ID)
	if len(gp) != 1 || len(gp2) != 1 || gp[0].ID == gp2[0].ID || gp[0].ID != g2 { // "ban" < "phong"
		t.Errorf("groups_search pages: %v %v", gp, gp2)
	}
	active, expired, later := ids[tok+" Lê Duy"][0], ids[tok+" Lê Duy"][1], ids[tok+" Lê Duy"][2]
	for _, m := range []struct {
		u   uuid.UUID
		exp string
	}{{active, "NULL"}, {expired, "now() - interval '1 hour'"}, {later, "now() + interval '1 day'"}} {
		if _, err := tx.Exec(ctx, `INSERT INTO core.group_members (group_id, user_id, expires_at) VALUES ($1, $2, `+m.exp+`)`, g1, m.u); err != nil {
			t.Fatal(err)
		}
	}
	var members []uuid.UUID
	rows, err := tx.Query(ctx, `SELECT user_id FROM core_api.group_members_page($1, NULL, 200)`, g1)
	if err != nil {
		t.Fatal(err)
	}
	members, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	wantMembers := []uuid.UUID{active, later}
	slices.SortFunc(wantMembers, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	if !slices.Equal(members, wantMembers) {
		t.Errorf("group_members_page: %v, want %v (not the expired one)", members, wantMembers)
	}
	var after []uuid.UUID
	rows, err = tx.Query(ctx, `SELECT user_id FROM core_api.group_members_page($1, $2, 1)`, g1, wantMembers[0])
	if err != nil {
		t.Fatal(err)
	}
	if after, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil || !slices.Equal(after, wantMembers[1:]) {
		t.Errorf("group_members_page after: %v %v", after, err)
	}
	for u, want := range map[uuid.UUID]int{active: 1, expired: 0, later: 1} {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM core_api.user_groups_page($1, NULL, 200) WHERE group_id = $2`, u, g1).Scan(&n); err != nil || n != want {
			t.Errorf("user_groups_page(%v): %d rows of g1 (%v), want %d", u, n, err, want)
		}
		var has bool
		if err := tx.QueryRow(ctx, `SELECT core_api.group_has_member($1, $2)`, g1, u).Scan(&has); err != nil || has != (want == 1) {
			t.Errorf("group_has_member(%v) = %v (%v)", u, has, err)
		}
	}
}

// TestCoreAPIDirectoryGuideSQL runs every ```sql block of guides/core-api/directory.md, both languages (the documented examples
// must parse, type-check and run against the migrated schema; in a transaction rolled back, as the core role).
func TestCoreAPIDirectoryGuideSQL(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	for _, lang := range []string{"en", "vi"} {
		raw, err := os.ReadFile("../../../../docs/" + lang + "/guides/core-api/directory.md")
		if err != nil {
			t.Fatal(err)
		}
		blocks := sqlBlockRe.FindAllStringSubmatch(string(raw), -1)
		if len(blocks) < 5 {
			t.Fatalf("%d sql blocks in the %s guide", len(blocks), lang)
		}
		for i, b := range blocks {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, b[1]); err != nil {
				t.Errorf("%s guide sql block %d: %v\n%s", lang, i+1, err, b[1])
			}
			_ = tx.Rollback(ctx)
		}
	}
}

var sqlBlockRe = regexp.MustCompile("(?s)```sql\n(.*?)```")

// TestCoreAPIDirectoryWordSearchFallback (B1): users_search / groups_search walk the covering name index for a bounded
// number of entries (users 8,000, groups 3,000) and fall back to the word-suffix tables for a term that is rarer than
// that. The fillers sort before the test rows and saturate the walk, so the rare token is only found by the fallback;
// the filler word is found by the walk. Both paths must give the same contract: order, keyset, no duplicates, renames
// and deletes followed by the triggers.
func TestCoreAPIDirectoryWordSearchFallback(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tok := "zq"
	for range 8 {
		tok += string(rune('a' + rand.IntN(26)))
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.users (id, email, name)
		SELECT gen_random_uuid(), 'f' || g || '.' || $1 || '@example.com', '1' || $1 || ' filler 0' || $1 || ' ' || g FROM generate_series(1, 8100) g`, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.groups (id, name)
		SELECT gen_random_uuid(), '0' || $1 || ' filler ' || g FROM generate_series(1, 3100) g`, tok); err != nil {
		t.Fatal(err)
	}
	// rare word in the middle, after every filler in name order, twice in one name, and in a second name
	u1, u2, g1 := uuid.New(), uuid.New(), uuid.New()
	for i, n := range []string{"Zeta " + tok + "rare Văn Rare" + tok, "Zeta Văn " + tok + "rare"} {
		id := []uuid.UUID{u1, u2}[i]
		if _, err := tx.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`, id, fmt.Sprintf("r%d.%s@example.com", i, tok), n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, g1, "Zeta Phòng "+tok+"rare Hà Nội"); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string][]uuid.UUID{tok + "rare": {u1, u2}, "van " + tok + "rare": {u2}, "rare" + tok: {u1}, "van rare" + tok: {u1}} {
		got := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, 50)`, q)
		if len(got) != len(want) {
			t.Errorf("users_search %q: %q, want %d rows", q, dirNames(got), len(want))
			continue
		}
		for i, r := range got {
			if !slices.Contains(want, r.ID) {
				t.Errorf("users_search %q: unexpected %q (%d)", q, r.Name, i)
			}
		}
	}
	// keyset through the fallback: pages of 1 give the same two rows in order
	p1 := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, 1)`, tok+"rare")
	if len(p1) != 1 {
		t.Fatalf("page 1: %v", p1)
	}
	p2 := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, $2, $3, 1)`, tok+"rare", p1[0].Name, p1[0].ID)
	p3 := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, $2, $3, 1)`, tok+"rare", p2[0].Name, p2[0].ID)
	if len(p2) != 1 || p2[0].ID == p1[0].ID || len(p3) != 0 {
		t.Errorf("keyset pages through the fallback: %v %v %v", p1, p2, p3)
	}
	// A common term matches two identical prefixes and the next 8,100
	// names by word. A cursor inside the tie must return the second prefix
	// once, then the first word match.
	term := "0" + tok
	if _, err := tx.Exec(ctx, `INSERT INTO core.users (id, email, name)
		SELECT gen_random_uuid(), 'p' || g || $1 || '@example.com', $1 || ' ' || $1
		FROM generate_series(1, 2) g`, term); err != nil {
		t.Fatal(err)
	}
	want := dirQuery(t, tx, `SELECT id, name FROM core.users
		WHERE starts_with(core.name_fold(name), $1) OR strpos(core.name_fold(name), ' ' || $1) > 0
		ORDER BY core.name_fold(name) COLLATE "C", id LIMIT 3`, term)
	if len(want) != 3 {
		t.Fatalf("common term fixture got %v", want)
	}
	got := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, $2, $3, 2)`, term, want[0].Name, want[0].ID)
	if !slices.Equal(got, want[1:]) {
		t.Fatalf("common term after prefix got %v, want %v", got, want[1:])
	}
	// the filler word: the walk finds a full page, in order
	fill := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, 20)`, "filler")
	if len(fill) != 20 {
		t.Errorf("filler search: %d rows", len(fill))
	}
	for _, r := range fill {
		if !strings.Contains(r.Name, "filler") {
			t.Errorf("filler search: %q", r.Name)
		}
	}
	if !slices.IsSortedFunc(fill, func(a, b dirRow) int { return strings.Compare(a.Name, b.Name) }) {
		t.Errorf("filler search not in name order: %q", dirNames(fill))
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.groups_search($1, NULL, NULL, 50)`, "ha noi"); !slices.ContainsFunc(got, func(r dirRow) bool { return r.ID == g1 }) {
		t.Errorf("groups_search ha noi through the fallback: %q", dirNames(got))
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.groups_search($1, NULL, NULL, 50)`, tok+"rare"); len(got) != 1 || got[0].ID != g1 {
		t.Errorf("groups_search %qrare: %v", tok, got)
	}
	// a rename moves the words, a delete drops them
	if _, err := tx.Exec(ctx, `UPDATE core.users SET name = 'Zeta Văn Moved' || $2::text WHERE id = $1`, u2, tok); err != nil {
		t.Fatal(err)
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, 50)`, tok+"rare"); len(got) != 1 || got[0].ID != u1 {
		t.Errorf("after rename: %v", got)
	}
	if got := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, NULL, NULL, 50)`, "moved"+tok); len(got) != 1 || got[0].ID != u2 {
		t.Errorf("renamed user by its new word: %v", got)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM core.users WHERE id = $1`, u1); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM core.user_name_words WHERE user_id = $1`, u1).Scan(&n); err != nil || n != 0 {
		t.Errorf("word rows of a deleted user: %d (%v)", n, err)
	}
}

// Compare indexed ranges against literal matching across Unicode boundaries
// and tied folded names, with metacharacters treated literally.
func TestCoreAPIDirectorySearchRanges(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tok := "zq" + uuid.NewString()
	for _, term := range []string{tok + "%_\\", tok + "\ud7ff", tok + "\U0010ffff", "\U0010ffff"} {
		for _, name := range []string{term + tok, term + tok, "Zzz " + term + tok, tok + "\ue000", tok + "abc"} {
			if _, err := tx.Exec(ctx, `INSERT INTO core.users (id, email, name) VALUES ($1, $2, $3)`,
				uuid.New(), uuid.NewString()+"@example.com", name); err != nil {
				t.Fatal(err)
			}
		}
		want := dirQuery(t, tx, `SELECT id, name FROM core.users
			WHERE starts_with(core.name_fold(name), $1) OR strpos(core.name_fold(name), ' ' || $1) > 0
			ORDER BY core.name_fold(name) COLLATE "C", id LIMIT 100`, term)
		var afterName, afterID any
		for start := 0; start < len(want); start += 2 {
			page := dirQuery(t, tx, `SELECT id, name FROM core_api.users_search($1, $2, $3, 2)`, term, afterName, afterID)
			if expected := want[start:min(start+2, len(want))]; !slices.Equal(page, expected) {
				t.Fatalf("search %q at %d got %v, want %v", term, start, page, expected)
			}
			last := page[len(page)-1]
			afterName, afterID = last.Name, last.ID
		}
	}
}
