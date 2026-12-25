// Package jobs implements JOB-01..04: Postgres SKIP LOCKED job queue, cron schedules,
// transactional outbox event bus with at-least-once retry delivery, retention job, and admin API.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"log/slog"
	"math"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/jobs/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
)

const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

type JobRecord struct {
	ID              uuid.UUID       `json:"id"`
	Kind            string          `json:"kind"`
	Module          string          `json:"module,omitempty"`
	Payload         json.RawMessage `json:"payload,omitempty"`
	Status          string          `json:"status"`
	Attempt         int             `json:"attempt"`
	MaxAttempts     int             `json:"max_attempts"`
	RunAt           time.Time       `json:"run_at"`
	StartedAt       *time.Time      `json:"started_at,omitempty"`
	FinishedAt      *time.Time      `json:"finished_at,omitempty"`
	Progress        int             `json:"progress"`
	ProgressMessage string          `json:"progress_message,omitempty"`
	Result          json.RawMessage `json:"result,omitempty"`
	Error           json.RawMessage `json:"error,omitempty"`
	Cancellable     bool            `json:"is_cancellable"`
	CreatedBy       *uuid.UUID      `json:"created_by,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	// Version is the row version, the source of the job's ETag (If-Match of :cancel/:retry and items of the
	// batch actions).
	Version int64 `json:"version"`
}

type Service struct {
	DB            *pgxpool.Pool
	Tx            module.TxRunner
	Audit         module.Audit
	Authz         module.Authz
	Notify        module.Notifier
	Clock         module.Clock
	Log           *slog.Logger
	WorkerID      string
	PollInterval  time.Duration
	LeaseDuration time.Duration
	BaseBackoff   time.Duration
	MaxBackoff    time.Duration
	Concurrency   int           // S2: parallel job workers (jobs.concurrency, default 4)
	IdleMax       time.Duration // S2: idle poll backoff ceiling (default 5s)
	// ListenFallback is the safety poll while the LISTEN connection is up (P4b, default 30s); NoListen disables
	// LISTEN/NOTIFY wake-up entirely (polling only, as before P4b).
	ListenFallback  time.Duration
	ListenKeepalive time.Duration // interval of the query that checks an idle LISTEN connection (default 25s)
	// ListenKeepaliveTimeout is how long that query may take before the connection is replaced (default 5s).
	ListenKeepaliveTimeout time.Duration
	NoListen               bool
	// ListenURL is db.listen_url (Q2): the LISTEN connection's DSN when the pool goes through a transaction pooler.
	ListenURL string
	// Redis is an at-least-once worker transport. PostgreSQL remains the transactional producer and canonical status store.
	Redis *rediskit.Client
	// RedisRedispatchAfter is jobs.redis_redispatch_after: a job published to Redis and still queued after this long is
	// published again (Redis lost the entry). Default 1m.
	RedisRedispatchAfter time.Duration
	// RedisClaimTimeout is jobs.redis_dispatch_claim_timeout: a publish claim not confirmed within this long (the
	// dispatcher stopped between claim and publish) is taken over by another dispatcher. Default 5s.
	RedisClaimTimeout time.Duration

	wake atomic.Pointer[waker]

	lastReclaim     atomic.Int64 // unix nanos of the last lease reclaim (throttled, S2)
	unknownSchedMu  sync.Mutex
	unknownSchedLog map[string]time.Time // schedule rows this build does not register -> when last logged
	redisGroupReady atomic.Bool
	// DeliveryLease is how long an event delivery may stay 'running' without a renewal before it is reclaimed (N2,
	// default 10m). The dispatcher renews it every lease/3 while the handler runs, so only the deliveries of a
	// dispatcher that is gone are reclaimed. The attempt counts.
	DeliveryLease time.Duration
	lanes         dispatchLanes
	// UnregisteredFailAfter is jobs.unregistered_fail_after: a job or delivery whose handler this build does not
	// register goes back to the queue without using an attempt (bounce); one that has bounced this long is failed
	// (default 24h; Init raises values under 1h to 1h).
	UnregisteredFailAfter time.Duration
	bounceMu              sync.Mutex
	bounceLog             map[string]time.Time // "kind name" of bounced work -> when last logged
	// EventConcurrency is events.concurrency (COR-11): event dispatchers per process, default 1.
	EventConcurrency int
	// HandlerTimeout is jobs.handler_timeout: the timeout of job handlers and subscribers that declare none
	// (module.JobHandler.Timeout, module.Subscription.Timeout). 0 = none.
	HandlerTimeout time.Duration

	mu          sync.RWMutex
	handlers    map[string]module.JobHandler
	jobModules  map[string]string
	schedules   map[string]*CronExpr
	subsByEvent map[string][]module.Subscription
	subsByName  map[string]module.Subscription
	batchSubs   map[string]batchSub // M1: subscriptions delivered in batches (SetBatchHandler); kept across SetRegistry
	subModules  map[string]string   // subscription name -> module (plugin gate)
	redisCursor map[string]string   // XAUTOCLAIM cursor per Redis consumer

	// Plugins gates the jobs and deliveries of plugins that are not enabled and wraps their handlers with the
	// plugin isolation (recover, worker cap, breaker). nil = no plugins (P1, plugin-contract §5).
	Plugins plugingate.Jobs
}

// skipLists returns the job names and subscription names that must not be claimed now (gated plugins, or plugins
// at their worker cap). Always non-nil: NOT (x = ANY(NULL)) would exclude every row.
func (s *Service) skipLists() (jobs, subs []string) {
	jobs, subs = []string{}, []string{}
	g := s.Plugins
	if g == nil {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for name, mod := range s.jobModules {
		if g.IsPlugin(mod) && !g.Claimable(mod, s.handlers[name].Obligation) {
			jobs = append(jobs, name)
		}
	}
	for name, mod := range s.subModules {
		if g.IsPlugin(mod) && !g.Claimable(mod, false) {
			subs = append(subs, name)
		}
	}
	return
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) backoff(attempt int) time.Duration {
	base := s.BaseBackoff
	if base <= 0 {
		base = 2 * time.Second
	}
	maxB := s.MaxBackoff
	if maxB <= 0 {
		maxB = 10 * time.Minute
	}
	mult := math.Pow(2, float64(max(attempt-1, 0)))
	d := time.Duration(float64(base) * mult)
	if d > maxB {
		return maxB
	}
	return d
}

// Enqueue implements module.Jobs: inserts a job in tx (or own tx if nil).
func (s *Service) Enqueue(ctx context.Context, tx pgx.Tx, req module.EnqueueRequest) error {
	_, err := s.EnqueueID(ctx, tx, req)
	return err
}

// EnqueueID enqueues a job and returns its UUIDv7 (or uuid.Nil if deduplicated against an active job).
func (s *Service) EnqueueID(ctx context.Context, tx pgx.Tx, req module.EnqueueRequest) (uuid.UUID, error) {
	if req.Name == "" {
		return uuid.Nil, errors.New("job name is required")
	}
	payload := []byte("{}")
	if req.Payload != nil {
		b, err := json.Marshal(req.Payload)
		if err != nil {
			return uuid.Nil, fmt.Errorf("marshal job payload: %w", err)
		}
		payload = b
	}
	runAt := req.RunAt
	if runAt.IsZero() {
		runAt = s.now()
	}
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	s.mu.RLock()
	modName := s.jobModules[req.Name]
	s.mu.RUnlock()

	var createdBy *uuid.UUID
	if a, ok := module.ActorFrom(ctx); ok && a.ID != uuid.Nil {
		cid := a.ID
		createdBy = &cid
	}
	var dedupeKey *string
	if req.Key != "" {
		k := req.Key
		dedupeKey = &k
	}

	exec := func(q store.DBTX) (uuid.UUID, error) {
		outID, err := store.New(q).InsertJob(ctx, store.InsertJobParams{
			ID: id, Name: req.Name, Module: modName, Payload: payload, DedupeKey: dedupeKey,
			RunAt: runAt.UTC(), CreatedBy: createdBy, Now: s.now(),
		})
		if db.IsNoRows(err) {
			return uuid.Nil, nil // deduplicated
		}
		return outID, err
	}
	if tx != nil {
		return exec(tx)
	}
	return exec(s.DB)
}

// Subscriptions returns the registered event subscriptions (event type -> subscription names). The plugin isolation
// layer mirrors them into core.event_subscriptions so core_api.publish_event can fan plugin events out (P2).
func (s *Service) Subscriptions() map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string][]string, len(s.subsByEvent))
	for t, subs := range s.subsByEvent {
		for _, sub := range subs {
			out[t] = append(out[t], sub.Name)
		}
	}
	return out
}

// Publish implements module.Events: writes event + per-subscription delivery rows inside tx (JOB-02).
func (s *Service) Publish(ctx context.Context, tx pgx.Tx, eventType string, data any) error {
	if eventType == "" {
		return errors.New("event type is required")
	}
	raw := []byte("{}")
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("marshal event data: %w", err)
		}
		raw = b
	}
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	now := s.now()

	s.mu.RLock()
	subs := append([]module.Subscription(nil), s.subsByEvent[eventType]...)
	s.mu.RUnlock()

	write := func(t pgx.Tx) error {
		q := store.New(t)
		if err := q.InsertOutboxEvent(ctx, store.InsertOutboxEventParams{ID: id, Type: eventType, Source: "", OccurredAt: now, Data: raw}); err != nil {
			return err
		}
		for _, sub := range subs {
			if err := q.InsertEventDelivery(ctx, store.InsertEventDeliveryParams{EventID: id, Subscription: sub.Name, NextAttemptAt: now}); err != nil {
				return err
			}
		}
		return nil
	}
	if tx != nil {
		return write(tx)
	}
	return s.Tx.WithTx(ctx, write)
}

// UpdateProgress records job progress (0..100).
func (s *Service) UpdateProgress(ctx context.Context, jobID uuid.UUID, progress int, msg string) error {
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	claim := claimOf(ctx, jobID)
	n, err := store.New(s.DB).UpdateJobProgress(ctx, store.UpdateJobProgressParams{ID: jobID, Progress: int32(progress), Message: msg, Now: s.now(), WorkerID: claim})
	return lostClaim(claim, n, err)
}

// SetResult stores a JSON result on a job.
func (s *Service) SetResult(ctx context.Context, jobID uuid.UUID, result any) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	claim := claimOf(ctx, jobID)
	n, err := store.New(s.DB).SetJobResult(ctx, store.SetJobResultParams{ID: jobID, Result: b, Now: s.now(), WorkerID: claim})
	return lostClaim(claim, n, err)
}

// ErrClaimLost: the handler's run no longer owns the job (cancelled, lease expired, retried); it should stop.
var ErrClaimLost = errors.New("jobs: this run no longer owns the job")

type (
	claimKey struct{}
	jobClaim struct {
		id    uuid.UUID
		token string
	}
)

// claimOf is the claim token of the run that ctx belongs to, "" outside a handler of job id.
func claimOf(ctx context.Context, id uuid.UUID) string {
	if c, ok := ctx.Value(claimKey{}).(jobClaim); ok && c.id == id {
		return c.token
	}
	return ""
}

func lostClaim(claim string, n int64, err error) error {
	if err == nil && n == 0 && claim != "" {
		return ErrClaimLost
	}
	return err
}

// ProcessOnce claims and runs at most one due job using FOR UPDATE SKIP LOCKED (JOB-01).
func (s *Service) ProcessOnce(ctx context.Context) (bool, error) { return s.processOne(ctx, nil) }

// ProcessJob claims the specified due job. Stream delivery is only a hint; PostgreSQL status/lease fences duplicates.
func (s *Service) ProcessJob(ctx context.Context, id uuid.UUID) (bool, error) {
	if id == uuid.Nil {
		return false, errors.New("job id is required")
	}
	return s.processOne(ctx, &id)
}

func (s *Service) processOne(ctx context.Context, jobID *uuid.UUID) (bool, error) {
	now := s.now()
	s.reclaimLeasesThrottled(ctx, now)

	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	skipJobs, _ := s.skipLists()
	var rec store.ClaimDueJobRow
	if jobID != nil {
		// Waits for a briefly locked row (see ClaimDueJobByID): skipping it would drop the stream entry.
		var r store.ClaimDueJobByIDRow
		r, err = store.New(tx).ClaimDueJobByID(ctx, store.ClaimDueJobByIDParams{ID: *jobID, Now: now, SkipNames: skipJobs})
		rec = store.ClaimDueJobRow(r)
	} else {
		rec, err = store.New(db.CustomPlans(tx)).ClaimDueJob(ctx, store.ClaimDueJobParams{Now: now, SkipNames: skipJobs})
	}
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.mu.RLock()
	h, registered := s.handlers[rec.Name]
	s.mu.RUnlock()
	if !registered || h.Handle == nil {
		return true, s.bounceJob(ctx, tx, rec, now)
	}
	rec.Attempt++
	lease := s.leaseFor(rec.Name)
	// Unique per claim: :retry starts again at attempt 1, possibly on this worker, while an old run is still finishing.
	claim := s.WorkerID + "/" + uuid.NewString()
	if err := store.New(tx).StartJob(ctx, store.StartJobParams{
		ID: rec.ID, Attempt: rec.Attempt, Now: now, WorkerID: claim, LeaseSeconds: lease.Seconds(),
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}

	s.mu.RLock()
	h, ok := s.handlers[rec.Name] // checked before the claim; the registry may have been replaced since
	owner := s.jobModules[rec.Name]
	s.mu.RUnlock()

	var runErr error
	if !ok || h.Handle == nil {
		runErr = fmt.Errorf("unknown job handler %q", rec.Name)
	} else if g := s.Plugins; g != nil && owner != "" && rec.Module != "" && rec.Module != owner &&
		(g.IsPlugin(owner) || g.IsPlugin(rec.Module)) {
		// P7 (review H4): a plugin may only enqueue its own job kinds; a job queued under another module's name never
		// reaches that module's handler (core_api.enqueue_job also refuses another plugin's prefix).
		s.logger().Error("job refused: enqueued by a module that does not own it", "job_id", rec.ID.String(), "job", rec.Name,
			"module", rec.Module, "plugin", owner)
		rec.MaxAttempts = rec.Attempt
		runErr = fmt.Errorf("job %q belongs to %s, enqueued by %s", rec.Name, owner, rec.Module)
	} else {
		handlerStarted := time.Now()
		runErr = s.runHandler(ctx, h, claim, module.Job{ID: rec.ID, Name: rec.Name, Payload: rec.Payload, Attempt: int(rec.Attempt)}, lease)
		outcome := "success"
		if runErr != nil {
			outcome = "error"
		}
		jobModule := owner
		if jobModule == "" {
			jobModule = rec.Module
		}
		metrics.JobDuration.WithLabelValues(jobModule, outcome).Observe(time.Since(handlerStarted).Seconds())
	}

	// Bookkeeping must survive shutdown: ctx may already be cancelled while the handler was running.
	bookCtx, bookCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer bookCancel()
	dbq := store.New(s.DB)
	doneAt := s.now()
	if runErr == nil {
		n, err := dbq.MarkJobSucceeded(bookCtx, store.MarkJobSucceededParams{ID: rec.ID, WorkerID: claim, Attempt: rec.Attempt, DoneAt: doneAt})
		if err == nil && n > 0 {
			s.notifyFinished(bookCtx, rec.ID, rec.Name, rec.CreatedBy, true, "")
		}
		return true, err
	}

	// SEC-10: handler errors may carry driver/table names; store and notify only the public part, log the rest.
	code, detail := apierr.Public(runErr)
	if errors.Is(runErr, errHandlerTimeout) {
		code, detail = codeHandlerTimeout, handlerTimeoutDetail
	}
	s.logger().Error("job failed", "job_id", rec.ID.String(), "job", rec.Name, "attempt", rec.Attempt, "error", runErr)
	errObj, _ := json.Marshal(map[string]any{"code": code, "detail": detail}) //nolint:errcheck // a map of strings cannot fail to marshal
	if rec.Attempt < rec.MaxAttempts {
		nextAt := doneAt.Add(s.backoff(int(rec.Attempt)))
		err = dbq.RequeueJob(bookCtx, store.RequeueJobParams{ID: rec.ID, WorkerID: claim, Attempt: rec.Attempt, RunAt: nextAt, LastError: errObj, Now: doneAt})
		return true, err
	}
	n, err := dbq.MarkJobFailed(bookCtx, store.MarkJobFailedParams{ID: rec.ID, WorkerID: claim, Attempt: rec.Attempt, DoneAt: doneAt, LastError: errObj})
	if err == nil && n > 0 {
		metrics.JobsFailed.Inc()
		s.notifyFinished(bookCtx, rec.ID, rec.Name, rec.CreatedBy, false, detail)
	}
	return true, err
}

const (
	defaultUnregisteredFailAfter = 24 * time.Hour
	minUnregisteredFailAfter     = time.Hour
	// bounceLogEvery bounds the warning about work bounced because this build does not register it, per name.
	bounceLogEvery      = 10 * time.Minute
	codeUnregisteredJob = "unregistered_job"
	unregisteredDetail  = "No worker registers a handler for this job kind."
)

func (s *Service) unregisteredFailAfter() time.Duration {
	if s.UnregisteredFailAfter <= 0 {
		return defaultUnregisteredFailAfter
	}
	return s.UnregisteredFailAfter
}

// bounceJob puts back the job rec, claimed in tx, whose handler this build does not register, without using an
// attempt, together with up to 500 more due jobs of that name (BounceJobs): a replica that registers it (a newer build
// during a rolling update, a pod with the plugin) runs it. A job that has bounced for UnregisteredFailAfter is one no
// replica runs: it is failed (code unregistered_job), unless its plugin is still installed.
func (s *Service) bounceJob(ctx context.Context, tx pgx.Tx, rec store.ClaimDueJobRow, now time.Time) error {
	lastErr, _ := json.Marshal(map[string]any{"code": codeUnregisteredJob, "detail": unregisteredDetail}) //nolint:errcheck // a map of strings cannot fail to marshal
	rows, err := store.New(tx).BounceJobs(ctx, store.BounceJobsParams{
		ID: rec.ID, Name: rec.Name, Now: now, LastError: lastErr, FailAfterSeconds: s.unregisteredFailAfter().Seconds(),
	})
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	bounced := 0
	for _, r := range rows {
		if r.Status != StatusFailed {
			bounced++
			continue
		}
		s.logger().Warn("job failed: no worker registered its handler", "job_id", r.ID.String(), "job", rec.Name, "reason", codeUnregisteredJob)
		metrics.JobsFailed.Inc()
		s.notifyFinished(ctx, r.ID, rec.Name, r.CreatedBy, false, unregisteredDetail)
	}
	if bounced > 0 {
		s.logBounce(now, "job", rec.Name, func() {
			s.logger().Warn("queued jobs left for another replica: their handler is not registered by this build",
				"job", rec.Name, "count", bounced, "reason", codeUnregisteredJob)
		})
	}
	return nil
}

// deliverable reports whether this build delivers subscription name (a handler, or a batch handler).
func (s *Service) deliverable(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, batch := s.batchSubs[name]
	return batch || s.subsByName[name].Handle != nil
}

// bounceDelivery is bounceJob for a claimed delivery whose subscription this build does not register, with up to 500
// more due deliveries of it (BounceDeliveries); those that have bounced for UnregisteredFailAfter are dead-lettered
// (last_error unregistered_subscription), unless the subscription's plugin is still installed.
func (s *Service) bounceDelivery(ctx context.Context, tx pgx.Tx, eventID uuid.UUID, sub string, now time.Time) error {
	rows, err := store.New(tx).BounceDeliveries(ctx, store.BounceDeliveriesParams{
		EventID: eventID, Subscription: sub, Now: now, FailAfterSeconds: s.unregisteredFailAfter().Seconds(),
	})
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	bounced, failed := 0, 0
	for _, r := range rows {
		if r.Status == StatusFailed {
			failed++
		} else {
			bounced++
		}
	}
	if failed > 0 {
		s.logger().Warn("event deliveries failed: no dispatcher registered their subscription", "subscription", sub,
			"count", failed, "reason", "unregistered_subscription")
	}
	if bounced > 0 {
		s.logBounce(now, "subscription", sub, func() {
			s.logger().Warn("event deliveries left for another replica: their subscription is not registered by this build",
				"subscription", sub, "count", bounced, "reason", "unregistered_subscription")
		})
	}
	return nil
}

// logBounce calls warn at most once per bounceLogEvery for each kind and name.
func (s *Service) logBounce(now time.Time, kind, name string, warn func()) {
	key := kind + " " + name
	s.bounceMu.Lock()
	if s.bounceLog == nil {
		s.bounceLog = map[string]time.Time{}
	}
	last, seen := s.bounceLog[key]
	due := !seen || now.Sub(last) >= bounceLogEvery
	if due {
		s.bounceLog[key] = now
	}
	s.bounceMu.Unlock()
	if due {
		warn()
	}
}

const (
	defaultJobLease = 5 * time.Minute
	minJobLease     = 5 * time.Second
)

// leaseFor is the claim lease of a run of job name: the handler's Lease, else jobs.lease_duration, at least minJobLease.
func (s *Service) leaseFor(name string) time.Duration {
	s.mu.RLock()
	lease := s.handlers[name].Lease
	s.mu.RUnlock()
	if lease <= 0 {
		lease = s.LeaseDuration
	}
	if lease <= 0 {
		lease = defaultJobLease
	}
	return max(lease, minJobLease)
}

// leaseExpiredDetail is stored on, and notified for, a job whose last attempt ended with its worker gone.
const leaseExpiredDetail = "The worker stopped while running the job, and no attempts are left"

// reclaimLeasesThrottled reclaims expired running leases at most every reclaimEvery (not on every idle poll). Both
// processOne and RunReclaim call it: RunReclaim keeps reclaiming while every worker is busy in a long or stuck handler
// (B7-N08), processOne keeps it for callers that drive ProcessOnce without Run.
func (s *Service) reclaimLeasesThrottled(ctx context.Context, now time.Time) {
	if last := s.lastReclaim.Load(); now.UnixNano()-last >= int64(reclaimEvery) && s.lastReclaim.CompareAndSwap(last, now.UnixNano()) {
		if err := s.ReclaimLeases(ctx); err != nil && ctx.Err() == nil {
			s.logger().Warn("reclaim of expired job leases failed", "err", err)
		}
	}
}

// ReclaimLeases requeues the jobs whose worker is gone and fails those that used their last attempt, with the same
// metric, log and notification as a job whose handler returned an error. RunReclaim and ProcessOnce call it at most every
// reclaimEvery.
func (s *Service) ReclaimLeases(ctx context.Context) error {
	lastErr, _ := json.Marshal(map[string]any{"code": "lease_expired", "detail": leaseExpiredDetail}) //nolint:errcheck // a map of strings cannot fail to marshal
	rows, err := store.New(s.DB).ReclaimExpiredLeases(ctx, store.ReclaimExpiredLeasesParams{Now: s.now(), LastError: lastErr})
	if err != nil {
		return err
	}
	for _, r := range rows {
		s.logger().Warn("job lease expired: its worker is gone", "job_id", r.ID.String(), "job", r.Name, "attempt", r.Attempt, "status", r.Status)
		if r.Status == StatusFailed {
			metrics.JobsFailed.Inc()
			s.notifyFinished(ctx, r.ID, r.Name, r.CreatedBy, false, leaseExpiredDetail)
		}
	}
	return nil
}

const (
	defaultRedisRedispatchAfter = time.Minute
	defaultRedisClaimTimeout    = 5 * time.Second
)

// redisDispatchWindows returns the redispatch window of a published job and the (shorter) timeout of a publish claim.
func (s *Service) redisDispatchWindows() (redispatch, claim time.Duration) {
	redispatch, claim = s.RedisRedispatchAfter, s.RedisClaimTimeout
	if redispatch <= 0 {
		redispatch = defaultRedisRedispatchAfter
	}
	if claim <= 0 {
		claim = defaultRedisClaimTimeout
	}
	return redispatch, min(claim, redispatch)
}

// warnRedisDispatchConfig logs the Redis dispatch windows that redisDispatchWindows replaces: a value <= 0 (the default
// is used) and a claim timeout longer than the redispatch window (capped to it).
func (s *Service) warnRedisDispatchConfig() {
	if s.RedisRedispatchAfter <= 0 {
		s.logger().Warn("jobs.redis_redispatch_after must be positive; using the default", "value", s.RedisRedispatchAfter, "duration", defaultRedisRedispatchAfter)
	}
	if s.RedisClaimTimeout <= 0 {
		s.logger().Warn("jobs.redis_dispatch_claim_timeout must be positive; using the default", "value", s.RedisClaimTimeout, "duration", defaultRedisClaimTimeout)
	}
	if redispatch, claim := s.redisDispatchWindows(); s.RedisClaimTimeout > redispatch {
		s.logger().Warn("jobs.redis_dispatch_claim_timeout exceeds jobs.redis_redispatch_after; capped to it", "value", s.RedisClaimTimeout, "limit", claim)
	}
}

// DispatchRedisOnce publishes one due PostgreSQL job to Redis. The jobs row is the durable outbox: a stale publish
// timestamp is retried after Redis loss, while the PostgreSQL claim token prevents duplicate execution.
//
// The publish is claimed, then confirmed. A claim that is never confirmed (the dispatcher was killed between claim and
// publish) is taken over after RedisClaimTimeout; a confirmed publish is retried only after RedisRedispatchAfter, so a
// backlog on the stream is not published again and again. Either way a second stream entry is harmless: a worker runs
// a job only through ClaimDueJob (queued -> running under a row lock, fenced by worker and attempt), so the job runs at
// most once per claim and the extra entry is acknowledged without running anything.
func (s *Service) DispatchRedisOnce(ctx context.Context) (bool, error) {
	if s.Redis == nil {
		return false, nil
	}
	id, claimedAt, ok, err := s.claimRedisDispatch(ctx)
	if !ok || err != nil {
		return false, err
	}
	if err := s.Redis.PublishJob(ctx, id.String()); err != nil {
		resetCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, resetErr := store.New(s.DB).ResetJobRedisDispatch(resetCtx, store.ResetJobRedisDispatchParams{ID: id, AttemptAt: claimedAt})
		besteffort.Do(resetCtx, besteffort.OpHousekeeping, resetErr, "kind", "job_dispatch_reset", "job_id", id.String())
		// worked=false: the loop waits for the next poll instead of claiming and resetting the same job in a hot loop.
		// An outage is reported by the Redis metrics and alert; the workers keep running the job from PostgreSQL.
		if errors.Is(err, rediskit.ErrUnavailable) {
			return false, nil
		}
		return false, err
	}
	// Not cancelled with ctx: an entry on the stream whose confirmation is lost is only published again (harmless).
	confirmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_, confirmErr := store.New(s.DB).ConfirmJobRedisDispatch(confirmCtx, store.ConfirmJobRedisDispatchParams{
		ID: id, ClaimedAt: claimedAt, PublishedAt: s.now().UTC().Truncate(time.Microsecond),
	})
	besteffort.Do(confirmCtx, besteffort.OpHousekeeping, confirmErr, "kind", "job_dispatch_confirm", "job_id", id.String())
	if w := s.wake.Load(); w != nil {
		w.jobs.Broadcast()
	}
	return true, nil
}

// claimRedisDispatch takes the publish claim of one due job and returns its stamp. ok=false: nothing to publish.
// A row is claimable when its stamp is at or before now-redispatch; the claim stamp is back-dated by
// redispatch-claim, so an unconfirmed claim is claimable again claim after it was taken.
func (s *Service) claimRedisDispatch(ctx context.Context) (id uuid.UUID, claimedAt time.Time, ok bool, err error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	redispatch, claim := s.redisDispatchWindows()
	claimedAt = now.Add(claim - redispatch).Truncate(time.Microsecond)
	skipJobs, _ := s.skipLists()
	id, err = store.New(s.DB).ClaimJobForRedisDispatch(ctx, store.ClaimJobForRedisDispatchParams{
		Now: now, RetryBefore: now.Add(-redispatch), ClaimedAt: claimedAt, SkipNames: skipJobs,
	})
	if db.IsNoRows(err) {
		return uuid.Nil, claimedAt, false, nil
	}
	if err != nil {
		return uuid.Nil, claimedAt, false, err
	}
	return id, claimedAt, true, nil
}

// ProcessRedisOnce consumes at most one Redis stream entry. On Redis failure it falls back to PostgreSQL polling;
// Redis never becomes a dependency for job completion or recovery.
func (s *Service) ProcessRedisOnce(ctx context.Context, consumer string) (bool, error) {
	if s.Redis == nil {
		return s.ProcessOnce(ctx)
	}
	if !s.redisGroupReady.Load() {
		if err := s.Redis.EnsureJobGroup(ctx); err != nil {
			worked, dbErr := s.ProcessOnce(ctx)
			return worked, errors.Join(redisStepErr(err), dbErr)
		}
		s.redisGroupReady.Store(true)
	}
	s.mu.RLock()
	cursor := s.redisCursor[consumer]
	s.mu.RUnlock()
	if cursor == "" {
		cursor = "0-0"
	}
	message, nextCursor, err := s.Redis.ClaimPendingJob(ctx, consumer, cursor, 30*time.Second)
	if err != nil {
		// Redis can lose consumer groups independently of the stream (for example after restore).
		// Recreate the group on the next poll while PostgreSQL continues doing the work.
		s.redisGroupReady.Store(false)
	}
	s.mu.Lock()
	if s.redisCursor == nil {
		s.redisCursor = make(map[string]string)
	}
	s.redisCursor[consumer] = nextCursor
	s.mu.Unlock()
	if err == nil && message == nil {
		message, err = s.Redis.ReadJob(ctx, consumer)
		if err != nil {
			s.redisGroupReady.Store(false)
		}
	}
	if err != nil {
		worked, dbErr := s.ProcessOnce(ctx)
		return worked, errors.Join(redisStepErr(err), dbErr)
	}
	if message == nil {
		return false, nil
	}
	id, parseErr := uuid.Parse(message.JobID)
	if parseErr == nil {
		worked, err := s.ProcessJob(ctx, id)
		if err != nil {
			return false, err // leave it pending; a later delivery will retry after the database recovers
		}
		if !worked {
			s.releaseRedisDispatch(ctx, id)
		}
	}
	if err := s.Redis.AckJob(ctx, message.ID); err != nil {
		return true, redisStepErr(err)
	}
	return true, nil
}

// redisReleaseBackoff is how soon a job whose stream entry a worker could not claim may be published again.
const redisReleaseBackoff = time.Second

// releaseRedisDispatch makes a job whose stream entry this worker could not claim publishable again after
// redisReleaseBackoff. The entry is acknowledged either way; without the release a job still queued (gated or at its
// worker cap on this replica, or not yet due by this replica's clock) waited the whole redispatch window for its next
// publish. A job that ran, or is running elsewhere, is not queued and is left alone. Returns the rows released; an
// error is logged and counted as best effort.
func (s *Service) releaseRedisDispatch(ctx context.Context, id uuid.UUID) int64 {
	relCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	redispatch, _ := s.redisDispatchWindows()
	retryAt := s.now().UTC().Add(redisReleaseBackoff - redispatch).Truncate(time.Microsecond)
	n, err := store.New(s.DB).ReleaseJobRedisDispatch(relCtx, store.ReleaseJobRedisDispatchParams{ID: id, RetryAt: retryAt})
	besteffort.Do(relCtx, besteffort.OpHousekeeping, err, "kind", "job_dispatch_release", "job_id", id.String())
	return n
}

// redisStepErr drops an outage from the step error: the step fell back to PostgreSQL, and logging the outage on every
// poll of every worker would flood the log (webkit_redis_errors_total and WebkitRedisFailing report it). Other errors
// (an ACL without the stream commands) stay visible.
func redisStepErr(err error) error {
	if errors.Is(err, rediskit.ErrUnavailable) {
		return nil
	}
	return err
}

var reclaimEvery = 15 * time.Second

var minHeartbeatInterval = time.Second

// runHandler runs one job handler with panic recovery (a panicking job fails instead of crashing the server) and a
// heartbeat that extends the lease every lease/3 while the handler runs (S2). If the lease is lost (ExtendJobLease
// affects 0 rows because another worker reclaimed or cancelled the job), the handler's context is cancelled at once.
// The handler timeout (runBounded) cancels it too; the heartbeat keeps the lease until the handler returns. A renewal
// that fails (the database is unreachable) does not cancel the handler: if that lasts longer than the lease, another
// worker can take the job over while this run goes on, so handlers must be idempotent (module.JobHandler).
func (s *Service) runHandler(ctx context.Context, h module.JobHandler, claim string, job module.Job, lease time.Duration) (err error) {
	id := job.ID
	runCtx, cancelRun := context.WithCancel(context.WithValue(ctx, claimKey{}, jobClaim{id: id, token: claim}))
	defer cancelRun()
	hbCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(max(lease/3, minHeartbeatInterval))
		defer t.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-t.C:
				n, e := store.New(s.DB).ExtendJobLease(hbCtx, store.ExtendJobLeaseParams{
					ID: id, WorkerID: claim, Attempt: int32(job.Attempt), LeaseSeconds: lease.Seconds(),
				})
				if e != nil && hbCtx.Err() == nil {
					s.logger().Warn("job lease heartbeat failed", "job_id", id.String(), "err", e)
					continue
				}
				if e == nil && n == 0 {
					s.logger().Warn("job lease lost; cancelling handler", "job_id", id.String(), "job", job.Name, "attempt", job.Attempt)
					cancelRun()
					return
				}
			}
		}
	}()
	defer func() {
		stop()
		<-done
		if p := recover(); p != nil {
			s.logger().Error("job panicked", "job_id", id.String(), "job", job.Name, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			err = fmt.Errorf("job panicked: %v", p)
		}
	}()
	s.mu.RLock()
	mod := s.jobModules[job.Name]
	s.mu.RUnlock()
	return s.runBounded(runCtx, h.Timeout, mod, "job", func(ctx context.Context) error { return h.Handle(ctx, job) },
		"job_id", id.String(), "job", job.Name, "attempt", job.Attempt)
}

const (
	codeHandlerTimeout   = "handler_timeout"
	handlerTimeoutDetail = "The handler exceeded its time limit"
)

var errHandlerTimeout = errors.New("jobs: handler timeout")

// runBounded runs fn with the handler timeout: own, or HandlerTimeout when own is 0; none when the result is <= 0.
// A run that outlives it is logged and counted; if it then fails, its error matches errHandlerTimeout. A run that
// finishes its work anyway stays a success, so the side effect is not repeated.
func (s *Service) runBounded(ctx context.Context, own time.Duration, mod, kind string, fn func(context.Context) error, attrs ...any) error {
	limit := own
	if limit == 0 {
		limit = s.HandlerTimeout
	}
	if limit <= 0 {
		return fn(ctx)
	}
	tctx, cancel := context.WithTimeoutCause(ctx, limit, errHandlerTimeout)
	defer cancel()
	err := fn(tctx)
	if !errors.Is(context.Cause(tctx), errHandlerTimeout) { // in time, or cancelled first by shutdown or a lost claim
		return err
	}
	metrics.HandlerTimeouts.WithLabelValues(mod, kind).Inc()
	s.logger().Warn("handler exceeded its timeout", append([]any{"module", mod, "kind", kind, "limit", limit.String()}, attrs...)...)
	if err != nil {
		return fmt.Errorf("%w after %s: %w", errHandlerTimeout, limit, err)
	}
	return nil
}

func (s *Service) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) notifyFinished(ctx context.Context, jobID uuid.UUID, kind string, userID *uuid.UUID, ok bool, errMsg string) {
	if s.Notify == nil || userID == nil || *userID == uuid.Nil {
		return
	}
	status := "succeeded"
	title := module.I18n{"vi": "Tác vụ hoàn tất: " + kind, "en": "Job finished: " + kind}
	body := module.I18n{"vi": "Tác vụ nền đã hoàn thành thành công.", "en": "Background job succeeded."}
	if !ok {
		status = "failed"
		title = module.I18n{"vi": "Tác vụ thất bại: " + kind, "en": "Job failed: " + kind}
		if errMsg == "" {
			body = module.I18n{"vi": "Tác vụ nền thất bại; xem chi tiết trong nhật ký hệ thống.", "en": "Background job failed; see the system log for details."}
		} else {
			body = module.I18n{"vi": errMsg, "en": errMsg}
		}
	}
	besteffort.Do(ctx, besteffort.OpNotifySend, s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		return s.Notify.Send(ctx, tx, module.Notification{
			UserID: *userID,
			Type:   "core.job_finished",
			Title:  title,
			Body:   body,
			Link:   "/jobs/" + jobID.String(),
			Data:   map[string]any{"job_id": jobID.String(), "kind": kind, "status": status},
		})
	}), "job_id", jobID.String())
}

// DispatchEventsOnce claims and delivers at most one pending outbox event subscription (JOB-02).
func (s *Service) DispatchEventsOnce(ctx context.Context) (bool, error) {
	now := s.now()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, skipSubs := s.skipLists()
	unlock := func() {}
	if s.EventConcurrency > 1 {
		s.lanes.claim.Lock()
		unlock = sync.OnceFunc(s.lanes.claim.Unlock)
		defer unlock()
		skipSubs = append(skipSubs, s.busySubscriptions()...)
	}
	row, err := store.New(tx).ClaimDueDelivery(ctx, store.ClaimDueDeliveryParams{Now: now, SkipSubscriptions: skipSubs})
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !s.deliverable(row.Subscription) {
		return true, s.bounceDelivery(ctx, tx, row.EventID, row.Subscription, now)
	}
	ev := module.Event{ID: row.EventID, Type: row.Type, Source: row.Source, OccurredAt: row.OccurredAt, Data: row.Data}
	subName, maxAttempts := row.Subscription, row.MaxAttempts
	attempt := row.Attempt + 1
	if err := store.New(tx).StartDelivery(ctx, store.StartDeliveryParams{EventID: ev.ID, Subscription: subName, Attempt: attempt, Now: now}); err != nil {
		return false, err
	}
	if s.EventConcurrency > 1 {
		defer s.occupy(subName)() // until the outcome is recorded
		unlock()
	}
	s.mu.RLock()
	bs, isBatch := s.batchSubs[subName]
	s.mu.RUnlock()
	if isBatch {
		return s.dispatchBatch(ctx, tx, subName, bs, claimed{ev: ev, attempt: attempt, max: maxAttempts}, now)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}

	s.mu.RLock()
	sub, ok := s.subsByName[subName]
	mod := s.subModules[subName]
	s.mu.RUnlock()

	held := s.holdDeliveries(ctx, subName, []uuid.UUID{ev.ID}, now)
	var handleErr error
	if !ok || sub.Handle == nil {
		handleErr = fmt.Errorf("unknown subscription %q", subName)
	} else {
		handleErr = s.runBounded(ctx, sub.Timeout, mod, "event", func(ctx context.Context) error { return safeHandle(ctx, sub.Handle, ev) },
			"event_id", ev.ID.String(), "subscription", subName, "attempt", attempt)
	}
	now = held() // the claim as last renewed

	// Bookkeeping must survive shutdown so a completed delivery is not left 'running' for 10m and redelivered.
	bookCtx, bookCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer bookCancel()
	dbq := store.New(s.DB)
	doneAt := s.now()
	if handleErr == nil {
		n, err := dbq.MarkDeliveryDelivered(bookCtx, store.MarkDeliveryDeliveredParams{EventID: ev.ID, Subscription: subName, DeliveredAt: doneAt, StartedAt: now})
		return true, s.deliveryBooked(subName, 1, n, err)
	}
	code := deliveryCode(handleErr)
	s.logger().Error("event delivery failed", "event_id", ev.ID.String(), "subscription", subName, "attempt", attempt, "error", handleErr)
	if attempt < maxAttempts {
		n, err := dbq.RetryDelivery(bookCtx, store.RetryDeliveryParams{
			EventID: ev.ID, Subscription: subName, NextAttemptAt: doneAt.Add(s.backoff(int(attempt))), LastError: code, StartedAt: now,
		})
		return true, s.deliveryBooked(subName, 1, n, err)
	}
	n, err := dbq.MarkDeliveryFailed(bookCtx, store.MarkDeliveryFailedParams{EventID: ev.ID, Subscription: subName, LastError: code, StartedAt: now})
	return true, s.deliveryBooked(subName, 1, n, err)
}

// deliveryCode is the last_error stored on a failed delivery.
func deliveryCode(err error) string {
	if errors.Is(err, errHandlerTimeout) {
		return codeHandlerTimeout
	}
	code, _ := apierr.Public(err)
	return code
}

// deliveryBooked logs outcomes that were not recorded because the delivery was reclaimed while its handler ran.
func (s *Service) deliveryBooked(sub string, want int, n int64, err error) error {
	if err == nil && n < int64(want) {
		s.logger().Warn("event delivery outlived its lease; its outcome is left to the later claim", "subscription", sub, "events", int64(want)-n)
	}
	return err
}

// safeHandle runs a subscriber, turning a panic into an error: the delivery is then retried with backoff (or
// dead-lettered) instead of staying 'running' forever.
func safeHandle(ctx context.Context, h func(context.Context, module.Event) error, ev module.Event) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("subscriber panic: %v", p)
		}
	}()
	return h(ctx, ev)
}

// ReclaimStuckDeliveries resets deliveries 'running' for longer than DeliveryLease (default 10m): retried now
// when attempts remain, failed otherwise. DispatchEventsOnce calls it at most every reclaimEvery.
func (s *Service) ReclaimStuckDeliveries(ctx context.Context) (int64, error) {
	now := s.now()
	return store.New(s.DB).ReclaimStuckDeliveries(ctx, store.ReclaimStuckDeliveriesParams{Now: now, Cutoff: now.Add(-s.deliveryLease())})
}

func (s *Service) deliveryLease() time.Duration {
	if s.DeliveryLease <= 0 {
		return 10 * time.Minute
	}
	return s.DeliveryLease
}

// SyncSchedules ensures all registered cron jobs exist in core.job_schedules.
func (s *Service) SyncSchedules(ctx context.Context) error {
	now := s.now()
	s.mu.RLock()
	entries := make(map[string]struct {
		expr string
		cron *CronExpr
	}, len(s.schedules))
	for name, c := range s.schedules {
		entries[name] = struct {
			expr string
			cron *CronExpr
		}{expr: s.handlers[name].Schedule, cron: c}
	}
	s.mu.RUnlock()

	for name, e := range entries {
		nextRun := e.cron.Next(now)
		err := store.New(s.DB).UpsertSchedule(ctx, store.UpsertScheduleParams{Name: name, CronExpr: e.expr, NextRunAt: nextRun, UpdatedAt: now})
		if err != nil {
			return err
		}
	}
	return nil
}

// unknownScheduleLogEvery bounds the log line about a schedule row whose job this build does not register.
const unknownScheduleLogEvery = 10 * time.Minute

// TickSchedules enqueues any due cron schedules safely across replicas via SKIP LOCKED. A row whose job this build
// does not register (a newer build's job after a rollback) is neither run nor deleted nor allowed to block the other
// rows: it is left as it is, so the newer build finds it again, and logged at most once per unknownScheduleLogEvery.
func (s *Service) TickSchedules(ctx context.Context) (int, error) {
	now := s.now()
	count := 0
	s.mu.RLock()
	names := make([]string, 0, len(s.schedules))
	for name := range s.schedules {
		names = append(names, name)
	}
	s.mu.RUnlock()
	s.logUnknownSchedules(ctx, now, names)
	for {
		enqueued := false
		err := s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			q := store.New(tx)
			due, err := q.ClaimDueSchedule(ctx, store.ClaimDueScheduleParams{Now: now, Names: names})
			if db.IsNoRows(err) {
				return nil
			}
			if err != nil {
				return err
			}
			name, nextRun := due.Name, due.NextRunAt
			s.mu.RLock()
			cron := s.schedules[name]
			s.mu.RUnlock()
			if cron == nil {
				return nil
			}
			if s.cronGated(name) { // plugin not enabled: this slot is skipped, not queued (plugin gate, P1)
				enqueued = true
				return q.AdvanceSchedule(ctx, store.AdvanceScheduleParams{Name: name, Now: now, NextRunAt: cron.Next(now)})
			}
			slotKey := fmt.Sprintf("cron:%s:%d", name, nextRun.UTC().Unix())
			if _, err := s.EnqueueID(ctx, tx, module.EnqueueRequest{Name: name, RunAt: now, Key: slotKey}); err != nil {
				return err
			}
			after := cron.Next(now)
			if err := q.AdvanceSchedule(ctx, store.AdvanceScheduleParams{Name: name, Now: now, NextRunAt: after}); err != nil {
				return err
			}
			enqueued = true
			return nil
		})
		if err != nil {
			return count, err
		}
		if !enqueued {
			break
		}
		count++
	}
	return count, nil
}

// scheduleTickOffset is how long after a minute boundary the cron loop ticks: cron slots are whole minutes, and the
// offset absorbs timer wake-up jitter and small clock differences between replicas (a replica whose clock is behind
// by more than this finds the slot already claimed by another, or at its next tick).
const scheduleTickOffset = 250 * time.Millisecond

// scheduleRetryAfter is how soon a failed tick is retried instead of waiting for the next minute.
const scheduleRetryAfter = 5 * time.Second

// nextScheduleTick returns how long to wait from now until the next tick: the next minute boundary plus
// scheduleTickOffset, or at most scheduleRetryAfter after a failed tick. The wait never exceeds one minute, so a slot
// a tick missed (clock jump, suspended process, failed tick) is caught by the next one: ClaimDueSchedule takes every
// row due at or before now.
func nextScheduleTick(now time.Time, failed bool) time.Duration {
	next := now.Truncate(time.Minute).Add(scheduleTickOffset)
	if !next.After(now) {
		next = next.Add(time.Minute)
	}
	wait := next.Sub(now)
	if failed {
		wait = min(wait, scheduleRetryAfter)
	}
	return wait
}

// runSchedules is the cron loop: one TickSchedules at start (catch-up after downtime) and then one just after every
// minute boundary, so a slot is queued scheduleTickOffset after it is due on every replica, whatever the process start
// time. One tick per minute per replica (the loop used to tick every 15 s); concurrent replicas still claim each
// schedule row once (SKIP LOCKED) and the slot key dedupes the job. after is time.After (tests pass a fake).
func (s *Service) runSchedules(ctx context.Context, after func(time.Duration) <-chan time.Time) {
	for ctx.Err() == nil {
		_, err := s.TickSchedules(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger().Error("tick schedules failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-after(nextScheduleTick(s.now(), err != nil)):
		}
	}
}

// logUnknownSchedules warns about due schedule rows outside names. It never fails the tick: it is diagnostics only.
func (s *Service) logUnknownSchedules(ctx context.Context, now time.Time, names []string) {
	unknown, err := store.New(s.DB).ListUnregisteredDueSchedules(ctx, store.ListUnregisteredDueSchedulesParams{Now: now, Names: names})
	if err != nil {
		if ctx.Err() == nil {
			s.logger().Warn("list unregistered schedules failed", "err", err)
		}
		return
	}
	s.unknownSchedMu.Lock()
	defer s.unknownSchedMu.Unlock()
	if s.unknownSchedLog == nil {
		s.unknownSchedLog = map[string]time.Time{}
	}
	seen := make(map[string]bool, len(unknown))
	for _, name := range unknown {
		seen[name] = true
		if last, ok := s.unknownSchedLog[name]; ok && now.Sub(last) < unknownScheduleLogEvery {
			continue
		}
		s.unknownSchedLog[name] = now
		s.logger().Warn("schedule skipped: job is not registered by this build", "job", name, "reason", "unregistered_job")
	}
	for name := range s.unknownSchedLog { // a row that is gone or registered again logs afresh if it returns
		if !seen[name] {
			delete(s.unknownSchedLog, name)
		}
	}
}

// cronGated reports whether the scheduled job belongs to a plugin that is not enabled (obligation jobs still run).
func (s *Service) cronGated(name string) bool {
	if s.Plugins == nil {
		return false
	}
	s.mu.RLock()
	mod, h := s.jobModules[name], s.handlers[name]
	s.mu.RUnlock()
	return s.Plugins.IsPlugin(mod) && !h.Obligation && !s.Plugins.Active(mod)
}

var retentionBatchSize = 5000

// RunRetention deletes finished jobs >30d, delivered outbox events >30d, expired sessions and idempotency keys >24h
// (spec 7.4), and (Q1) login events >90d, stale auth_throttle rows and one-time tokens >24h past expiry in bounded
// batches. Every step runs even if an earlier one fails; any errors are logged and returned aggregated.
func (s *Service) RunRetention(ctx context.Context) (int64, error) {
	now := s.now()
	cutoff30d := now.AddDate(0, 0, -30)
	cutoff24h := now.Add(-24 * time.Hour)
	batch := int32(retentionBatchSize)
	if batch <= 0 {
		batch = 5000
	}
	q := store.New(s.DB)

	type step struct {
		table string
		del   func() (int64, error)
	}
	steps := []step{
		{"core.jobs", func() (int64, error) {
			return q.DeleteFinishedJobs(ctx, store.DeleteFinishedJobsParams{Cutoff: cutoff30d, MaxRows: batch})
		}},
		{"core.outbox_events", func() (int64, error) {
			return q.DeleteDeliveredEvents(ctx, store.DeleteDeliveredEventsParams{Cutoff: cutoff30d, MaxRows: batch})
		}},
		{"core.sessions", func() (int64, error) {
			return q.DeleteExpiredSessions(ctx, store.DeleteExpiredSessionsParams{Cutoff: cutoff24h, MaxRows: batch})
		}},
		{"core.idempotency_keys", func() (int64, error) {
			return q.DeleteExpiredIdempotencyKeys(ctx, store.DeleteExpiredIdempotencyKeysParams{Cutoff: cutoff24h, MaxRows: batch})
		}},
		{"core.login_events", func() (int64, error) {
			return q.DeleteOldLoginEvents(ctx, store.DeleteOldLoginEventsParams{Cutoff: now.AddDate(0, 0, -LoginEventsRetentionDays), MaxRows: batch})
		}},
		{"core.auth_throttle", func() (int64, error) {
			return q.DeleteStaleAuthThrottle(ctx, store.DeleteStaleAuthThrottleParams{Cutoff: now.Add(-48 * time.Hour), Now: now, MaxRows: batch})
		}},
		{"core.password_resets", func() (int64, error) {
			return q.DeleteExpiredPasswordResets(ctx, store.DeleteExpiredPasswordResetsParams{Cutoff: cutoff24h, MaxRows: batch})
		}},
		{"core.email_changes", func() (int64, error) {
			return q.DeleteExpiredEmailChanges(ctx, store.DeleteExpiredEmailChangesParams{Cutoff: cutoff24h, MaxRows: batch})
		}},
		{"core.invitations", func() (int64, error) {
			return q.DeleteExpiredInvitations(ctx, store.DeleteExpiredInvitationsParams{Cutoff: cutoff24h, MaxRows: batch})
		}},
	}

	var total int64
	var errs []error
	for _, st := range steps {
		for {
			n, err := st.del()
			total += n
			if err != nil {
				s.logger().Error("retention cleanup failed", "table", st.table, "err", err)
				errs = append(errs, fmt.Errorf("retention %s: %w", st.table, err))
				break
			}
			if n < int64(batch) || ctx.Err() != nil {
				break
			}
		}
	}
	return total, errors.Join(errs...)
}

// LoginEventsRetentionDays is how long core.login_events (IP, user agent of each login) is kept: the UI shows 30 days
// (spec "Lịch sử đăng nhập 30 ngày"), 90 leaves room for an investigation; session.login audit events stay for
// audit.retention_months (Q1, docs/DECISIONS.md).
const LoginEventsRetentionDays = 90

// CleanupRateLimits deletes the expired windows of core.rate_limits (jobs.rate_limits_cleanup, every 5 minutes).
func (s *Service) CleanupRateLimits(ctx context.Context) (int64, error) {
	return ratelimit.NewPGLimiter(s.DB).Cleanup(ctx, s.now())
}

// Module is the core jobs & events component.
type Module struct {
	module.Base
	svc *Service
}

func New() *Module {
	return &Module{svc: &Service{
		WorkerID:      "worker-" + uuid.NewString()[:8],
		PollInterval:  500 * time.Millisecond,
		LeaseDuration: defaultJobLease,
		BaseBackoff:   2 * time.Second,
		MaxBackoff:    10 * time.Minute,
		handlers:      map[string]module.JobHandler{},
		jobModules:    map[string]string{},
		schedules:     map[string]*CronExpr{},
		subsByEvent:   map[string][]module.Subscription{},
		subsByName:    map[string]module.Subscription{},
	}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "jobs" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

// AuditActions declares the audit actions of the bulk job endpoints (:batchCancel, :batchRetry).
func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("job.cancelled", "Huỷ tác vụ nền", "Job cancelled"),
		module.Action("job.retried", "Chạy lại tác vụ nền", "Job retried"),
	}
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{
			Name:     "jobs.retention",
			Schedule: "0 3 * * *",
			Handle: func(ctx context.Context, _ module.Job) error {
				_, err := m.svc.RunRetention(ctx)
				return err
			},
		},
		{
			// Q2: core.rate_limits grows by one row per (scope, key) ever limited (PG store, bulk-read counter);
			// expired windows are deleted every 5 minutes in short batches (ratelimit.PGLimiter.Cleanup).
			Name:     "jobs.rate_limits_cleanup",
			Schedule: "*/5 * * * *",
			Handle: func(ctx context.Context, _ module.Job) error {
				_, err := m.svc.CleanupRateLimits(ctx)
				return err
			},
		},
	}
}

// SetPluginGate implements plugingate.Aware: gate and isolate plugin jobs and subscriptions.
func (m *Module) SetPluginGate(g plugingate.Gate) {
	if j, ok := g.(plugingate.Jobs); ok {
		m.svc.Plugins = j
	}
}

func (m *Module) Provide(d *module.Deps) error {
	d.Jobs = m.svc
	d.Events = m.svc
	return nil
}

func (s *Service) SetRedis(c *rediskit.Client) {
	s.Redis = c
	s.redisGroupReady.Store(false)
}

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.handlers = map[string]module.JobHandler{}
	m.svc.jobModules = map[string]string{}
	m.svc.schedules = map[string]*CronExpr{}
	m.svc.subsByEvent = map[string][]module.Subscription{}
	m.svc.subsByName = map[string]module.Subscription{}
	m.svc.subModules = map[string]string{}
	if m.svc.batchSubs == nil {
		m.svc.batchSubs = map[string]batchSub{}
	}

	for _, mod := range r.Modules {
		for _, j := range mod.Jobs() {
			if j.Handle == nil { // no replica could ever run its jobs
				return fmt.Errorf("module %s: job %s has no Handle", mod.Name(), j.Name)
			}
			if m.svc.Plugins != nil {
				j = m.svc.Plugins.WrapJob(mod.Name(), j)
			}
			m.svc.handlers[j.Name] = j
			m.svc.jobModules[j.Name] = mod.Name()
			if j.Schedule != "" {
				c, err := ParseCron(j.Schedule)
				if err != nil {
					return fmt.Errorf("job %s: %w", j.Name, err)
				}
				m.svc.schedules[j.Name] = c
			}
		}
		for _, sub := range mod.Events() {
			if sub.Handle == nil {
				return fmt.Errorf("module %s: subscription %s has no Handle", mod.Name(), sub.Name)
			}
			if m.svc.Plugins != nil {
				sub = m.svc.Plugins.WrapSubscription(mod.Name(), sub)
			}
			m.svc.subsByEvent[sub.Event] = append(m.svc.subsByEvent[sub.Event], sub)
			m.svc.subsByName[sub.Name] = sub
			m.svc.subModules[sub.Name] = mod.Name()
		}
	}
	return nil
}

func (m *Module) Init(ctx context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Authz = d.Authz
	m.svc.Audit = d.Audit
	m.svc.Notify = d.Notify
	m.svc.Clock = d.Clock
	m.svc.Log = d.Log
	if root := config.RootOf(d.Config); root != nil { // root key jobs.concurrency (not modules.jobs.*)
		m.svc.Concurrency = root.Int("jobs.concurrency", 4)
		m.svc.HandlerTimeout = root.Duration("jobs.handler_timeout", 0)
		m.svc.LeaseDuration = root.Duration("jobs.lease_duration", defaultJobLease)
		m.svc.EventConcurrency = root.Int("events.concurrency", 1)
		m.svc.ListenURL = root.DB.ListenURL
		m.svc.RedisRedispatchAfter = root.Duration("jobs.redis_redispatch_after", defaultRedisRedispatchAfter)
		m.svc.RedisClaimTimeout = root.Duration("jobs.redis_dispatch_claim_timeout", defaultRedisClaimTimeout)
		m.svc.UnregisteredFailAfter = root.Duration("jobs.unregistered_fail_after", defaultUnregisteredFailAfter)
		if m.svc.UnregisteredFailAfter < minUnregisteredFailAfter {
			m.svc.logger().Warn("jobs.unregistered_fail_after is below its minimum; raised to it", "value", m.svc.UnregisteredFailAfter, "limit", minUnregisteredFailAfter)
			m.svc.UnregisteredFailAfter = minUnregisteredFailAfter
		}
		m.svc.warnRedisDispatchConfig()
	}
	if d.DB != nil {
		if err := m.svc.SyncSchedules(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Run implements module.Runner: a pool of job workers (jobs.concurrency), events.concurrency event dispatchers, the
// delivery reclaim loop and the cron loop.
// Idle loops back off exponentially (poll interval up to IdleMax) so an empty queue costs few queries. Run returns after
// every loop has stopped (W5: the caller closes the DB pool only after that).
func (m *Module) Run(ctx context.Context) error {
	if m.svc.DB == nil {
		<-ctx.Done()
		return nil
	}
	poll := m.svc.PollInterval
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}
	idleMax := m.svc.IdleMax
	if idleMax <= 0 {
		idleMax = 5 * time.Second
	}
	idleMax = max(idleMax, poll)
	n := m.svc.Concurrency
	if n <= 0 {
		n = 4
	}
	var wg sync.WaitGroup
	var w *waker
	if !m.svc.NoListen { // P4b: NOTIFY wakes idle loops at once; polling stays as the fallback (wake.go)
		w = newWaker()
		m.svc.wake.Store(w)
		wg.Add(1)
		go func() { defer wg.Done(); m.svc.listen(ctx, w) }()
	}
	loop := func(name, channel string, step func(context.Context) (bool, error)) {
		defer wg.Done()
		wait := poll
		for ctx.Err() == nil {
			var woken <-chan struct{} // taken before the step so a NOTIFY during the step is not lost
			if w != nil {
				woken = w.jobs.C()
				if channel == chanEvents {
					woken = w.events.C()
				}
			}
			worked, err := m.svc.safeStep(ctx, step)
			if err != nil && ctx.Err() == nil {
				m.svc.logger().Error(name+" failed", "err", err)
			}
			if worked {
				wait = poll
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-woken:
				wait = poll
				continue
			case <-time.After(m.svc.idleWait(ctx, w, channel, wait, poll)):
			}
			wait = min(wait*2, idleMax)
		}
	}
	if m.svc.Redis == nil {
		for i := 0; i < n; i++ {
			wg.Add(1)
			go loop("job process", chanJobs, m.svc.ProcessOnce)
		}
	} else {
		wg.Add(1)
		go loop("job Redis dispatcher", chanJobs, m.svc.DispatchRedisOnce)
		for i := 0; i < n; i++ {
			consumer := m.svc.WorkerID + "-" + strconv.Itoa(i)
			wg.Add(1)
			go loop("job Redis worker", chanJobs, func(ctx context.Context) (bool, error) {
				return m.svc.ProcessRedisOnce(ctx, consumer)
			})
		}
	}
	for range max(m.svc.EventConcurrency, 1) {
		wg.Add(1)
		go loop("event dispatch", chanEvents, m.svc.DispatchEventsOnce)
	}
	wg.Add(1)
	go func() { defer wg.Done(); m.svc.RunReclaim(ctx) }()
	wg.Add(1)
	go func() { defer wg.Done(); m.svc.runSchedules(ctx, time.After) }()
	wg.Wait()
	return nil
}

// safeStep keeps a panic in one loop iteration (outside handlers) from killing the process.
func (s *Service) safeStep(ctx context.Context, step func(context.Context) (bool, error)) (worked bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("worker panic: %v", p)
		}
	}()
	return step(ctx)
}

func (m *Module) Routes(r module.Router) {
	r.GET("/jobs", m.handleList, module.Require("system:manage"))
	r.GET("/jobs/{job_id}", m.handleGet, module.Authenticated())
	r.POST("/jobs/{job_id}:cancel", m.handleCancel, module.Authenticated())
	r.POST("/jobs/{job_id}:retry", m.handleRetry, module.Require("system:manage"))
	r.Batch("/jobs:batchCancel", m.handleBatchCancel, module.Authenticated())
	r.Batch("/jobs:batchRetry", m.handleBatchRetry, module.Require("system:manage"))
}

// UnmarshalJSON reads what MarshalJSON writes (tests and clients of the Go types).
func (j *JobRecord) UnmarshalJSON(b []byte) error {
	type plain JobRecord
	aux := struct {
		*plain
		Progress json.RawMessage `json:"progress"`
		Error    json.RawMessage `json:"error"`
	}{plain: (*plain)(j)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	var p struct {
		Processed int `json:"processed"`
	}
	if json.Unmarshal(aux.Progress, &p) == nil {
		j.Progress = p.Processed
	}
	var e struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if len(aux.Error) > 0 && json.Unmarshal(aux.Error, &e) == nil {
		j.Error, _ = json.Marshal(e) //nolint:errcheck // a struct of two strings cannot fail to marshal
	}
	return nil
}
