# Job queue scaling boundary

The job producer writes the durable job record inside the caller's PostgreSQL transaction. This is the
transactional-outbox guarantee: a business change and its job either commit together or neither commits. PostgreSQL
remains the canonical job, lease, retry, audit and result store. The production worker transport uses Redis Streams;
the dispatcher publishes only job UUIDs after commit, and workers claim the matching row in PostgreSQL before running it.

Do not replace `module.Jobs` with a direct Redis/Kafka publish while retaining the existing `Enqueue(ctx, pgx.Tx, ... )`
call sites. PostgreSQL cannot atomically commit a business row and a Redis/Kafka message without a distributed
transaction. A direct publish can therefore create orphan jobs or committed business changes whose jobs were lost.

The dispatcher and worker flow is:

1. Keep PostgreSQL as the atomic producer and canonical job/audit/status store.
2. The dispatcher uses the queued PostgreSQL job row as its durable outbox and publishes its UUID to a namespaced
   Redis Stream after commit.
3. Workers consume the stream, then claim and lease the exact job row in PostgreSQL. Redis entries are acknowledged
   and deleted after the database has accepted or safely rejected the claim.
4. A job row's publish timestamp is retried after a recovery interval (`jobs.redis_redispatch_after`, 1 min). The
   dispatcher claims the publish, publishes, then confirms it; a claim that is never confirmed (the pod stopped in
   between) is taken over after `jobs.redis_dispatch_claim_timeout` (5 s). The claim and publish stamps come from each
   pod's own clock, so pod clocks must agree within `jobs.redis_dispatch_claim_timeout` (NTP); a larger skew only makes
   a pod publish a job twice. Duplicate stream entries are safe because PostgreSQL status and worker claim tokens fence
   duplicate execution, so the job still runs once.
5. If Redis is unavailable, workers process due jobs directly from PostgreSQL. When Redis returns, the dispatcher
   republishes queued jobs; expired worker leases reset the publish timestamp and re-enter the stream.

This boundary keeps module business code unchanged and preserves transactional semantics. Redis is an at-least-once
transport and wake-up layer, not a second source of truth. Never write the job to Redis first and later persist it to
PostgreSQL: there is no atomic commit across the two systems. Redis Streams must use persistence/replication suitable
for the deployment; PostgreSQL re-dispatch is still the recovery path after Redis data loss.
