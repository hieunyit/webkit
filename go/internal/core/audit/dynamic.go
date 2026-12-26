package audit

// Hand-written SQL kept out of the sqlc store on purpose: DDL (partition create/detach/drop) cannot be expressed as
// sqlc queries, the pg_inherits catalog read is not in the schema sqlc sees, and the audit list filter/keyset query is
// assembled from optional predicates at runtime.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// EnsurePartition creates a monthly partition core.audit_events_YYYY_MM if absent, using the app pool.
// Production apps lack DDL (SEC-14): prefer EnsurePartitions with the migrate-role pool.
func (s *Service) EnsurePartition(ctx context.Context, t time.Time) error {
	return ensurePartition(ctx, s.DB, t)
}

func ensurePartition(ctx context.Context, db execer, t time.Time) error {
	start := time.Date(t.UTC().Year(), t.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	name := fmt.Sprintf("audit_events_%04d_%02d", start.Year(), int(start.Month()))
	sql := fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS core.%s PARTITION OF core.audit_events FOR VALUES FROM (%s) TO (%s)
		 WITH (autovacuum_vacuum_insert_scale_factor = 0.02, autovacuum_vacuum_insert_threshold = 10000)`,
		name, quoteLit(start.Format(time.RFC3339)), quoteLit(end.Format(time.RFC3339)),
	)
	if err := ddl(ctx, db, sql); err != nil {
		return err
	}
	// Defence in depth (SEC-14): default privileges must not give the app role UPDATE/DELETE on a partition.
	_, err := db.Exec(ctx, fmt.Sprintf(`DO $$ BEGIN
		IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='webkit_app') THEN REVOKE UPDATE, DELETE, TRUNCATE ON core.%s FROM webkit_app; GRANT INSERT, SELECT ON core.%s TO webkit_app; END IF;
		IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='webkit_privacy') THEN REVOKE ALL ON core.%s FROM webkit_privacy; GRANT SELECT ON core.%s TO webkit_privacy; END IF;
	END $$`, name, name, name, name))
	return err
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Begin(ctx context.Context) (pgx.Tx, error)
}

// DDLLockTimeout bounds how long partition DDL waits for its lock on core.audit_events; DDLAttempts is how many
// times it tries (Q1). CREATE TABLE ... PARTITION OF and DETACH PARTITION take an ACCESS EXCLUSIVE lock on the
// parent: queued behind a long count/export page, they would block every audit write and read queued behind them.
// With a short lock_timeout the DDL gives up instead, and retries after a pause (worst case ~1 min, inside the
// CronJob's activeDeadlineSeconds of 300). Once granted, DETACH holds the lock while it checks that no audit_pii row
// references the partition (~1.6 s for a 450k-event month, docs/PERF.md "Q — DBA"): run the CronJob off-peak.
var (
	DDLLockTimeout = 2 * time.Second
	DDLAttempts    = 5
	ddlRetryPause  = 5 * time.Second
)

// ddl runs DDL statements in one transaction with SET LOCAL lock_timeout, retrying on lock_not_available.
func ddl(ctx context.Context, db execer, stmts ...string) error {
	for attempt := 1; ; attempt++ {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL lock_timeout = '%dms'", DDLLockTimeout.Milliseconds())); err != nil {
				return err
			}
			for _, sql := range stmts {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			return nil
		})
		var pgErr *pgconn.PgError
		if err == nil || !errors.As(err, &pgErr) || pgErr.Code != "55P03" || attempt >= DDLAttempts {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(ddlRetryPause * time.Duration(attempt)):
		}
	}
}

// PartitionsAhead is how many future months are pre-created (spec 7.3: 3 months ahead).
const PartitionsAhead = 3

// EnsurePartitions creates the current month and the next PartitionsAhead months. db must be a pool whose role has DDL.
func (s *Service) EnsurePartitions(ctx context.Context, db *pgxpool.Pool) error {
	if db == nil {
		db = s.DB
	}
	now := s.now()
	for i := 0; i <= PartitionsAhead; i++ {
		if err := ensurePartition(ctx, db, now.AddDate(0, i, 0)); err != nil {
			return err
		}
	}
	return nil
}

// piiDeleteSlice is the time window one audit_pii delete covers. audit_pii is not partitioned and has only a BRIN index
// on occurred_at: a slice reads just its own block ranges, while "LIMIT n" batches would re-read the dead rows of every
// batch before them.
const piiDeleteSlice = time.Hour

// deletePIIRange deletes core.audit_pii rows in [from, to) slice by slice, each in its own short transaction. An
// interrupted run continues on the next one (the rows already gone match nothing).
func deletePIIRange(ctx context.Context, db *pgxpool.Pool, from, to time.Time) (int64, error) {
	q := store.New(db)
	var total int64
	for at := from; at.Before(to); at = at.Add(piiDeleteSlice) {
		end := at.Add(piiDeleteSlice)
		if end.After(to) {
			end = to
		}
		n, err := q.DeletePIIRange(ctx, store.DeletePIIRangeParams{FromTs: at, ToTs: end})
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// detachPartition detaches core.<name> (and drops it, when drop is set) in ONE transaction: an interrupted run leaves
// either the attached partition or the finished result, so the next run continues from a known state.
//
// DETACH ... CONCURRENTLY is not possible here: Postgres refuses it while a DEFAULT partition exists, and
// audit_events_default is kept on purpose (docs/DECISIONS.md 2026-12-21). The plain form holds ACCESS EXCLUSIVE on
// core.audit_events while it checks that no audit_pii row references the partition, so that check must be short: VACUUM
// (ANALYZE) runs first, outside the lock. It removes the index entries of the rows just deleted, sets the visibility
// map and refreshes the statistics, which turns the check from a hash join over both heaps into index-only scans
// (2.1M events: 5.0 s -> 0.5 s, docs/PERF.md). VACUUM is an optimisation: a role that may not run it still detaches.
func detachPartition(ctx context.Context, pool *pgxpool.Pool, name string, drop bool) error {
	for _, t := range []string{"audit_pii", name} {
		if _, err := pool.Exec(ctx, `VACUUM (ANALYZE) core.`+t); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("audit retention: vacuum before detach failed; the detach may hold its lock longer", "table", t, "err", err)
		}
	}
	stmts := []string{fmt.Sprintf(`ALTER TABLE core.audit_events DETACH PARTITION core.%s`, name)}
	if drop {
		stmts = append(stmts, fmt.Sprintf(`DROP TABLE core.%s`, name))
	}
	return ddl(ctx, pool, stmts...)
}

// RunRetention detaches monthly partitions older than retentionMonths so they can be archived (spec 7.3, 7.4).
// It needs DDL, so db must be the migrate-role pool (never the app pool). With drop=true the detached table
// is dropped (after its audit_pii rows) instead of being left as core.<name> for archiving.
// Returns the number of partitions detached.
func (s *Service) RunRetention(ctx context.Context, db *pgxpool.Pool, retentionMonths int, drop bool) (int, error) {
	if db == nil {
		return 0, errors.New("audit retention requires the migrate-role DB pool")
	}
	if retentionMonths <= 0 {
		retentionMonths = 12
	}
	cutoff := s.now().AddDate(0, -retentionMonths, 0)
	rows, err := db.Query(ctx, `
		SELECT c.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'core' AND p.relname = 'audit_events' AND c.relname ~ '^audit_events_[0-9]{4}_[0-9]{2}$'`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type old struct {
		name       string
		start, end time.Time
	}
	var olds []old
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return 0, err
		}
		parts := strings.Split(name, "_")
		if len(parts) != 4 {
			continue
		}
		y, yErr := strconv.Atoi(parts[2])
		m, mErr := strconv.Atoi(parts[3])
		if yErr != nil || mErr != nil {
			continue // not a monthly partition: never treat it as year 0 and drop it
		}
		start := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		if end := start.AddDate(0, 1, 0); !end.After(cutoff) {
			olds = append(olds, old{name, start, end})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	done := 0
	for _, o := range olds {
		// audit_pii references audit_events by FK; its rows for the expired range go with the partition.
		if _, err := deletePIIRange(ctx, db, o.start, o.end); err != nil {
			return done, err
		}
		if err := detachPartition(ctx, db, o.name, drop); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// RunMaintenance is what `webkit partitions` executes (never the app or the job queue, SEC-14): create partitions, then apply retention.
func (s *Service) RunMaintenance(ctx context.Context, db *pgxpool.Pool, retentionMonths int, drop bool) (int, error) {
	if err := s.EnsurePartitions(ctx, db); err != nil {
		return 0, err
	}
	return s.RunRetention(ctx, db, retentionMonths, drop)
}

func quoteLit(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// RunPartitions is the entry point for the `partitions` CLI command / Helm CronJob (spec 7.3): db must be the
// migrate-role pool. Creates current+3 months and detaches (or drops, if drop) partitions past retention.
func RunPartitions(ctx context.Context, db *pgxpool.Pool, retentionMonths int, drop bool) (int, error) {
	s := &Service{DB: db}
	return s.RunMaintenance(ctx, db, retentionMonths, drop)
}

func (s *Service) Query(ctx context.Context, f Filter, acc *scopeAccess) (*ListResult, error) {
	now := s.now()
	var cursor *cursorPayload
	if f.PageToken != "" {
		var err error
		cursor, err = s.decodeCursor(f.PageToken)
		if err != nil {
			return nil, err
		}
	}
	if !f.OccurredUntil.IsZero() {
		if !f.OccurredBefore.IsZero() {
			return nil, apierr.InvalidRequest("occurred_before and occurred_until cannot be combined")
		}
		// End-exclusive bound -> the equivalent inclusive bound on stored microsecond timestamps: the last
		// microsecond strictly before it (the bound itself rounded up to a microsecond when it has a finer fraction).
		u := f.OccurredUntil.UTC().Truncate(time.Microsecond)
		if u.Before(f.OccurredUntil.UTC()) {
			u = u.Add(time.Microsecond)
		}
		f.OccurredBefore = u.Add(-time.Microsecond)
		f.OccurredUntil = time.Time{}
	}
	if f.OccurredBefore.IsZero() {
		if cursor != nil && cursor.B != 0 {
			f.OccurredBefore = time.Unix(0, cursor.B).UTC()
		} else {
			f.OccurredBefore = now.Add(time.Second)
		}
	}
	if f.OccurredAfter.IsZero() {
		if cursor != nil && cursor.A != 0 {
			f.OccurredAfter = time.Unix(0, cursor.A).UTC()
		} else {
			f.OccurredAfter = f.OccurredBefore.AddDate(0, 0, -DefaultDays)
		}
	}
	if f.OccurredBefore.Before(f.OccurredAfter) {
		return nil, apierr.InvalidRequest("occurred_before must be after occurred_after")
	}
	if f.OccurredBefore.Sub(f.OccurredAfter) > time.Duration(MaxQueryDays)*24*time.Hour+time.Second {
		return nil, apierr.InvalidRequest("The audit query range is at most 92 days")
	}
	f.PageSize = clampPageSize(f.PageSize)

	fhash := filterHash(f)
	var curTime time.Time
	var curID uuid.UUID
	hasCursor := false
	if f.PageToken != "" {
		cp, err := s.verifyCursor(f.PageToken, fhash)
		if err != nil {
			return nil, err
		}
		curTime = time.UnixMicro(cp.T).UTC()
		curID, err = uuid.Parse(cp.I)
		if err != nil {
			return nil, apierr.InvalidRequest("Invalid page_token")
		}
		hasCursor = true
	}

	// pagination.List only as a WHERE builder (the audit cursor is its own, see signCursor): the permission-scope
	// condition goes through AndScopeCond so HiddenWhere can count the rows it hides (M5, RBAC-06/SEC-09).
	l := &pagination.List{}
	l.And("e.occurred_at >= $1 AND e.occurred_at <= $2", f.OccurredAfter.UTC(), f.OccurredBefore.UTC())
	add := func(cond string, v any) { l.And(fmt.Sprintf(cond, l.NextArg()), v) }

	if f.ActorID != nil {
		add("e.actor_id = $%d", *f.ActorID)
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".*") {
			add("e.action LIKE $%d", strings.TrimSuffix(f.Action, "*")+"%")
		} else {
			add("e.action = $%d", f.Action)
		}
	}
	if f.Module != "" {
		add("e.module = $%d", f.Module)
	}
	if f.TargetType != "" {
		add("e.target_type = $%d", f.TargetType)
	}
	if f.TargetID != nil {
		add("e.target_id = $%d", *f.TargetID)
	}
	if f.Scope != nil {
		add("e.scope_module = $%d", f.Scope.Module)
		add("e.scope_kind = $%d", f.Scope.Kind)
		add("e.scope_id = $%d", f.Scope.ID)
	}
	if f.Result != "" {
		add("e.result = $%d", f.Result)
	}
	if f.BatchID != nil {
		add("e.batch_id = $%d", *f.BatchID)
	}
	if f.RequestID != "" {
		add("e.request_id = $%d", f.RequestID)
	}
	if acc != nil && !acc.Global {
		keys := make([]scopeKeyRef, 0, len(acc.AllowedID))
		for k := range acc.AllowedID {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b scopeKeyRef) int {
			if c := strings.Compare(a.Module, b.Module); c != 0 {
				return c
			}
			return strings.Compare(a.Kind, b.Kind)
		})
		var scopeConds []string
		var scopeArgs []any
		next := l.NextArg()
		for _, k := range keys {
			scopeArgs = append(scopeArgs, k.Module, k.Kind, acc.AllowedID[k])
			scopeConds = append(scopeConds, fmt.Sprintf("(e.scope_module = $%d AND e.scope_kind = $%d AND e.scope_id = ANY($%d))", next, next+1, next+2))
			next += 3
		}
		if len(scopeConds) == 0 {
			return &ListResult{Items: []Event{}}, nil
		}
		l.AndScopeCond(strings.Join(scopeConds, " OR "), scopeArgs...)
	}

	baseWhere, args := l.CountWhere()
	var hiddenPtr *int64
	if f.IncludeHiddenCount {
		var hidden int64
		if hw, hargs, ok := l.HiddenWhere(); ok && hw != "" {
			if err := s.DB.QueryRow(ctx, "SELECT count(*) FROM core.audit_events e WHERE "+hw, hargs...).Scan(&hidden); err != nil {
				return nil, err
			}
		}
		hiddenPtr = &hidden
	}

	pageWhere := baseWhere
	pageArgs := append([]any(nil), args...)
	if hasCursor {
		pageArgs = append(pageArgs, curTime, curID)
		pageWhere += fmt.Sprintf(" AND (e.occurred_at, e.id) < ($%d, $%d)", len(pageArgs)-1, len(pageArgs))
	}
	pageArgs = append(pageArgs, f.PageSize+1)
	q := fmt.Sprintf(`
		SELECT e.id, e.seq, e.occurred_at, e.actor_type, e.actor_id, e.action, e.module,
		       e.target_type, e.target_id, e.scope_module, e.scope_kind, e.scope_id,
		       e.result, e.changes, e.reason, e.batch_id, e.request_id,
		       p.ip, p.user_agent, p.actor_name, p.actor_email, p.anonymized_at
		FROM core.audit_events e
		LEFT JOIN core.audit_pii p ON p.audit_event_id = e.id AND p.occurred_at = e.occurred_at
		WHERE %s
		ORDER BY e.occurred_at DESC, e.id DESC
		LIMIT $%d`, pageWhere, len(pageArgs))

	rows, err := s.DB.Query(ctx, q, pageArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []Event{}
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	more := len(items) > f.PageSize
	var nextTok string
	if more {
		items = items[:f.PageSize]
		last := items[len(items)-1]
		nextTok = s.signCursor(cursorPayload{
			T: last.OccurredAt.UTC().UnixMicro(), I: last.ID.String(), F: fhash,
			A: f.OccurredAfter.UTC().UnixNano(), B: f.OccurredBefore.UTC().UnixNano(),
		})
	}
	var totalPtr *int64
	if f.IncludeTotal {
		// Q1: total_size stays an exact count (spec 4, docs/DECISIONS.md). A first page that holds the whole result IS
		// the count, so the count(*) - linear in the matching events, ~0.35 us per row as an index-only scan, 0.1-0.5 s
		// over a 7-92 day window at 2M events - only runs when there is more than one page.
		total := int64(len(items))
		if hasCursor || more {
			if err := s.DB.QueryRow(ctx, "SELECT count(*) FROM core.audit_events e WHERE "+baseWhere, args...).Scan(&total); err != nil {
				return nil, err
			}
		}
		totalPtr = &total
	}
	return &ListResult{Items: items, NextPageToken: nextTok, TotalSize: totalPtr, HiddenCount: hiddenPtr}, nil
}

// clampPageSize applies the process-wide page_size rules (limits.page_size_max) to an audit query, the same as the
// shared list helpers: no page_size means the default, and a larger one is cut to the ceiling.
func clampPageSize(n int) int {
	ceiling := pagination.EffectiveMaxPageSize()
	if n <= 0 {
		n = pagination.DefaultPageSize
	}
	return min(n, ceiling)
}
