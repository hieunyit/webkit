package webkit

import (
	"context"
	"crypto/sha256"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

type redisEnv struct {
	*p5Env
	raw    *pgxpool.Pool // not traced: changes the cache cannot know about
	user   uuid.UUID
	group  uuid.UUID
	role   uuid.UUID
	cookie string
	hash   []byte
}

// redisApp is the real app (real session middleware and permission guard) with a user who may manage users through a
// group, and their session.
func redisApp(t *testing.T, url string) *redisEnv {
	t.Helper()
	t.Setenv("WEBKIT_REDIS_URL", url)
	t.Setenv("WEBKIT_REDIS_PREFIX", "wktest:"+uuid.NewString()+":")
	e := &redisEnv{p5Env: p5DBAppWith(t, func(a *App) { a.Middleware(a.core.auth.Middleware) }, nil)}
	e.app.deps.Authz = e.app.core.rbac.Service()
	raw, err := db.Connect(context.Background(), testdb.URL(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(raw.Close)
	e.raw = raw
	e.reset()
	return e
}

func (e *redisEnv) reset() {
	e.t.Helper()
	e.user, e.group, e.role, e.cookie = e.p5Env.user("Redis"), uuid.New(), uuid.New(), strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	h := sha256.Sum256([]byte(e.cookie))
	e.hash = h[:]
	e.exec(e.app.Pool(), `INSERT INTO core.groups(id,name) VALUES($1,$2)`, e.group, "redis "+e.group.String())
	e.exec(e.app.Pool(), `INSERT INTO core.roles(id,name) VALUES($1,$2)`, e.role, "redis "+e.role.String())
	e.exec(e.app.Pool(), `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'user:manage'),($1,'group:manage')`, e.role)
	e.exec(e.app.Pool(), `INSERT INTO core.group_members(group_id,user_id) VALUES($1,$2)`, e.group, e.user)
	e.exec(e.app.Pool(), `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('group',$1,$2)`, e.group, e.role)
	e.exec(e.app.Pool(), `INSERT INTO core.sessions(id_hash,user_id,state,created_at,last_seen_at,expires_at) VALUES($1,$2,'active',now(),now(),now()+interval '1 hour')`, e.hash, e.user)
}

type execer interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

func (e *redisEnv) exec(p execer, sql string, args ...any) {
	e.t.Helper()
	ctx := context.Background()
	tx, err := p.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, sql, args...); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		e.t.Fatal(err, sql)
	}
}

func (e *redisEnv) call(method, path, body string) int {
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	r.Header.Set("Cookie", "__Host-session="+e.cookie)
	if method != "GET" { // valid in every other respect: only the session and the permission decide
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", e.app.cfg.App.BaseURL)
		r.Header.Set("Csrf-Token", e.app.core.auth.Service().CSRFToken(&auth.Session{IDHash: e.hash}))
	}
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return w.Code
}

func (e *redisEnv) read() int { return e.call("GET", "/users/"+e.actor.String(), "") }

func (e *redisEnv) newGroup() int {
	return e.call("POST", "/groups", `{"name":"redis `+uuid.NewString()+`"}`)
}

// warm makes the session and the permission answer come from Redis, and proves it.
func (e *redisEnv) warm() {
	e.t.Helper()
	for i := 0; i < 2; i++ {
		if c := e.read(); c != 200 {
			e.t.Fatalf("warm: %d", c)
		}
	}
	hits := p1Metric(metrics.PrincipalCache.WithLabelValues("hit"))
	if c := e.read(); c != 200 || p1Metric(metrics.PrincipalCache.WithLabelValues("hit")) != hits+1 {
		e.t.Fatalf("not served from the cache (%d)", c)
	}
}

// Whatever takes access away, the next read of the user is refused: no write path has to know about the cache.
func TestRedis_ChangesApplyToTheNextRead(t *testing.T) {
	u := os.Getenv("WEBKIT_TEST_REDIS")
	if u == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	e := redisApp(t, u)
	ctx := context.Background()
	inTx := func(sql string, args func() []any) func() {
		return func() { e.exec(e.app.Pool(), sql, args()...) }
	}
	user := func() []any { return []any{e.user} }
	for _, tc := range []struct {
		name string
		do   func()
		want int
	}{
		{"lock", inTx(`UPDATE core.users SET status='locked' WHERE id=$1`, user), 401},
		{"logout", func() {
			if err := e.app.core.auth.Service().DeleteSession(ctx, e.hash); err != nil {
				t.Fatal(err)
			}
		}, 401},
		{"revoke the user's sessions", func() {
			if _, err := e.app.core.auth.Service().RevokeUserSessions(ctx, e.app.Pool(), e.user, nil); err != nil {
				t.Fatal(err)
			}
		}, 401},
		{"leave the group", inTx(`DELETE FROM core.group_members WHERE user_id=$1`, user), 403},
		{"membership expires", inTx(`UPDATE core.group_members SET expires_at=now()-interval '1 second' WHERE user_id=$1`, user), 403},
		{"delete the group", inTx(`DELETE FROM core.role_bindings WHERE subject_id=$1`, func() []any { return []any{e.group} }), 403},
		{"role loses the permission", inTx(`DELETE FROM core.role_permissions WHERE role_id=$1`, func() []any { return []any{e.role} }), 403},
		{"write inside WITH", inTx(`WITH d AS (DELETE FROM core.group_members WHERE user_id=$1 RETURNING 1) SELECT count(*) FROM d`, user), 403},
		{"batch", func() {
			b := &pgx.Batch{}
			b.Queue(`SELECT 1`)
			b.Queue(`DELETE FROM core.group_members WHERE user_id=$1`, e.user)
			if err := e.app.Pool().SendBatch(ctx, b).Close(); err != nil {
				t.Fatal(err)
			}
		}, 403},
		{"commit after the caller has gone", func() {
			cctx, cancel := context.WithCancel(ctx)
			tx, err := e.app.Pool().Begin(cctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(cctx, `UPDATE core.users SET status='disabled' WHERE id=$1`, e.user); err != nil {
				t.Fatal(err)
			}
			e.warm() // reads during the transaction see the old state and cache it
			if err := tx.Commit(cctx); err != nil {
				t.Fatal(err)
			}
			cancel()
		}, 401},
	} {
		e.reset()
		e.warm()
		tc.do()
		if c := e.read(); c != tc.want {
			t.Errorf("%s: the next read got %d, want %d", tc.name, c, tc.want)
		}
	}

	// Gaining access applies at once too, and a rollback changes nothing.
	e.reset()
	e.exec(e.app.Pool(), `DELETE FROM core.group_members WHERE user_id=$1`, e.user)
	for i := 0; i < 2; i++ {
		if c := e.read(); c != 403 {
			t.Fatal(c)
		}
	}
	e.exec(e.app.Pool(), `INSERT INTO core.group_members(group_id,user_id) VALUES($1,$2)`, e.group, e.user)
	e.warm()
	tx, err := e.app.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, e.user); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)
	e.warm()
}

// The accepted limit: when an invalidation is lost, a read may be behind by PrincipalTTL at most, a write never.
func TestRedis_LostInvalidationIsBounded(t *testing.T) {
	u := os.Getenv("WEBKIT_TEST_REDIS")
	if u == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	e := redisApp(t, u)
	e.warm()
	e.exec(e.raw, `UPDATE core.users SET status='locked' WHERE id=$1`, e.user)
	if c := e.read(); c != 200 {
		t.Fatalf("expected the cached answer, got %d (the test proves nothing)", c)
	}
	if c := e.newGroup(); c != 401 {
		t.Fatalf("a write got %d", c)
	}
	e.reset()
	e.warm()
	if c := e.newGroup(); c != 201 {
		t.Fatalf("the write is refused for another reason: %d", c)
	}
	e.warm()
	e.exec(e.raw, `DELETE FROM core.group_members WHERE user_id=$1`, e.user)
	if r, w := e.read(), e.newGroup(); r != 200 || w != 403 {
		t.Fatalf("read %d (want the cached 200), write %d (want 403)", r, w)
	}
	e.reset()
	e.warm()
	e.exec(e.raw, `UPDATE core.users SET status='locked' WHERE id=$1`, e.user)
	changed := time.Now()
	for e.read() == 200 { // keep reading: reads must not keep the entry alive
		if time.Since(changed) > auth.PrincipalTTL+time.Second {
			t.Fatalf("still served %v after the change", time.Since(changed))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if c := e.read(); c != 401 {
		t.Fatal(c)
	}
}

// Without a reachable Redis the app starts, reads and writes work, and changes apply at once.
func TestRedis_DownIsHarmless(t *testing.T) {
	e := redisApp(t, "redis://127.0.0.1:1/0")
	for i := 0; i < 3; i++ {
		if c := e.read(); c != 200 {
			t.Fatal(c)
		}
	}
	e.exec(e.app.Pool(), `UPDATE core.users SET status='locked' WHERE id=$1`, e.user)
	if c := e.read(); c != 401 {
		t.Fatal(c)
	}
}
