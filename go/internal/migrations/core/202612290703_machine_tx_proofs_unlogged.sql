-- +goose Up
-- core.machine_tx_proofs becomes UNLOGGED. A machine proof lives for one request (15 seconds at most): the host writes
-- it on its own connection, the plugin transaction consumes (deletes) it in core_api.machine_require. As a logged
-- table it produced most of the WAL of a machine request and one extra WAL flush per proof (the host's autocommit
-- insert). An unlogged table writes no WAL, so that commit no longer waits for a flush.
--
-- What does not change: who may write the table (only the host's application role inserts and deletes; a plugin role
-- has no privilege on it and reaches it only through core_api.machine_require), the binding of a proof to plugin,
-- transaction id and expiry, and visibility to the plugin's READ COMMITTED transaction once the host committed.
-- What an unlogged table changes: after a crash or a failover the table is empty. A request in flight at that moment
-- finds no proof and is denied (fails closed); no proof outlives its 15 seconds anyway. The table is tiny (proofs are
-- deleted when consumed or refused, expired ones by the job auth.human_tx_proof_cleanup), so the rewrite is instant; it
-- needs a brief ACCESS EXCLUSIVE lock. The wait for that lock is bounded by the migration session's lock_timeout
-- (db.migrate_lock_timeout, default 5s): behind a long transaction on the table the migration fails (55P03) and can
-- be re-run, instead of queueing machine requests behind the ALTER. Keep that timeout set when running this one.
-- Rolling deploys: an older binary uses the table the same way.
ALTER TABLE core.machine_tx_proofs SET UNLOGGED;

-- +goose Down
ALTER TABLE core.machine_tx_proofs SET LOGGED;
