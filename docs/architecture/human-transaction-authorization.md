# Human authorization inside plugin write transactions

`human_tx` is an experimental host contract for sensitive plugin writes. It binds a live cookie-session user to one
plugin write transaction and asks the database to validate the current permission and session on that same transaction.

## Request and transaction flow

1. The host dispatcher marks the registered plugin route. The auth middleware provides the resolved cookie session and
   actor. Bearer-token requests, background jobs, and machine calls cannot satisfy the contract.
2. `Deps.Human.RequireInTx` first checks the caller in Go through the host: the permission with the host `Authz`
   (same scope as the intent) and, when the intent requires it, the session's elevation window. A caller that fails
   these checks never writes a proof row. The SQL function below stays the authority; the Go check only keeps denied
   callers from creating proof rows.
3. It reads the transaction id and isolation level of the plugin's transaction. Only `READ COMMITTED` is accepted:
   under `REPEATABLE READ` or `SERIALIZABLE` the snapshot is taken before the host inserts the proof on another
   connection, so the proof could never be seen. Such a call returns `auth.ErrHumanTxIsolation` before any proof is
   written (a programming error, not a permission denial).
4. It inserts a random, short-lived proof through the host application pool. The proof binds plugin id, actor, exact
   session hash, permission, scope, elevation requirement, and transaction id.
5. The plugin consumes that proof by calling `core_api.human_require(uuid)` in its own transaction. The SQL function
   checks the active plugin approval, permission owner, live user/session, current RBAC grant, and elevation window.
   It locks the proof only when it deletes (consumes) it, as its last step. A database refusal (SQLSTATE `42501`) is
   returned to the plugin as `module.ErrPermissionDenied`, never as the raw driver error, and the host deletes the
   refused proof immediately (`FOR UPDATE SKIP LOCKED`, so it never waits on the plugin transaction).
6. The plugin must call `RequireInTx` as its final gate, after domain and audit writes and immediately before its
   transaction callback returns. This lets a revocation that commits first deny the write; if authorization locks
   first, the revocation waits until that transaction commits.

### Row locks (migration `202612290504`)

The function takes the weakest lock that still makes a revocation wait for the plugin's commit:

| Row | Lock | Waits until commit | Not blocked |
| --- | --- | --- | --- |
| `core.sessions` (the exact session) | `FOR KEY SHARE` | session revocation (always a `DELETE`) | `last_seen_at` touch, elevation |
| `core.users` | `FOR SHARE` | status change (lock, disable), delete | FK inserts referencing the user (`KEY SHARE`) |
| `core.group_members`, `core.role_bindings` (effective rows) | `FOR SHARE` | membership/binding revocation or change | concurrent `human_require` of other transactions |
| `core.permissions`, `core.role_permissions` | `FOR KEY SHARE` | permission or role-permission delete | |
| `core.plugins` | `FOR SHARE` | approval or state change | |

`202612290503` used `FOR UPDATE` on sessions, users, group members and role bindings, which also blocked FK inserts
referencing the user (a new session, a group membership, a plugin row) and session touches until the plugin committed.

### Proof rows and cleanup

A denied caller leaves no row: the Go pre-check rejects it before the insert, and a proof refused by the database is
deleted at once. Only a proof of an authorized call whose transaction rolled back stays until its 15-second expiry;
it cannot authorize another transaction because it includes the PostgreSQL transaction id. The job
`auth.human_tx_proof_cleanup` (every 15 minutes) deletes expired proofs in batches of 1000 until none is left or its
30-second budget is spent; the next run continues.

### Audit and logs

Outcomes for an identified cookie-session user are audited after the request, by the auth middleware, each in its own
transaction: `auth.human_tx_authorized` (result `success`) and `auth.human_tx_denied` (result `denied`, `reason`
`permission`, `not_elevated` or `database`). Fields: `plugin`, `permission`, `require_elevated`, `reason`; the scope
goes to the audit scope. Nothing is written inside or beside the plugin transaction while it is open: it may hold the
audit chain lock, and a second connection waiting for it would deadlock with the request. At most 16 entries are
queued per request (more are dropped and logged). Logs use allowlisted keys only (`plugin`, `permission`, `user_id`,
`reason`): issue at debug, grant at info, denial at warn. `authorized` means the authorization was granted to that
transaction; the plugin's own audit record, in the same transaction, says whether the write committed.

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
