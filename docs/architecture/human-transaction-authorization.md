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

### Go vs SQL decision table

The host pre-check (`rbac.Service.Check`) and the SQL gates decide the same request separately. The SQL gate is the
authority and may be narrower than Go, never wider. `go/internal/platform/pluginiso/authz_parity_test.go` and `authz_state_parity_test.go` (ARC-09)
runs each cell on both sides and fails when SQL allows what Go denies. Every cell not listed below gets the same
decision on both sides: global, exact-scope, other-scope, expired and deleted bindings; group bindings and
expired or deleted memberships; super_admin, global or scoped; a role without the permission. In the cells below,
Go allows and SQL refuses on purpose:

| Gate | Cell | Why SQL refuses |
|------|------|-----------------|
| both | binding on the same `(module, id)` but another `scope_kind` | Go matches `scope_module` and `scope_id`; SQL matches the exact `(module, kind, id)` |
| both | permission `is_global_only` requested with a scope | Go enforces global-only only when a binding is created |
| human | permission of another module, or unknown code under super_admin | SQL requires `core.permissions.module` = the calling plugin |
| human | proof scoped to another module (host refuses such an intent before its RBAC check) | SQL requires the proof `scope_module` = the calling plugin |
| human | user not active, session not active | not RBAC inputs; the auth middleware checks them, SQL re-checks |
| both | binding on an ancestor of the requested scope (`ScopeProvider` parent) | Go resolves ancestors; SQL matches the exact scope |
| human | elevation ended or session went idle after the request read the session | the host decides on the session read at request start; SQL re-reads it in the transaction |
| machine | revocation with no matching credential | the host does not read `machine_credentials`; SQL refuses when nothing matches |
| machine | credential rotated between authentication and `machine_require` | the proof is bound to the authenticated generation |
| plugin | capability not granted in `core.plugin_grants`; approval hash equal to the manifest's while `approved_capabilities` lacks the capability; row changed but cache not refreshed | `plugins.Manager` does not read the grants, uses the manifest for its own hash and answers from its cache until NOTIFY or `CacheTTL` |

The host refuses and SQL would allow in two cells, both on state the database gate does not hold; the host writes no
proof there: a plugin failed on this pod only (pod-local), and a session that is idle when the proof carries no
`idle_seconds` (proofs written before `202612290505`; the middleware checks idleness). Elsewhere both sides refuse:
an elevated intent on a session that is not elevated gives reauthentication (`WK401`) on both, permission is checked
before elevation on both, and the enroll and revoke branches agree with the host on RBAC and elevation. A runner
(the `machine` actor) is not authorized through role bindings at all: its credential holds exactly `<plugin>:runner`
on its scope (see below). `machineAuthSQL` (per-request machine authentication) and the `require` branch of
`machine_require` agree on every credential, plugin and permission condition; they differ only on the rotation row
above (`go/internal/core/auth/machine_require_parity_test.go`).

Plugin state (disabled, `tripped`, `pending_approval`, capability not approved or not granted) is not an RBAC
input. Both functions refuse in each of these states.

This is an in-process trusted-code contract, not a sandbox. It must remain experimental until tests exercise both
revocation orderings, session revocation, transaction rollback, and route binding on the deployed migration set. No
CronHub write or runner endpoint is enabled by this contract alone.

## Machine enrollment and authorization

An isolated plugin requests the experimental `machine_tx` capability. Management also requires
`human_tx`. On a scoped, CSRF-protected write route, use `module.TransactionalReplay()`, lock the runner record,
write the domain audit entry, and call `Deps.Machines.CreateEnrollmentInTx` with an elevated human intent for
`<plugin>:manage` on the stored scope, the runner ID, environment and protocol. No service account and no role
binding is needed: the core manages the runner's identity (below).
Return the enrollment token only after commit. TransactionalReplay bypasses the HTTP idempotency store and sets
`Cache-Control: no-store`. A handler that needs duplicate suppression must implement it inside its own transaction.

Serve the API over direct TLS 1.3 with `tls.cert_file`, `tls.key_file`, `machine_ca.file` and
`machine_ca.key_file` (env `WEBKIT_TLS_CERT_FILE`, `WEBKIT_TLS_KEY_FILE`, `WEBKIT_MACHINE_CA_FILE` and
`WEBKIT_MACHINE_CA_KEY_FILE`). All four are required together and must be readable files, or startup fails. The machine CA is dedicated to client authentication. Configure the same
signer on every replica. A reverse proxy must pass the TLS connection through to this listener. Configure the
runner to verify the server hostname and chain. The default HTTP listener cannot issue or accept machine credentials.

The runner generates a P-256 private key locally and signs a PEM certificate request. It sends
`POST /api/v1/auth/machine-enrollments` with the one-use `wken_` bearer and JSON fields
`plugin_id`, `runner_id` and `csr_pem`. The token expires in ten minutes. The server checks the credential, the
capability and that the plugin still declares `<plugin>:runner` as a scoped permission, then returns `certificate_pem`,
`token`, `generation`, `expires_at`, `scope_id` and `env`. The runner durably installs the private key,
certificate and matching `wkmt_` bearer as one generation before using it.

The reply of both exchange routes (enrollment and renewal) has exactly these six members, and the list is frozen.
Runners may decode it strictly and reject unknown members; a runner that cannot read the reply can neither enroll
nor renew, so an added member would stop every runner already deployed. A new member is returned only when the
request carries a version or capability that asks for it, and only in the reply to that request.
`TestMachineCredentialReplyFrozen` (`go/internal/core/auth`) checks the Go reply and the OpenAPI schema against the
list.

Register machine POSTs with `module.MachineOnly("<plugin>:runner")`. After locking the target records and
writing the domain audit entry, call `Deps.Machines.RequireInTx` with the exact runner, scope, environment and
protocol as the final gate. The host checks the TLS leaf and bearer together. `core_api.machine_require` locks the
credential row until the transaction ends and reads the plugin, IAM and permission rows after taking that lock; every
change that would refuse the credential (revocation, disabled account or owner, binding, role permission, permission,
grant or plugin state) locks or revokes that credential row through a trigger, so it waits for the open transaction,
or the transaction sees it. This holds when `RequireInTx` runs on the transaction itself. Inside a savepoint
(`tx.Begin` or SQL `SAVEPOINT`) that is later rolled back, PostgreSQL undoes the check with the savepoint: the
credential lock is released before the commit, and a request ticket it consumed is restored (the host has marked it
used and never sends it again; it expires after 15 seconds and the proof cleanup removes it). Do not call
`RequireInTx` inside a savepoint that may be rolled back; call it again after such a rollback if writes follow. A machine endpoint always processes duplicates through its transaction.

The authentication query of a runner request also writes its request ticket: a `core.machine_tx_proofs` row without
a transaction id, for that credential, generation and scope, valid for 15 seconds. When the plugin calls
`RequireInTx` on the transaction it received from `Deps.Tx.WithTx`, the host sends the ticket id to
`core_api.machine_require` on that transaction, which consumes it. The host never sends a ticket id on a transaction
value it did not open (a wrapper, the plugin's own pool transaction): there it writes a transaction-bound proof as
before. A plugin role can neither write nor read the table. The host deletes a ticket right after a transaction that
consumed it did not commit, and when the request ends without using it. On the credential scope, the router guard of
a machine route relies on the exact binding the authentication just matched and does not repeat the lookup;
`machine_require` remains the final gate. On that scope the binding is therefore checked once, by the authentication
statement: a revocation committed after it and before the guard is not seen by the guard, so a machine route that
never calls `RequireInTx` (a read) answers from that authentication. Writes still go through `machine_require` in the
plugin transaction. The ticket id is always sent as a bound parameter (`QueryExecModeExec`), whatever
`db.query_exec_mode` the plugin pools use.

After twelve hours, renew the 24-hour credential using a fresh local key and the same request shape at
`POST /api/v1/auth/machine-renewals`, presenting the current client certificate and bearer. A committed exchange
immediately retires the old pair. If an exchange response or local installation is lost, stop the runner. An
elevated administrator revokes the binding with `RevokeInTx` and creates a new one-use enrollment for the same
identity. Revoke and enrollment can share one transaction. The runner starts again after durably installing
the fresh generation. No exchange response is recoverable from a replay cache.

Apply migration `202612290505` before starting the updated hosts. It keeps the `202612290504` locks of
`core_api.human_require` and adds two checks: the idle timeout the host records on the proof (`idle_seconds`; a
proof written by an older process has none and is checked by the middleware only) and SQLSTATE `WK401` when an
elevated intent finds no elevation (`module.ErrReauthenticationRequired`, which also matches
`module.ErrPermissionDenied`). Older processes never provision `machine_tx`. Downgrading removes all machine
credential bindings and requires fresh enrollment on upgrade.

### Security review notes (machine_tx)

The runner identity is managed by the core (migration `202612291601`). The machine credential is the identity: it
holds exactly `<plugin>:runner` on its scope, implied by the enrollment, without a service account or a role binding.
The audit actor of a runner request is `machine` with the runner ID. Who may enroll or revoke: a user who holds
`<plugin>:manage` on exactly that scope. `core_api.machine_require` consumes that human proof first, before any
INSERT or UPDATE, and requires it to be a `<plugin>:manage` proof for exactly the credential scope, so a refused
human never sees a conflict. Elevation is asked only when `policies.step_up` is on: the host then writes
`require_elevated` on the proof and `core_api.human_require` enforces it. A runner ID stays bound to its first scope,
environment and protocol: a manager of another scope cannot enroll or revoke it, not even after a revocation. Any
manager of the scope may revoke any runner in it, whoever enrolled it.

The credential belongs to the scope, not to the user who enrolled it (`enrolled_by` records them): disabling or
deleting that user does not stop the runner. It stops when the plugin revokes it, when it expires without renewal,
when the plugin no longer declares `<plugin>:runner` as a scoped permission, or when the operator disables the
plugin or withdraws `machine_tx`. A plugin must revoke the runners of a scope it deletes. When the scope is a core
group (the provider implements `module.GroupScope`, migration `202612311000`), the core does it: deleting the group
revokes those runners in the same transaction, enrolling on a missing group is refused, and authentication and renewal
refuse a credential whose group no longer exists. The same transaction removes the role bindings on that scope.

A credential is usable only while its plugin is `active` with `machine_tx` approved. While the plugin is `tripped`,
`failed`, `missing` or `pending_approval`, authentication, renewal, enrollment exchange and `RequireInTx` all fail,
and none of these states revokes anything. A manifest hash change moves the plugin to `pending_approval` while
`machine_tx` stays in `approved_capabilities`: the credentials are kept and work again after re-approval, without
re-enrollment, for at most their remaining 24-hour lifetime. Only disabling the plugin or removing the
`machine_tx` approval retires credentials. Denials are logged as structured warnings (keys from the log allowlist,
no secrets) and are not audited: there is no identified actor at the gate, and an audit row inside the plugin
transaction would roll back with it.
