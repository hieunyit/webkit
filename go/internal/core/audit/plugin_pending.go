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

// pluginEntryMAC is HMAC-SHA256 over every field of a queued entry, with a key derived from the audit HMAC key.
func pluginEntryMAC(key []byte, r store.AppendChainedEventParams, forward bool) ([]byte, error) {
	if len(key) == 0 {
		return nil, ErrNoHMACKey
	}
	canon, err := CanonicalJSON(json.RawMessage(r.Changes))
	if err != nil {
		return nil, err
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
// (webkit_audit_plugin_quarantined_total) and reported (OnForged for a bad MAC). It returns the number of entries
// chained; safe on several pods at once (rows are claimed with SKIP LOCKED).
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
}

// macOK verifies an entry MAC with the current key or one of the previous keys (WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS): pods
// that disagree on the key during a rotation do not lose real audit entries.
func (s *Service) macOK(p pendingRow) (bool, error) {
	for _, k := range append([][]byte{s.hmacKey()}, s.PrevHMACKeys...) {
		if len(k) == 0 {
			continue
		}
		want, err := pluginEntryMAC(k, p.row, p.forward)
		if err != nil {
			return false, err
		}
		if hmac.Equal(want, p.mac) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) drainOnce(ctx context.Context) (chained int, more bool, err error) {
	var forged []string
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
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
			canon, err := CanonicalJSON(json.RawMessage(changes))
			if err != nil {
				canon = changes // unparsable: the MAC check fails and the row is quarantined
			}
			r.Changes, r.OccurredAt = canon, r.OccurredAt.UTC()
			pend = append(pend, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		more = len(pend) == DrainPluginBatch
		if len(pend) == 0 {
			return nil
		}
		quarantine := func(p pendingRow, reason string) error {
			if _, err := tx.Exec(ctx, `INSERT INTO core.audit_plugin_quarantine SELECT q.*, $2, now()
				FROM core.audit_plugin_pending q WHERE q.id = $1`, p.row.ID, reason); err != nil {
				return err
			}
			metrics.AuditPluginQuarantined.WithLabelValues(p.row.Module, reason).Inc()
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
				forged = append(forged, p.row.Module)
				metrics.AuditPluginForged.WithLabelValues(p.row.Module).Inc()
				if err := quarantine(p, QuarantineMAC); err != nil {
					return err
				}
			case dup[p.row.ID]:
				metrics.AuditPluginDuplicates.WithLabelValues(p.row.Module).Inc()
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
					chained++
				}
			} else {
				chained = len(ok)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM core.audit_plugin_pending WHERE id = ANY($1)`, ids); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return 0, false, fmt.Errorf("audit: chain plugin entries: %w", err)
	}
	for _, p := range forged {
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

// RunPluginDrain chains queued plugin entries every interval (and when woken), until ctx ends. Errors are logged by
// the caller through onErr.
func (s *Service) RunPluginDrain(ctx context.Context, interval time.Duration, wake <-chan struct{}, onErr func(error)) {
	if s.DB == nil {
		return
	}
	if interval <= 0 {
		interval = time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := s.DrainPlugin(ctx); err != nil && !errors.Is(err, context.Canceled) && onErr != nil {
			onErr(err)
		}
		var n int64
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.audit_plugin_pending`).Scan(&n); err == nil {
			metrics.AuditPluginPending.Set(float64(n))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wake:
		}
	}
}
