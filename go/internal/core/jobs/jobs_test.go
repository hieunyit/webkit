package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	_, _ = sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`)
	st, _ := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	locker, _ := lock.NewPostgresSessionLocker()
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, err = pool.Exec(ctx, `TRUNCATE core.event_deliveries, core.outbox_events, core.job_schedules, core.jobs CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return pool
}

type fakeAuthz struct{ allow map[string]bool }

func (f fakeAuthz) Check(_ context.Context, p string, _ *module.ScopeRef) error {
	if f.allow[p] {
		return nil
	}
	return &module.PermissionError{Permission: p}
}
func (f fakeAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

type demoMod struct {
	module.Base
	jobs []module.JobHandler
	subs []module.Subscription
}

func (m demoMod) Name() string                  { return "demo" }
func (m demoMod) Jobs() []module.JobHandler     { return m.jobs }
func (m demoMod) Events() []module.Subscription { return m.subs }

func TestJOB01_CronParser(t *testing.T) {
	c, err := jobs.ParseCron("*/15 8 * * 1")
	if err != nil {
		t.Fatalf("parse cron: %v", err)
	}
	base := time.Date(2026, 12, 7, 7, 50, 0, 0, time.UTC) // Monday
	next := c.Next(base)
	want := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("want %v, got %v", want, next)
	}
	next2 := c.Next(next)
	want2 := time.Date(2026, 12, 7, 8, 15, 0, 0, time.UTC)
	if !next2.Equal(want2) {
		t.Fatalf("want %v, got %v", want2, next2)
	}
	if _, err := jobs.ParseCron("bad cron"); err == nil {
		t.Fatal("expected error for invalid cron")
	}
}

func TestJOB01_JOB02_JOB04_QueueEventsRetryAndAPI(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)
	var jobCalls atomic.Int32
	var evCalls atomic.Int32

	jmod := jobs.New()
	dmod := demoMod{
		jobs: []module.JobHandler{
			{
				Name: "demo.flaky",
				Handle: func(_ context.Context, j module.Job) error {
					n := jobCalls.Add(1)
					if n == 1 {
						return errors.New("transient error")
					}
					return nil
				},
			},
			{
				Name: "demo.always_fail",
				Handle: func(_ context.Context, _ module.Job) error {
					return errors.New("permanent")
				},
			},
		},
		subs: []module.Subscription{
			{
				Name:  "demo.on_user_disabled",
				Event: "user.disabled",
				Handle: func(_ context.Context, _ module.Event) error {
					n := evCalls.Add(1)
					if n == 1 {
						return errors.New("retry me")
					}
					return nil
				},
			},
		},
	}

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{"system:manage": true}}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	svc := jmod.Service()
	svc.BaseBackoff = time.Second

	// JOB-01: Enqueue with dedupe key + retry with backoff -> succeeds on 2nd attempt
	uid := uuid.New()
	actCtx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid})
	id1, err := svc.EnqueueID(actCtx, nil, module.EnqueueRequest{Name: "demo.flaky", Payload: map[string]string{"x": "1"}, Key: "dedupe-1"})
	if err != nil || id1 == uuid.Nil {
		t.Fatalf("enqueue 1: id=%v err=%v", id1, err)
	}
	idDup, err := svc.EnqueueID(actCtx, nil, module.EnqueueRequest{Name: "demo.flaky", Key: "dedupe-1"})
	if err != nil || idDup != uuid.Nil {
		t.Fatalf("expected dedupe to return nil uuid, got %v err=%v", idDup, err)
	}
	worked, err := svc.ProcessOnce(ctx)
	if !worked || err != nil {
		t.Fatalf("attempt 1: worked=%v err=%v", worked, err)
	}
	rec, _ := svc.Get(ctx, id1)
	if rec.Status != jobs.StatusQueued || rec.Attempt != 1 {
		t.Fatalf("expected queued after retryable failure, got %+v", rec)
	}
	// Advance clock past backoff -> succeeds
	now = now.Add(5 * time.Second)
	worked, err = svc.ProcessOnce(ctx)
	if !worked || err != nil {
		t.Fatalf("attempt 2: worked=%v err=%v", worked, err)
	}
	rec, _ = svc.Get(ctx, id1)
	if rec.Status != jobs.StatusSucceeded || rec.Progress != 100 {
		t.Fatalf("expected succeeded, got %+v", rec)
	}

	// JOB-02: Transactional event outbox + at-least-once retry
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return svc.Publish(ctx, tx, "user.disabled", map[string]string{"user_id": uid.String()})
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	_, _ = svc.DispatchEventsOnce(ctx) // attempt 1 fails
	if evCalls.Load() != 1 {
		t.Fatalf("expected 1 event attempt, got %d", evCalls.Load())
	}
	now = now.Add(5 * time.Second)
	_, _ = svc.DispatchEventsOnce(ctx) // attempt 2 succeeds
	if evCalls.Load() != 2 {
		t.Fatalf("expected 2 event attempts, got %d", evCalls.Load())
	}

	// JOB-04: REST API list, get, cancel, retry
	failID, _ := svc.EnqueueID(actCtx, nil, module.EnqueueRequest{Name: "demo.always_fail"})
	_, _ = pool.Exec(ctx, `UPDATE core.jobs SET max_attempts=1 WHERE id=$1`, failID)
	_, _ = svc.ProcessOnce(ctx)
	recFail, _ := svc.Get(ctx, failID)
	if recFail.Status != jobs.StatusFailed {
		t.Fatalf("expected failed, got %s", recFail.Status)
	}

	h := app.Handler()
	req := func(method, path string, ifMatch ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if len(ifMatch) > 0 {
			r.Header.Set("If-Match", ifMatch[0])
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	wList := req(http.MethodGet, "/api/v1/jobs?status=failed&include_total=true")
	if wList.Code != http.StatusOK {
		t.Fatalf("GET /jobs: %d %s", wList.Code, wList.Body.String())
	}
	var lr jobs.ListResult
	_ = json.Unmarshal(wList.Body.Bytes(), &lr)
	if len(lr.Items) != 1 || lr.Items[0].ID != failID {
		t.Fatalf("unexpected list result: %+v", lr)
	}

	// API-IFMATCH-JOBS: retry/cancel need If-Match (428 missing, 412 stale, ETag returned by GET)
	if w := req(http.MethodPost, "/api/v1/jobs/"+failID.String()+":retry"); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("API-IFMATCH-JOBS retry without If-Match: %d", w.Code)
	}
	if w := req(http.MethodPost, "/api/v1/jobs/"+failID.String()+":retry", `"v999"`); w.Code != http.StatusPreconditionFailed {
		t.Fatalf("API-IFMATCH-JOBS retry stale If-Match: %d", w.Code)
	}
	wGet := req(http.MethodGet, "/api/v1/jobs/"+failID.String())
	if wGet.Header().Get("ETag") == "" {
		t.Fatalf("API-IFMATCH-JOBS GET missing ETag")
	}
	// Retry failed job -> queued
	wRetry := req(http.MethodPost, "/api/v1/jobs/"+failID.String()+":retry", wGet.Header().Get("ETag"))
	if wRetry.Code != http.StatusOK {
		t.Fatalf("POST :retry: %d %s", wRetry.Code, wRetry.Body.String())
	}
	// Cancel queued job -> cancelled
	if w := req(http.MethodPost, "/api/v1/jobs/"+failID.String()+":cancel"); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("API-IFMATCH-JOBS cancel without If-Match: %d", w.Code)
	}
	wCancel := req(http.MethodPost, "/api/v1/jobs/"+failID.String()+":cancel", wRetry.Header().Get("ETag"))
	if wCancel.Code != http.StatusOK {
		t.Fatalf("POST :cancel: %d %s", wCancel.Code, wCancel.Body.String())
	}
	// Cancel again -> 409 invalid_state_transition
	wCancel2 := req(http.MethodPost, "/api/v1/jobs/"+failID.String()+":cancel", wCancel.Header().Get("ETag"))
	if wCancel2.Code != http.StatusConflict {
		t.Fatalf("expected 409 on double cancel, got %d", wCancel2.Code)
	}
}

func TestJobs_RedisStreamDispatchesAndPersistsResultInPostgres(t *testing.T) {
	redisURL := os.Getenv("WEBKIT_TEST_REDIS")
	if redisURL == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	pool := testPool(t)
	ctx := context.Background()
	stream, err := rediskit.New(rediskit.Options{URL: redisURL, Prefix: "wktest:jobs:" + uuid.NewString() + ":", KeySecret: []byte("0123456789abcdef"), Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	var calls atomic.Int32
	jmod := jobs.New()
	dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.redis_roundtrip", Handle: func(_ context.Context, job module.Job) error {
		calls.Add(1)
		return nil
	}}}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{"system:manage": true}}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	svc.SetRedis(stream)
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.redis_roundtrip", Payload: map[string]string{"private": "payload stays in PostgreSQL"}})
	if err != nil || id == uuid.Nil {
		t.Fatalf("enqueue: id=%s err=%v", id, err)
	}
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || !dispatched {
		t.Fatalf("dispatch: dispatched=%v err=%v", dispatched, err)
	}
	if processed, err := svc.ProcessRedisOnce(ctx, "test-consumer"); err != nil || !processed {
		t.Fatalf("consume: processed=%v err=%v", processed, err)
	}
	rec, err := svc.Get(ctx, id)
	if err != nil || rec.Status != jobs.StatusSucceeded || calls.Load() != 1 {
		t.Fatalf("job was not persisted as succeeded exactly once: record=%+v calls=%d err=%v", rec, calls.Load(), err)
	}
}

func TestJobs_RedisUnavailableFallsBackToPostgres(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	stream, err := rediskit.New(rediskit.Options{URL: "redis://127.0.0.1:1/0", Prefix: "wktest:jobs:" + uuid.NewString() + ":", KeySecret: []byte("0123456789abcdef"), Timeout: 20 * time.Millisecond, Cooldown: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	var calls atomic.Int32
	jmod := jobs.New()
	dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.redis_fallback", Handle: func(context.Context, module.Job) error {
		calls.Add(1)
		return nil
	}}}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{"system:manage": true}}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	svc.SetRedis(stream)
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.redis_fallback"})
	if err != nil || id == uuid.Nil {
		t.Fatalf("enqueue: id=%s err=%v", id, err)
	}
	// The dispatcher waits for the next poll (worked=false, no hot loop) and releases its publish claim; an outage is
	// not an error of the step (the Redis metrics and alert report it, not one log line per poll).
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || dispatched {
		t.Fatalf("dispatch during an outage: dispatched=%v err=%v", dispatched, err)
	}
	var published *time.Time
	if err := pool.QueryRow(ctx, `SELECT redis_published_at FROM core.jobs WHERE id=$1`, id).Scan(&published); err != nil || published != nil {
		t.Fatalf("publish claim not released: %v %v", published, err)
	}
	worked, err := svc.ProcessRedisOnce(ctx, "fallback-consumer")
	if err != nil || !worked {
		t.Fatalf("Redis outage should silently run the job from PostgreSQL: worked=%v err=%v", worked, err)
	}
	rec, err := svc.Get(ctx, id)
	if err != nil || rec.Status != jobs.StatusSucceeded || calls.Load() != 1 {
		t.Fatalf("PostgreSQL fallback did not persist exactly one success: record=%+v calls=%d err=%v", rec, calls.Load(), err)
	}
}
