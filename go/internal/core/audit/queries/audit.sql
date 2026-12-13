-- name: LockChainHead :one
SELECT last_seq, last_hash FROM core.audit_chain_head WHERE id = 1 FOR UPDATE;

-- name: AppendChainedEvent :exec
-- S1: one statement inserts the event and advances the head, so the head row lock taken by LockChainHead is held for a
-- single round trip plus commit.
WITH ins AS (
INSERT INTO core.audit_events
	(id, seq, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type, target_id,
	 scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest, prev_hash, event_hash)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
RETURNING seq, event_hash
), pii AS (
INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email)
VALUES ($1,$3,$22,$23,$24,$25)
)
UPDATE core.audit_chain_head h SET last_seq = ins.seq, last_hash = ins.event_hash FROM ins WHERE h.id = 1;

-- name: AppendChainedEventBatch :batchexec
-- Q1: AppendChainedEvent for several events in ONE round trip (pgx batch): a deferred flush (batch endpoints, import
-- commit) locks the head once, hashes every event in Go, then sends all appends together, so the head lock no longer
-- grows by a round trip per event.
WITH ins AS (
INSERT INTO core.audit_events
	(id, seq, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type, target_id,
	 scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest, prev_hash, event_hash)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
RETURNING seq, event_hash
), pii AS (
INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email)
VALUES ($1,$3,$22,$23,$24,$25)
)
UPDATE core.audit_chain_head h SET last_seq = ins.seq, last_hash = ins.event_hash FROM ins WHERE h.id = 1;

-- name: UpdateChainHead :exec
UPDATE core.audit_chain_head SET last_seq = $1, last_hash = $2 WHERE id = 1;

-- name: InsertChainedEvent :exec
INSERT INTO core.audit_events
	(id, seq, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type, target_id,
	 scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest, prev_hash, event_hash)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21);

-- name: InsertPlainEvent :one
INSERT INTO core.audit_events
	(id, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type, target_id,
	 scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
RETURNING seq;

-- name: InsertPII :exec
INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email)
VALUES ($1,$2,$3,$4,$5,$6);

-- name: AnonymizedUsers :many
SELECT DISTINCT target_id FROM core.audit_events WHERE action = 'privacy.anonymize' AND result = 'success' AND target_id IS NOT NULL;

-- name: ChainForVerifyPage :many
SELECT e.id, e.seq, e.occurred_at, e.actor_type, e.actor_id, e.session_id_hash, e.action, e.module,
       e.target_type, e.target_id, e.scope_module, e.scope_kind, e.scope_id,
       e.result, e.changes, e.reason, e.batch_id, e.request_id, e.pii_digest, e.prev_hash, e.event_hash,
       p.ip, p.user_agent, p.actor_name, p.actor_email, p.anonymized_at
FROM core.audit_events e
JOIN core.audit_pii p ON p.audit_event_id = e.id AND p.occurred_at = e.occurred_at
WHERE e.event_hash IS NOT NULL AND e.seq > sqlc.arg(after_seq)::bigint
ORDER BY e.seq ASC
LIMIT sqlc.arg(page_size)::int;

-- name: GetEvent :one
SELECT e.id, e.seq, e.occurred_at, e.actor_type, e.actor_id, e.action, e.module,
       e.target_type, e.target_id, e.scope_module, e.scope_kind, e.scope_id,
       e.result, e.changes, e.reason, e.batch_id, e.request_id,
       p.ip, p.user_agent, p.actor_name, p.actor_email, p.anonymized_at
FROM core.audit_events e
LEFT JOIN core.audit_pii p ON p.audit_event_id = e.id AND p.occurred_at = e.occurred_at
WHERE e.id = $1;

-- name: EventsForForward :many
-- The events of one forward batch, in one statement. occurred_at prunes to the partitions of the batch; GetEvent (by id
-- alone) probes the primary key of every partition.
SELECT e.id, e.seq, e.occurred_at, e.actor_type, e.actor_id, e.action, e.module,
       e.target_type, e.target_id, e.scope_module, e.scope_kind, e.scope_id,
       e.result, e.changes, e.reason, e.batch_id, e.request_id,
       p.ip, p.user_agent, p.actor_name, p.actor_email, p.anonymized_at
FROM core.audit_events e
LEFT JOIN core.audit_pii p ON p.audit_event_id = e.id AND p.occurred_at = e.occurred_at
WHERE e.id = ANY(sqlc.arg(ids)::uuid[]) AND e.occurred_at = ANY(sqlc.arg(ats)::timestamptz[]);

-- name: DeletePIIRange :execrows
DELETE FROM core.audit_pii WHERE occurred_at >= sqlc.arg(from_ts) AND occurred_at < sqlc.arg(to_ts);

-- name: GetAuditSetting :one
SELECT value FROM core.system_settings WHERE key = 'core.audit';

-- name: GetChainHead :one
SELECT last_seq, last_hash FROM core.audit_chain_head WHERE id = 1;

-- name: GetHMACEpoch :one
SELECT hmac_from_seq FROM core.audit_hash_epoch WHERE id = 1;

-- name: ForwardOutboxStats :one
-- M1 (AUD-05): state of the audit.forward outbox subscription for webkit_audit_outbox_*.
SELECT count(*) FILTER (WHERE d.status IN ('pending', 'running'))::bigint AS pending,
       count(*) FILTER (WHERE d.status = 'failed')::bigint AS dead_letter,
       coalesce(extract(epoch FROM now() - min(e.occurred_at) FILTER (WHERE d.status IN ('pending', 'running'))), 0)::float8 AS oldest_seconds
FROM core.event_deliveries d
JOIN core.outbox_events e ON e.id = d.event_id
-- Q1: only the open/dead-letter deliveries (partial index event_deliveries_open); delivered rows (99%+ of the table,
-- kept 30 days) were read on every metrics scrape (~200 ms at 100k deliveries).
WHERE d.subscription = 'audit.forward' AND d.status IN ('pending', 'running', 'failed');
