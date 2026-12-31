package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// notes records the notifications of finished jobs.
type notes struct {
	mu   sync.Mutex
	sent []string // "<job_id> <status>"
}

func (n *notes) Send(_ context.Context, _ pgx.Tx, m module.Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, fmt.Sprint(m.Data["job_id"], " ", m.Data["status"]))
	return nil
}

func (n *notes) all() string { n.mu.Lock(); defer n.mu.Unlock(); return strings.Join(n.sent, ",") }

func t2Jobs(t *testing.T, now func() time.Time, jobsList []module.JobHandler, subs ...module.Subscription) (*jobs.Module, *notes) {
	t.Helper()
	pool := testPool(t)
	n := &notes{}
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(demoMod{jobs: jobsList, subs: subs}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz, d.Notify = fakeAuthz{}, n
		d.Clock = module.ClockFunc(now)
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return jm, n
}

func jobRow(t *testing.T, svc *jobs.Service, id uuid.UUID) (status string, attempt int, worker, lastErr string) {
	t.Helper()
	if err := svc.DB.QueryRow(context.Background(), `SELECT status, attempt, worker_id, COALESCE(last_error::text, '') FROM core.jobs WHERE id=$1`, id).
		Scan(&status, &attempt, &worker, &lastErr); err != nil {
		t.Fatal(err)
	}
	return
}

// TestT_2_PoisonJobStopsAtMaxAttempts: a job that kills its process leaves a running row with an expired lease and no
// error. Every reclaim counts as the attempt it used, so after max_attempts processes the job is failed (and its
// creator told) instead of killing one pod after another forever.
func TestT_2_PoisonJobStopsAtMaxAttempts(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	jm, sent := t2Jobs(t, func() time.Time { return now }, []module.JobHandler{{Name: "demo.poison", Handle: func(context.Context, module.Job) error {
		t.Error("the job ran again after its last attempt")
		return nil
	}}})
	svc, ctx := jm.Service(), context.Background()
	id, err := svc.EnqueueID(module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()}), nil, module.EnqueueRequest{Name: "demo.poison"})
	if err != nil {
		t.Fatal(err)
	}
	const maxAttempts = 3
	deaths := 0
	for range maxAttempts + 2 {
		// A worker claims the job and its process dies: what is left is a running row with an old lease.
		tag, err := svc.DB.Exec(ctx, `UPDATE core.jobs SET status='running', attempt=attempt+1, max_attempts=$2, worker_id='dead-pod', lease_until=clock_timestamp() - interval '1 second'
			WHERE id=$1 AND status='queued'`, id, maxAttempts)
		if err != nil {
			t.Fatal(err)
		}
		deaths += int(tag.RowsAffected())
		now = now.Add(2 * time.Minute)
		if err := svc.ReclaimLeases(ctx); err != nil {
			t.Fatal(err)
		}
	}
	st, att, _, le := jobRow(t, svc, id)
	if st != jobs.StatusFailed || att != maxAttempts || deaths != maxAttempts || !strings.Contains(le, "lease_expired") {
		t.Fatalf("status=%s attempt=%d processes killed=%d last_error=%s, want failed after %d", st, att, deaths, le, maxAttempts)
	}
	if got, want := sent.all(), id.String()+" failed"; got != want {
		t.Fatalf("notifications %q, want %q", got, want)
	}
	if worked, err := svc.ProcessOnce(ctx); worked || err != nil {
		t.Fatalf("a failed job was claimed: %v %v", worked, err)
	}
}

// TestT_2_StaleWorkerCannotFinishJob: a worker that lost its lease (long GC, network split) while another one runs the
// job can neither complete, fail, requeue nor extend it: the row belongs to (worker_id, attempt).
func TestT_2_StaleWorkerCannotFinishJob(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result error
	}{{"succeeds late", nil}, {"fails late", errors.New("boom")}} {
		t.Run(tc.name, func(t *testing.T) {
			var svc *jobs.Service
			jm, sent := t2Jobs(t, func() time.Time { return time.Now().UTC() }, []module.JobHandler{{Name: "demo.fenced", Handle: func(ctx context.Context, j module.Job) error {
				// meanwhile the lease expired and another worker claimed the next attempt
				_, err := svc.DB.Exec(ctx, `UPDATE core.jobs SET attempt=attempt+1, worker_id='other-pod', progress=10 WHERE id=$1`, j.ID)
				if err != nil {
					t.Error(err)
				}
				return tc.result
			}}})
			svc = jm.Service()
			ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
			id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.fenced"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.ProcessOnce(ctx); err != nil {
				t.Fatal(err)
			}
			if st, att, worker, _ := jobRow(t, svc, id); st != jobs.StatusRunning || att != 2 || worker != "other-pod" {
				t.Fatalf("the other worker's attempt was overwritten: status=%s attempt=%d worker=%s", st, att, worker)
			}
			if sent.all() != "" {
				t.Fatalf("stale worker sent %q", sent.all())
			}
		})
	}
}

// TestT_2_CancelledJobNotReportedSucceeded: cancelling a running job cancels its handler's context at the next
// heartbeat, and the handler's result (nil here) neither changes the state nor sends "job finished".
func TestT_2_CancelledJobNotReportedSucceeded(t *testing.T) {
	jobs.SetHeartbeatInterval(t, 50*time.Millisecond)
	started := make(chan uuid.UUID, 1)
	var stopped atomic.Bool
	jm, sent := t2Jobs(t, func() time.Time { return time.Now().UTC() }, []module.JobHandler{{Name: "demo.cancel", Handle: func(ctx context.Context, j module.Job) error {
		started <- j.ID
		select {
		case <-ctx.Done():
			stopped.Store(true)
		case <-time.After(5 * time.Second):
		}
		return nil // a handler that ignores its context and returns nil
	}}})
	svc := jm.Service()
	svc.LeaseDuration = 150 * time.Millisecond // heartbeat every 50 ms
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.cancel"})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { _, err := svc.ProcessOnce(runCtx); done <- err }()
	wait := sync.OnceValue(func() error { return <-done })
	defer func() { cancel(); _ = wait() }()
	<-started
	if _, err := svc.DB.Exec(ctx, `UPDATE core.jobs SET status='cancelled', finished_at=now(), lease_until=NULL WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if !stopped.Load() {
		t.Error("the handler's context was not cancelled")
	}
	if st, _, _, _ := jobRow(t, svc, id); st != jobs.StatusCancelled {
		t.Errorf("status = %s, want cancelled", st)
	}
	if sent.all() != "" {
		t.Errorf("cancelled job notified %q", sent.all())
	}
}

// TestT_2_DeliveryMarkedDuringShutdown: an event handled while the process shuts down (its context is cancelled during
// the handler) is recorded as delivered, or as a failed attempt. Before, the update ran on the cancelled context: the
// row stayed 'running' for 10 minutes and the event was sent again.
func TestT_2_DeliveryMarkedDuringShutdown(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("batch=%v fail=%v", batch, fail), func(t *testing.T) {
				ctx, shutdown := context.WithCancel(context.Background())
				defer shutdown()
				handle := func() error {
					shutdown()
					if fail {
						return errors.New("boom")
					}
					return nil
				}
				jm, _ := t2Jobs(t, func() time.Time { return time.Now().UTC() }, nil, module.Subscription{Name: "demo.sub", Event: "demo.thing",
					Handle: func(context.Context, module.Event) error { return handle() }})
				svc := jm.Service()
				events := 1
				if batch {
					events = 3
					svc.SetBatchHandler("demo.sub", 10, 0, func(context.Context, []module.Event) error { return handle() })
				}
				for range events {
					if err := db.WithTx(ctx, svc.DB, func(tx pgx.Tx) error { return svc.Publish(ctx, tx, "demo.thing", nil) }); err != nil {
						t.Fatal(err)
					}
				}
				if worked, err := svc.DispatchEventsOnce(ctx); !worked || err != nil {
					t.Fatalf("dispatch: %v %v", worked, err)
				}
				want := "delivered"
				if fail {
					want = "pending"
				}
				var n int
				if err := svc.DB.QueryRow(context.Background(), `SELECT count(*) FROM core.event_deliveries WHERE subscription='demo.sub' AND status=$1 AND attempt=1`, want).Scan(&n); err != nil || n != events {
					t.Fatalf("%d of %d deliveries %s (err %v)", n, events, want, err)
				}
			})
		}
	}
}

// TestT_2_RetentionBatchesAndReportsErrors: retention deletes in batches until nothing is left, and a table that cannot
// be cleaned fails the run (the job is retried and shows up as failed) without stopping the other tables.
func TestT_2_RetentionBatchesAndReportsErrors(t *testing.T) {
	jobs.SetRetentionBatch(t, 10)
	jm, _ := t2Jobs(t, func() time.Time { return time.Now().UTC() }, nil)
	svc, ctx := jm.Service(), context.Background()
	if _, err := svc.DB.Exec(ctx, `INSERT INTO core.jobs (id, name, status, run_at, finished_at)
		SELECT gen_random_uuid(), 'demo.old', 'succeeded', now() - interval '40 days', now() - interval '40 days' FROM generate_series(1, 35)`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DB.Exec(ctx, `INSERT INTO core.jobs (id, name, status, run_at, finished_at) VALUES (gen_random_uuid(), 'demo.recent', 'succeeded', now(), now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DB.Exec(ctx, `INSERT INTO core.auth_throttle (scope, key, window_start) SELECT 'ip', 't2-' || g, now() - interval '3 days' FROM generate_series(1, 25) g`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DB.Exec(ctx, `ALTER TABLE core.idempotency_keys RENAME TO idempotency_keys_t2`); err != nil {
		t.Fatal(err)
	}
	total, err := svc.RunRetention(ctx)
	if _, rerr := svc.DB.Exec(ctx, `ALTER TABLE core.idempotency_keys_t2 RENAME TO idempotency_keys`); rerr != nil {
		t.Fatal(rerr)
	}
	if err == nil || !strings.Contains(err.Error(), "core.idempotency_keys") {
		t.Errorf("retention with a broken table returned %v", err)
	}
	var old, recent, throttled int
	if err := svc.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE name='demo.old'), count(*) FILTER (WHERE name='demo.recent'),
		(SELECT count(*) FROM core.auth_throttle WHERE key LIKE 't2-%') FROM core.jobs`).Scan(&old, &recent, &throttled); err != nil {
		t.Fatal(err)
	}
	if old != 0 || recent != 1 || throttled != 0 || total < 60 {
		t.Fatalf("left: old=%d recent=%d throttled=%d, deleted %d", old, recent, throttled, total)
	}
}

// blackhole is a TCP proxy that can stop forwarding without closing anything: a NAT or load balancer that dropped the
// flow.
type blackhole struct {
	addr string
	dead atomic.Bool
}

func newBlackhole(t *testing.T, target string) *blackhole {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &blackhole{addr: l.Addr().String()}
	var (
		wg    sync.WaitGroup // the accept loop and the pipes
		mu    sync.Mutex
		conns []net.Conn
	)
	// a muted connection is never closed by the proxy: close both ends here, or its pipes outlive the test (goleak)
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, c, up)
			mu.Unlock()
			mute := &atomic.Bool{} // a connection muted once stays so; later connections work
			pipe := func(dst io.Writer, src io.Reader) {
				defer wg.Done()
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					if b.dead.Load() {
						mute.Store(true)
					}
					if !mute.Load() && n > 0 {
						if _, werr := dst.Write(buf[:n]); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}
			wg.Add(2)
			go pipe(up, c)
			go pipe(c, up)
		}
	}()
	return b
}

// TestT_2_ListenDetectsDeadConnection: a LISTEN connection whose packets vanish is noticed by the keepalive query and
// replaced (wake-ups work again); while it is healthy the keepalive neither reconnects nor loses notifications.
func TestT_2_ListenDetectsDeadConnection(t *testing.T) {
	ran := make(chan struct{}, 10)
	jm, _ := t2Jobs(t, func() time.Time { return time.Now().UTC() }, []module.JobHandler{{Name: "demo.wake", Handle: func(context.Context, module.Job) error { ran <- struct{}{}; return nil }}})
	svc := jm.Service()
	cc := svc.DB.Config().ConnConfig
	bh := newBlackhole(t, net.JoinHostPort(cc.Host, fmt.Sprint(cc.Port)))
	svc.ListenURL = (&url.URL{Scheme: "postgres", User: url.UserPassword(cc.User, cc.Password), Host: bh.addr, Path: "/" + cc.Database, RawQuery: "sslmode=disable"}).String()
	svc.PollInterval, svc.IdleMax, svc.ListenFallback = 50*time.Millisecond, time.Minute, time.Minute
	svc.ListenKeepalive, svc.ListenKeepaliveTimeout = 100*time.Millisecond, 300*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = jm.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timeout: %s (connects=%d)", what, svc.ListenerConnects())
			}
		}
	}
	wake := func(label string) {
		t.Helper()
		if _, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.wake"}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ran:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: the job was not woken by NOTIFY", label)
		}
	}
	waitFor("first connect", svc.ListenerConnected)
	// several keepalives: each one is a new statement on the listener's backend
	keepalives := map[time.Time]bool{}
	waitFor("several keepalives", func() bool {
		var at time.Time
		if err := svc.DB.QueryRow(ctx, `SELECT query_start FROM pg_stat_activity
			WHERE application_name='webkit-listener' AND datname=current_database()`).Scan(&at); err == nil {
			keepalives[at] = true
		}
		return len(keepalives) >= 5
	})
	wake("healthy")
	if n := svc.ListenerConnects(); n != 1 {
		t.Fatalf("the keepalive reconnected a healthy listener: connects=%d", n)
	}
	bh.dead.Store(true)
	waitFor("dead connection noticed", func() bool { return !svc.ListenerConnected() })
	bh.dead.Store(false)
	waitFor("reconnect", func() bool { return svc.ListenerConnected() && svc.ListenerConnects() >= 2 })
	time.Sleep(300 * time.Millisecond)
	wake("after reconnect")
}

// TestU_RetriedJobIsFencedFromItsOldRun: :retry starts again at attempt 1, possibly on the same worker, while the old
// run is still finishing. The old run can neither finish the new one nor write its progress or result.
func TestU_RetriedJobIsFencedFromItsOldRun(t *testing.T) {
	var svc *jobs.Service
	var runs atomic.Int32
	oldStarted, newStarted, oldDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	jm, sent := t2Jobs(t, func() time.Time { return time.Now().UTC() }, []module.JobHandler{{Name: "demo.aba", Handle: func(ctx context.Context, j module.Job) error {
		if runs.Add(1) == 1 {
			if err := svc.UpdateProgress(ctx, j.ID, 5, "old"); err != nil {
				t.Errorf("the owner's progress was refused: %v", err)
			}
			close(oldStarted)
			<-newStarted
			if err := svc.UpdateProgress(ctx, j.ID, 99, "old"); !errors.Is(err, jobs.ErrClaimLost) {
				t.Errorf("stale progress: %v", err)
			}
			if err := svc.SetResult(ctx, j.ID, "old"); !errors.Is(err, jobs.ErrClaimLost) {
				t.Errorf("stale result: %v", err)
			}
			return nil
		}
		close(newStarted)
		<-oldDone
		if st, _, _, _ := jobRow(t, svc, j.ID); st != jobs.StatusRunning {
			t.Errorf("the old run finished the new one: %s", st)
		}
		return svc.SetResult(ctx, j.ID, "new")
	}}})
	svc = jm.Service()
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.aba"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(oldDone)
		if _, err := svc.ProcessOnce(ctx); err != nil {
			t.Error(err)
		}
	}()
	<-oldStarted
	// Presumed dead and failed; an admin presses retry (RetryJob); the same worker process claims it, again as attempt 1.
	if _, err := svc.DB.Exec(ctx, `UPDATE core.jobs SET status='queued', attempt=0, lease_until=NULL WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.ProcessOnce(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	var result string
	if err := svc.DB.QueryRow(ctx, `SELECT COALESCE(result #>> '{}','') FROM core.jobs WHERE id=$1`, id).Scan(&result); err != nil {
		t.Fatal(err)
	}
	if st, att, _, _ := jobRow(t, svc, id); st != jobs.StatusSucceeded || att != 1 || result != "new" {
		t.Fatalf("status=%s attempt=%d result=%q", st, att, result)
	}
	if got, want := sent.all(), id.String()+" succeeded"; got != want {
		t.Fatalf("notifications %q, want %q", got, want)
	}
}
