package auth

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
)

func testCache(t *testing.T, key string) *PrincipalCache {
	t.Helper()
	u := os.Getenv("WEBKIT_TEST_REDIS")
	if u == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	r, err := rediskit.New(rediskit.Options{URL: u, Prefix: "wktest:" + uuid.NewString() + ":", KeySecret: []byte("0123456789abcdef"), Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	c := NewPrincipalCache(r)
	if err := c.UseKey([]byte(key)); err != nil {
		t.Fatal(err)
	}
	return c
}

func testSession() *Session {
	now := time.Now()
	return &Session{IDHash: sha([]byte(uuid.NewString())), UserID: uuid.New(), State: StateActive, CreatedAt: now, LastSeenAt: now,
		ExpiresAt: now.Add(time.Hour), userName: "Ann", userEmail: "ann@corp.vn", userStatus: "active"}
}

func (c *PrincipalCache) has(h []byte) bool { p, _ := c.get(context.Background(), h); return p != nil }

func TestPrincipalCache_RoundTrip(t *testing.T) {
	ctx, c, s := context.Background(), testCache(t, "key"), testSession()
	p, f := c.get(ctx, s.IDHash)
	if p != nil || !f.ok {
		t.Fatal("hit on an empty cache")
	}
	s.userSuper = true
	s.principal = c.put(ctx, s, f)
	if s.principal == nil {
		t.Fatal("not stored")
	}
	rctx := context.WithValue(ctx, sessionKey, s)
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	_, _ = CachedPerm(rctx, s.UserID, "a", func() (bool, error) { return true, nil })
	_, _ = CachedPerm(rctx, s.UserID, "b", func() (bool, error) { return false, nil })
	_, _ = CachedScopeIDs(rctx, s.UserID, "c", func() ([]uuid.UUID, error) { return ids, nil })
	s.principal.flush(ctx)

	p, _ = c.get(ctx, s.IDHash)
	if p == nil {
		t.Fatal("miss")
	}
	got := p.session()
	if got.UserID != s.UserID || !got.userSuper || got.userEmail != "ann@corp.vn" || got.userStatus != "active" || !got.ExpiresAt.Equal(s.ExpiresAt) {
		t.Fatalf("%+v", got)
	}
	asked := 0
	ask := func() (bool, error) { asked++; return false, nil }
	rctx = context.WithValue(ctx, sessionKey, got)
	if a, _ := CachedPerm(rctx, s.UserID, "a", ask); !a || asked != 0 {
		t.Fatal("a: not from the cache")
	}
	if b, _ := CachedPerm(rctx, s.UserID, "b", func() (bool, error) { asked++; return true, nil }); b || asked != 0 {
		t.Fatal("b: not from the cache")
	}
	if l, _ := CachedScopeIDs(rctx, s.UserID, "c", nil); !slices.Equal(l, ids) {
		t.Fatal(l)
	}
	if _, _ = CachedPerm(rctx, uuid.New(), "a", ask); asked != 1 {
		t.Fatal("answered for another user than the session's")
	}
	// A request that runs longer than the entry may live asks again.
	c.now = func() time.Time { return time.Now().Add(PrincipalTTL + time.Second) }
	if a, _ := CachedPerm(rctx, s.UserID, "a", ask); a || asked != 2 {
		t.Fatal("a long request kept using an old answer")
	}
	// Redis holds neither the name, the address nor a readable permission.
	if raw := p.raw; strings.Contains(raw, "ann") || strings.Contains(raw, "Perms") {
		t.Fatal("readable entry")
	}
}

// A request that read PostgreSQL before a change must not store what it read after the change was invalidated.
func TestPrincipalCache_LateFillAndLateLearnAreRefused(t *testing.T) {
	ctx, c := context.Background(), testCache(t, "key")
	for name, drop := range map[string]func(*Session) error{
		"all":          func(*Session) error { return c.drop(ctx, true, nil, nil) },
		"session":      func(s *Session) error { return c.drop(ctx, false, [][]byte{s.IDHash}, nil) },
		"user":         func(s *Session) error { return c.drop(ctx, false, nil, []uuid.UUID{s.UserID}) },
		"another user": func(*Session) error { return c.drop(ctx, false, nil, []uuid.UUID{uuid.New()}) },
	} {
		s := testSession()
		_, f := c.get(ctx, s.IDHash)
		if err := drop(s); err != nil {
			t.Fatal(err)
		}
		if c.put(ctx, s, f) != nil || c.has(s.IDHash) {
			t.Errorf("%s: late fill stored", name)
		}
		_, f = c.get(ctx, s.IDHash)
		s.principal = c.put(ctx, s, f)
		if s.principal == nil {
			t.Fatalf("%s: a new fill is refused", name)
		}
		if name == "another user" {
			continue
		}
		rctx := context.WithValue(ctx, sessionKey, s)
		_, _ = CachedPerm(rctx, s.UserID, "p", func() (bool, error) { return true, drop(s) })
		if s.principal.flush(ctx); c.has(s.IDHash) {
			t.Errorf("%s: a late permission answer brought the entry back", name)
		}
		// Dropped and stored again by another request: the old request's answer stays out.
		_, f = c.get(ctx, s.IDHash)
		old := s.principal
		old.raw, old.dirty = "stale", true
		n := c.put(ctx, testSessionOf(s), f)
		old.flush(ctx)
		if p, _ := c.get(ctx, s.IDHash); n == nil || p == nil || len(p.d.Perms) != 0 {
			t.Errorf("%s: an old answer reached a new entry", name)
		}
	}
}

func testSessionOf(s *Session) *Session { c := *s; c.principal = nil; return &c }

func TestPrincipalCache_ForgedSwappedOrOldEntriesAreMisses(t *testing.T) {
	ctx, c := context.Background(), testCache(t, "key")
	store := func(s *Session) *principal { _, f := c.get(ctx, s.IDHash); return c.put(ctx, s, f) }
	set := rediskit.NewScript(`redis.call('SET',KEYS[1],ARGV[1],'PX',5000) return 1`)
	put := func(key, v string) {
		if _, err := c.r.Run(ctx, "test", true, set, []string{key}, v); err != nil {
			t.Fatal(err)
		}
	}
	admin, user := testSession(), testSession()
	a, u := store(admin), store(user)
	put(u.key, a.raw)
	if c.has(user.IDHash) {
		t.Error("the entry of another session was accepted")
	}
	put(u.key, `{"Super":true}`)
	if c.has(user.IDHash) {
		t.Error("an unsealed entry was accepted")
	}
	other := &PrincipalCache{r: c.r, now: time.Now}
	if err := other.UseKey([]byte("another key")); err != nil {
		t.Fatal(err)
	}
	if other.has(admin.IDHash) {
		t.Error("an entry sealed with another key was accepted")
	}
	if !c.has(admin.IDHash) {
		t.Fatal("lost")
	}
	c.now = func() time.Time { return time.Now().Add(PrincipalTTL + time.Second) } // whatever TTL Redis kept
	if c.has(admin.IDHash) {
		t.Error("an entry older than the TTL was accepted")
	}
}

// Every write that the cache depends on is recognised, whatever its form; the rest is left alone.
func TestInvalidator_Statements(t *testing.T) {
	for sql, want := range map[string]bool{
		"UPDATE core.users SET name=$1":                                          true,
		"update  core.users\nset name=$1":                                        true,
		"-- name: X :exec\nDELETE FROM ONLY core.sessions":                       true,
		"WITH g AS (DELETE FROM core.group_members RETURNING 1) SELECT * FROM g": true,
		`INSERT INTO "core"."role_bindings"(id) VALUES($1)`:                      true,
		"TRUNCATE TABLE core.roles":                                              true,
		"MERGE INTO core.groups g USING x ON true WHEN MATCHED THEN DELETE":      true,
		`COPY "core"."group_members" (a) FROM STDIN`:                             true,
		"SELECT * FROM core.users WHERE id=$1 FOR UPDATE":                        false,
		"UPDATE core.user_preferences SET theme=$1":                              false,
		"INSERT INTO core.audit_events(id) SELECT id FROM core.users":            false,
		"DELETE FROM core.permissions WHERE code=$1":                             true,
		"DELETE FROM inventory.users":                                            false,
	} {
		if _, ok := effectOf(sql); ok != want {
			t.Errorf("%v, want %v: %s", ok, want, sql)
		}
	}
	if e, _ := effectOf("UPDATE core.users SET status='locked'"); e.kind != dropsAll {
		t.Error("an unlisted write must drop everything")
	}
}

// The short list of writeEffects is checked against the generated queries: the names exist once, and the argument is
// the column it is taken for.
func TestInvalidator_ListedEffectsMatchTheQueries(t *testing.T) {
	files, _ := filepath.Glob("../*/store/*.sql.go")
	if len(files) < 10 {
		t.Fatal("generated queries not found")
	}
	rx := regexp.MustCompile("(?s)const \\w+ = `(-- name: (\\w+) .*?)`")
	found, tables := map[string][]string{}, map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rx.FindAllStringSubmatch(string(b), -1) {
			found[m[2]] = append(found[m[2]], m[1])
			switch m[2] { // what an entry is computed from
			case "SessionGet", "UserHasGlobalPerm", "UserScopeIDs", "UserHasPermAnywhere":
				for _, x := range regexp.MustCompile(`core\.(\w+)`).FindAllStringSubmatch(m[1], -1) {
					tables[x[1]] = true
				}
			}
		}
	}
	for tb := range tables {
		if !slices.Contains(principalTables, tb) {
			t.Errorf("core.%s is read for cached answers but its writes are not watched", tb)
		}
	}
	if len(tables) < 6 {
		t.Errorf("tables found: %v", tables)
	}
	column := map[writeKind]string{dropsSession: "id_hash", dropsUser: "(?:user_id|id)"}
	for name, e := range writeEffects {
		if len(found[name]) != 1 {
			t.Errorf("%s: %d queries with this name", name, len(found[name]))
			continue
		}
		sql := found[name][0]
		if got, ok := effectOf(sql); !ok || got != e {
			t.Errorf("%s: classified %v %v", name, got, ok)
		}
		if e.kind == dropsNothing {
			continue
		}
		arg := fmt.Sprintf(`\$%d\b`, e.arg+1)
		where := regexp.MustCompile(`\b` + column[e.kind] + `\s*=\s*` + arg)
		insert := regexp.MustCompile(`\(group_id,user_id,source\) VALUES\(\$1,` + arg)
		if !where.MatchString(sql) && !insert.MatchString(sql) {
			t.Errorf("%s: argument %d is not the %s\n%s", name, e.arg, column[e.kind], sql)
		}
	}
}
