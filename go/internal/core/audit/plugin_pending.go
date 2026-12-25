package audit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// Plugin audit entries (P7, docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md H1/C2): InTxPlugin queues the entry in
// core.audit_plugin_pending inside the plugin's transaction (core_api.audit_append, no chain-head lock); DrainPlugin
// chains queued entries on the core pool. The plugin therefore never holds the audit chain head (it used to lock it
// until its transaction ended, and could hold it indefinitely), and the HMAC key is used only here: an entry is
// chained only when its entry MAC verifies, so a row a plugin queues with raw SQL (any actor, any content) is dropped
// and reported (webkit_audit_plugin_forged_total, OnForged → plugin breaker).

// pluginEntryMAC is HMAC-SHA256 over every field of a queued entry, with a key derived from the audit HMAC key. The
// changes are covered in canonical form (CanonicalJSON: numbers as PostgreSQL gives them back from jsonb), so the MAC
// the writer computes is the one the drain recomputes from the queued row.
func pluginEntryMAC(key []byte, r store.AppendChainedEventParams, forward bool) ([]byte, error) {
	canon, err := CanonicalJSON(json.RawMessage(r.Changes))
	if err != nil {
		return nil, err
	}
	return entryMAC(key, r, canon, forward)
}

// entryMAC is pluginEntryMAC over the given canonical changes (r.Changes is not used).
func entryMAC(key []byte, r store.AppendChainedEventParams, canon []byte, forward bool) ([]byte, error) {
	if len(key) == 0 {
		return nil, ErrNoHMACKey
	}
	sub := hmac.New(sha256.New, key)
	sub.Write([]byte("webkit-audit-plugin-entry-v1"))
	m := hmac.New(sha256.New, sub.Sum(nil))
	str := func(v string) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(v)))
		m.Write(n[:])
		m.Write([]byte(v))
	}
	optUUID := func(u *uuid.UUID) {
		if u == nil {
			str("")
			return
		}
		str(u.String())
	}
	optStr := func(v *string) {
		if v == nil {
			str("\x00nil")
			return
		}
		str(*v)
	}
	str(r.ID.String())
	str(r.Module)
	str(r.OccurredAt.UTC().Format(time.RFC3339Nano))
	str(r.ActorType)
	optUUID(r.ActorID)
	str(string(r.SessionIDHash))
	str(r.Action)
	str(r.TargetType)
	optUUID(r.TargetID)
	optStr(r.ScopeModule)
	optStr(r.ScopeKind)
	optUUID(r.ScopeID)
	str(r.Result)
	str(string(canon))
	str(r.Reason)
	optUUID(r.BatchID)
	str(r.RequestID)
	str(string(r.PiiDigest))
	str(r.Ip)
	str(r.UserAgent)
	str(r.ActorName)
	str(r.ActorEmail)
	if forward {
		str("forward")
	} else {
		str("")
	}
	return m.Sum(nil), nil
}

// DrainPluginBatch bounds the entries chained per DrainPlugin transaction (so the chain-head lock is held for one bounded
// batch, however many entries a plugin queues), and DrainPluginPerPlugin the entries of one plugin per batch (a plugin
// flooding the queue does not delay the others).
const (
	DrainPluginBatch     = 500
	DrainPluginPerPlugin = 200
)

// Quarantine reasons (label reason of webkit_audit_plugin_quarantined_total, column core.audit_plugin_quarantine.quarantine_reason).
const (
	QuarantineMAC       = "mac"       // entry MAC does not verify with the current or a previous key
	QuarantineDuplicate = "duplicate" // the id is already in core.audit_events (replay, double submit)
	QuarantineAppend    = "append"    // the append itself failed (constraint, partition...)
)

// DrainPlugin chains the queued plugin audit entries (oldest first, at most DrainPluginPerPlugin per plugin per batch) on
// the core pool: verify the entry MAC (current key, then PrevHMACKeys during a rotation), append to core.audit_events
// (+ audit_pii) under the chain head lock held by the core only, publish core.audit.recorded when the entry asked for
// it, delete the queue row. It never blocks on one bad row (P7 re-review): an entry whose MAC does not verify, whose id
// is already recorded, or whose append fails is moved to core.audit_plugin_quarantine with the reason, counted
// (webkit_audit_plugin_quarantined_total) and reported (OnForged for a bad MAC). It goes on with the next batch while a
// batch is full or a plugin filled its share of one, until the queue is empty or ctx ends (the callers bound it). The
// metrics of a batch are counted once it has committed. It returns the number of entries chained; safe on several
// pods at once (rows are claimed with SKIP LOCKED).
func (s *Service) DrainPlugin(ctx context.Context) (int, error) {
	if s.DB == nil {
		return 0, nil
	}
	total := 0
	for {
		n, more, err := s.drainOnce(ctx)
		total += n
		if err != nil || !more {
			return total, err
		}
	}
}

// PluginPending counts the queued plugin audit entries of every plugin (the drain loop's measure of how far behind it is).
func (s *Service) PluginPending(ctx context.Context) (int, error) {
	if s.DB == nil {
		return 0, nil
	}
	var n int
	err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.audit_plugin_pending`).Scan(&n)
	return n, err
}

type pendingRow struct {
	row     store.AppendChainedEventParams
	forward bool
	mac     []byte
	stored  []byte // the queued changes as PostgreSQL gives them back (row.Changes is their canonical form)
	// readable: stored could be decoded; an unreadable entry cannot verify (quarantined as mac)
	readable bool
}

// macOK verifies an entry MAC with the current key or one of the previous keys (WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS): pods
// that disagree on the key during a rotation do not lose real audit entries. An entry queued before the canonical
// number form (or by a pod still running the previous release) carries a MAC over the writer's own text, which the
// exact legacy form rebuilds for floats (legacyChanges), tried only when the canonical form fails.
func (s *Service) macOK(p pendingRow) (bool, error) {
	keys := append([][]byte{s.hmacKey()}, s.PrevHMACKeys...)
	try := func(changes []byte) (bool, error) {
		for _, k := range keys {
			if len(k) == 0 {
				continue
			}
			want, err := entryMAC(k, p.row, changes, p.forward)
			if err != nil {
				return false, err
			}
			if hmac.Equal(want, p.mac) {
				return true, nil
			}
		}
		return false, nil
	}
	if !p.readable {
		return false, nil
	}
	if ok, err := try(p.row.Changes); ok || err != nil {
		return ok, err
	}
	if legacy, ok := legacyChanges(p.stored, p.row.Changes); ok {
		return try(legacy)
	}
	return false, nil
}

// drainCounts are the metric increments of one drain transaction, applied once it has committed: a drain that rolls
// back leaves its rows queued, and the next pass counts them.
type drainCounts struct {
	chained     []string    // result of each chained entry (webkit_audit_events_total)
	quarantined [][2]string // plugin, reason
	forged      []string    // plugin
	duplicates  []string    // plugin
}

func (c *drainCounts) apply() {
	for _, r := range c.chained {
		metrics.AuditEvents.WithLabelValues(r).Inc()
	}
	for _, q := range c.quarantined {
		metrics.AuditPluginQuarantined.WithLabelValues(q[0], q[1]).Inc()
	}
	for _, p := range c.forged {
		metrics.AuditPluginForged.WithLabelValues(p).Inc()
	}
	for _, p := range c.duplicates {
		metrics.AuditPluginDuplicates.WithLabelValues(p).Inc()
	}
}

func (s *Service) drainOnce(ctx context.Context) (chained int, more bool, err error) {
	var cnt drainCounts
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		cnt, chained, more = drainCounts{}, 0, false
		rows, err := tx.Query(ctx, `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type,
			target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest, ip,
			user_agent, actor_name, actor_email, forward, entry_mac
			FROM core.audit_plugin_pending
			WHERE id IN (SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY plugin_id ORDER BY queued_at, id) AS rn
			                             FROM core.audit_plugin_pending) w WHERE w.rn <= $2)
			ORDER BY queued_at, id LIMIT $1 FOR UPDATE SKIP LOCKED`, DrainPluginBatch, DrainPluginPerPlugin)
		if err != nil {
			return err
		}
		var pend []pendingRow
		for rows.Next() {
			var p pendingRow
			r := &p.row
			var changes []byte
			if err := rows.Scan(&r.ID, &r.Module, &r.OccurredAt, &r.ActorType, &r.ActorID, &r.SessionIDHash, &r.Action,
				&r.TargetType, &r.TargetID, &r.ScopeModule, &r.ScopeKind, &r.ScopeID, &r.Result, &changes, &r.Reason,
				&r.BatchID, &r.RequestID, &r.PiiDigest, &r.Ip, &r.UserAgent, &r.ActorName, &r.ActorEmail, &p.forward,
				&p.mac); err != nil {
				rows.Close()
				return err
			}
			// The event is hashed over the canonical form; an unreadable one fails the MAC check and is quarantined.
			if canon, ok := canonicalChanges(changes); ok {
				p.stored, p.readable, r.Changes = changes, true, canon
			} else {
				r.Changes = changes
			}
			r.OccurredAt = r.OccurredAt.UTC()
			pend = append(pend, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// Another batch may be waiting when this one is full, or when a plugin filled its share of it: its next rows
		// were left out by the per-plugin bound, not because the queue is empty.
		more = len(pend) == DrainPluginBatch
		perPlugin := map[string]int{}
		for _, p := range pend {
			if perPlugin[p.row.Module]++; perPlugin[p.row.Module] == DrainPluginPerPlugin {
				more = true
			}
		}
		if len(pend) == 0 {
			return nil
		}
		quarantine := func(p pendingRow, reason string) error {
			if _, err := tx.Exec(ctx, `INSERT INTO core.audit_plugin_quarantine SELECT q.*, $2, now()
				FROM core.audit_plugin_pending q WHERE q.id = $1`, p.row.ID, reason); err != nil {
				return err
			}
			cnt.quarantined = append(cnt.quarantined, [2]string{p.row.Module, reason})
			return nil
		}
		// Already recorded ids (replay that slipped in before the append-time check, double submit).
		ids, ats := make([]uuid.UUID, len(pend)), make([]time.Time, len(pend))
		for i, p := range pend {
			ids[i], ats[i] = p.row.ID, p.row.OccurredAt
		}
		dup := map[uuid.UUID]bool{}
		drows, err := tx.Query(ctx, `SELECT e.id FROM core.audit_events e
			JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AND e.occurred_at = k.at`, ids, ats)
		if err != nil {
			return err
		}
		for drows.Next() {
			var id uuid.UUID
			if err := drows.Scan(&id); err != nil {
				drows.Close()
				return err
			}
			dup[id] = true
		}
		drows.Close()
		if err := drows.Err(); err != nil {
			return err
		}
		var ok []pendingRow
		for _, p := range pend {
			switch good, err := s.macOK(p); {
			case err != nil:
				return err
			case !good:
				cnt.forged = append(cnt.forged, p.row.Module)
				if err := quarantine(p, QuarantineMAC); err != nil {
					return err
				}
			case dup[p.row.ID]:
				cnt.duplicates = append(cnt.duplicates, p.row.Module)
				if err := quarantine(p, QuarantineDuplicate); err != nil {
					return err
				}
			default:
				ok = append(ok, p)
			}
		}
		// Append the batch in one savepoint; if it fails, append row by row and quarantine the rows that fail.
		appendRows := func(ps []pendingRow) error {
			items := make([]prepared, len(ps))
			for i, p := range ps {
				items[i] = prepared{ctx: ctx, row: p.row}
			}
			if err := s.appendPrepared(ctx, tx, items); err != nil {
				return err
			}
			for _, p := range ps {
				if p.forward {
					if err := publishPluginRecorded(ctx, tx, p.row); err != nil {
						return err
					}
				}
			}
			return nil
		}
		inSavepoint := func(fn func() error) error {
			if _, err := tx.Exec(ctx, `SAVEPOINT audit_drain`); err != nil {
				return err
			}
			if err := fn(); err != nil {
				if _, rerr := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT audit_drain`); rerr != nil {
					return rerr
				}
				return err
			}
			_, err := tx.Exec(ctx, `RELEASE SAVEPOINT audit_drain`)
			return err
		}
		if len(ok) > 0 {
			if err := inSavepoint(func() error { return appendRows(ok) }); err != nil {
				for _, p := range ok {
					if err := inSavepoint(func() error { return appendRows([]pendingRow{p}) }); err != nil {
						if transient(err) { // lock/serialization/resources/connection: keep it queued, retry next pass
							return err
						}
						if s.OnDrainError != nil {
							s.OnDrainError(p.row.Module, err)
						}
						if qerr := quarantine(p, QuarantineAppend); qerr != nil {
							return qerr
						}
						continue
					}
					cnt.chained = append(cnt.chained, p.row.Result)
				}
			} else {
				for _, p := range ok {
					cnt.chained = append(cnt.chained, p.row.Result)
				}
			}
		}
		chained = len(cnt.chained)
		if _, err := tx.Exec(ctx, `DELETE FROM core.audit_plugin_pending WHERE id = ANY($1)`, ids); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return 0, false, fmt.Errorf("audit: chain plugin entries: %w", err)
	}
	cnt.apply()
	for _, p := range cnt.forged {
		if s.OnForged != nil {
			s.OnForged(p)
		}
	}
	return chained, more, nil
}

// transient reports whether err is worth retrying with the row still queued (SQLSTATE classes 40 transaction
// rollback, 53 insufficient resources, 55 lock not available, 57 operator intervention, 08 connection; or no SQLSTATE,
// e.g. a context deadline). Anything else is a property of the row and gets it quarantined.
func transient(err error) bool {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return true
	}
	switch pe.Code[:2] {
	case "40", "53", "55", "57", "08":
		return true
	}
	return false
}

// publishPluginRecorded writes core.audit.recorded for the forwarder (AUD-05, as core_api.audit_append did before P7).
func publishPluginRecorded(ctx context.Context, tx pgx.Tx, r store.AppendChainedEventParams) error {
	_, err := tx.Exec(ctx, `WITH ev AS (
		INSERT INTO core.outbox_events (id, type, source, occurred_at, data, created_at)
		VALUES (gen_random_uuid(), 'core.audit.recorded', 'core', now(),
		        jsonb_build_object('id', $1::uuid, 'action', $2::text, 'occurred_at', $3::timestamptz, 'result', $4::text), now())
		RETURNING id)
		INSERT INTO core.event_deliveries (event_id, subscription, status, next_attempt_at)
		SELECT ev.id, s.subscription, 'pending', now() FROM ev, core.event_subscriptions s
		 WHERE s.event_type = 'core.audit.recorded' ON CONFLICT DO NOTHING`,
		r.ID, r.Action, r.OccurredAt, r.Result)
	return err
}
