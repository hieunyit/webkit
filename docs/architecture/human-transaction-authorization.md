# Human authorization inside plugin write transactions

`human_tx` is an experimental host contract for sensitive plugin writes. It binds a live cookie-session user to one
plugin write transaction and asks the database to validate the current permission and session on that same transaction.

## Request and transaction flow

1. The host dispatcher marks the registered plugin route. The auth middleware provides the resolved cookie session and
   actor. Bearer-token requests, background jobs, and machine calls cannot satisfy the contract.
2. `Deps.Human.RequireInTx` obtains the current PostgreSQL transaction id from the plugin's transaction and inserts a
   random, short-lived proof through the host application pool. The proof binds plugin id, actor, exact session hash,
   permission, scope, elevation requirement, and transaction id.
3. The plugin consumes that proof by calling `core_api.human_require(uuid)` in its own transaction. The SQL function
   checks the active plugin approval, permission owner, live user/session, current RBAC grant, and elevation window.
   It consumes the proof and locks relevant RBAC/session rows until the transaction commits.
4. The plugin must call `RequireInTx` as its final gate, after domain and audit writes and immediately before its
   transaction callback returns. This lets a revocation that commits first deny the write; if authorization locks
   first, the revocation waits until that transaction commits.

The auth module removes expired unused proofs in bounded batches. A transaction rollback may leave its proof until the
15-second expiry; it cannot authorize another transaction because the proof includes the PostgreSQL transaction id.

## Scope and operational limits

The current check supports a global binding or an exact `(module, kind, id)` binding. Parent-to-child scope inheritance
is not implemented and therefore fails closed. Permission ownership is checked against `core.permissions.module`,
not by parsing the permission code; plugin permissions such as `resource:write` are valid.

`human_tx` does not write the business audit record for a plugin. The plugin must write its domain changes and audit
record in the same transaction. Row-lock ordering can deadlock against concurrent IAM/RBAC operations; the database
will abort one transaction, so callers must return the failure and let the client retry safely.

This is an in-process trusted-code contract, not a sandbox. It must remain experimental until tests exercise both
revocation orderings, session revocation, transaction rollback, and route binding on the deployed migration set. No
CronHub write or runner endpoint is enabled by this contract alone.
