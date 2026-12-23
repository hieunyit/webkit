package testkit_test

// PRF-09: one audited write (POST /api/v1/groups, cookie session) through the whole server, with the audit hash chain
// off and on, from 1, 4 and 10 concurrent writers. Reports ns/op, writes/s, B/op, allocs/op and sql/op. Only allocs/op,
// B/op and sql/op are gated (tools/perf/benchcmp.sh, BENCH_SET=write); ns/op has no threshold (docs/PERF.md).
//
//	BENCH_SET=write tools/perf/benchcmp.sh run /tmp/new.txt   # with WEBKIT_TEST_DB set
//
// WEBKIT_TEST_DB only names the Postgres server (and a user that may create databases): each chain mode creates its own
// webkit_perf_write_<random> database and drops it afterwards. No other database is written to.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/testkit"
)

// switchedCounter forwards to testkit.QueryCounter only while on: the counter keeps every statement it saw, which must
// not be charged to the allocations of the timed loop.
type switchedCounter struct {
	on atomic.Bool
	testkit.QueryCounter
}

func (c *switchedCounter) TraceQueryStart(ctx context.Context, conn *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !c.on.Load() {
		return ctx
	}
	return c.QueryCounter.TraceQueryStart(ctx, conn, d)
}

var perfDBName = regexp.MustCompile(`^webkit_perf_write_[0-9a-f]+$`)

// newPerfDB creates a database for one benchmark, points WEBKIT_TEST_DB at it and drops it when the benchmark ends.
func newPerfDB(b *testing.B) {
	b.Helper()
	admin := testdb.URL(b)
	u, err := url.Parse(admin)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		b.Fatal("WEBKIT_TEST_DB must be a postgres:// URL")
	}
	if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" && h != "::1" && os.Getenv("PERF_I_KNOW") != "1" {
		b.Fatalf("refusing to create a benchmark database on non-local host %q (PERF_I_KNOW=1 overrides)", h)
	}
	raw := make([]byte, 6)
	_, _ = rand.Read(raw)
	name := "webkit_perf_write_" + hex.EncodeToString(raw)
	if !perfDBName.MatchString(name) {
		b.Fatalf("bad benchmark database name %q", name)
	}
	exec := func(sql string) error {
		ctx := context.Background()
		c, err := pgx.Connect(ctx, admin)
		if err != nil {
			return err
		}
		defer func() { _ = c.Close(ctx) }()
		_, err = c.Exec(ctx, sql)
		return err
	}
	if err := exec("CREATE DATABASE " + name); err != nil {
		b.Fatalf("create %s: %v", name, err)
	}
	b.Cleanup(func() { // registered before the server's cleanup, so it runs after the server stopped
		if err := exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"); err != nil {
			b.Errorf("drop %s: %v", name, err)
		}
	})
	u.Path = "/" + name
	b.Setenv("WEBKIT_TEST_DB", u.String())
}

func BenchmarkPRF09_AuditedWrite(b *testing.B) {
	for _, mode := range []struct{ name, tamper string }{{"chain=off", "none"}, {"chain=on", "hash_chain"}} {
		b.Run(mode.name, func(b *testing.B) { benchAuditedWrite(b, mode.tamper) })
	}
}

func benchAuditedWrite(b *testing.B, tamper string) {
	newPerfDB(b)
	b.Setenv("WEBKIT_AUDIT_TAMPER_EVIDENCE", tamper)
	b.Setenv("WEBKIT_TEST_REDIS", "") // same code path on every machine: no Redis
	counter := &switchedCounter{}
	base, app := startFullServer(b, counter)
	ctx := context.Background()
	pool := app.Pool()

	// group:manage is a global-only permission, so the writer is a super admin.
	const password = "correct horse battery staple"
	hash, err := auth.HashPassword(password)
	if err != nil {
		b.Fatal(err)
	}
	var uid uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO core.users(email,name,status,is_super_admin) VALUES('bench@example.com','Bench','active',true) RETURNING id`).Scan(&uid); err != nil {
		b.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, uid, hash); err != nil {
		b.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id) SELECT gen_random_uuid(),'user',$1,id FROM core.roles WHERE code='super_admin'`, uid); err != nil {
		b.Fatal(err)
	}

	// serve calls the handler in-process: the whole middleware chain, without the allocations of an HTTP client.
	serve := func(path, body string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
		r.Header.Set("Origin", base)
		r.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	login := serve("/api/v1/auth/sessions", `{"email":"bench@example.com","password":"`+password+`"}`, nil)
	var session struct {
		CsrfToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(login.Body.Bytes(), &session)
	cookies := login.Result().Cookies()
	if session.CsrfToken == "" || len(cookies) == 0 {
		b.Fatalf("login: %d %s", login.Code, login.Body)
	}
	cookie := cookies[len(cookies)-1].Name + "=" + cookies[len(cookies)-1].Value
	// A super admin must enrol MFA first. The benchmark measures writes, not enrolment: activate the session directly.
	if _, err := pool.Exec(ctx, `UPDATE core.sessions SET state='active' WHERE user_id=$1`, uid); err != nil {
		b.Fatal(err)
	}

	write := func() bool {
		key := uuid.NewString()
		w := serve("/api/v1/groups", `{"name":"bench-`+key+`"}`,
			map[string]string{"Cookie": cookie, "Csrf-Token": session.CsrfToken, "Idempotency-Key": key})
		if w.Code != http.StatusCreated {
			b.Errorf("POST /groups: %d %s", w.Code, w.Body)
			return false
		}
		return true
	}
	for i := 0; i < 20; i++ { // warm the pool, the permission and settings caches and the prepared statements
		if !write() {
			b.FailNow()
		}
	}
	const sampled = 5
	counter.on.Store(true)
	statements := counter.Measure(func() {
		for i := 0; i < sampled; i++ {
			write()
		}
	})
	log := counter.Statements()
	counter.on.Store(false)
	counter.Reset()
	if statements%sampled != 0 {
		b.Logf("%d statements in %d writes (background statements were counted):\n  %s", statements, sampled, strings.Join(log, "\n  "))
	}
	sqlPerOp := float64(statements / sampled)

	for _, g := range []struct {
		name    string
		writers int
	}{{"writers=1", 1}, {"writers=4", 4}, {"writers=10", 10}} {
		b.Run(g.name, func(b *testing.B) {
			var next atomic.Int64
			var wg sync.WaitGroup
			b.ReportAllocs()
			b.ResetTimer()
			for range g.writers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for next.Add(1) <= int64(b.N) {
						if !write() {
							return
						}
					}
				}()
			}
			wg.Wait()
			b.StopTimer()
			b.ReportMetric(sqlPerOp, "sql/op")
			b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "writes/s")
		})
	}

	// The two modes must really differ, else the comparison means nothing.
	var chained int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE action='group.created' AND event_hash IS NOT NULL`).Scan(&chained); err != nil {
		b.Fatal(err)
	}
	if on := tamper == "hash_chain"; on != (chained > 0) {
		b.Fatalf("tamper_evidence=%s but %d chained events", tamper, chained)
	}
}
