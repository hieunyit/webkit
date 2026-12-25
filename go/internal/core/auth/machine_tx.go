package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/hosttx"
	"github.com/hieunyit/webkit/go/module"
)

// ErrMachineTxIsolation: like ErrHumanTxIsolation, machine proofs are visible only to a READ COMMITTED transaction.
var ErrMachineTxIsolation = errors.New("machine_tx: the plugin transaction must use READ COMMITTED isolation")

type machineAdapter struct {
	s      *Service
	plugin string
	authz  module.Authz // host pre-check of the human intent of enrollment and revocation (see HumanForPlugin)
}

// MachinesForPlugin returns the host-owned machine adapter bound to one plugin; authz as for HumanForPlugin.
func (s *Service) MachinesForPlugin(id string, authz module.Authz) module.Machines {
	return machineAdapter{s: s, plugin: id, authz: authz}
}

type machineKey struct{}
type machineRequest struct {
	module.MachineRef
	Protocol string
	meta     ReqMeta
	ticket   *machineTicket // written with the authentication (machineTicketSQL); nil for enrollment and revocation
}

// machineTicket is the request ticket of one authenticated runner request: a core.machine_tx_proofs row without a
// transaction id. Its id never leaves the host except as the argument of core_api.machine_require on a transaction
// the host opened (hosttx); used makes it single use on the host side, the DELETE in machine_require on the database
// side.
type machineTicket struct {
	id   uuid.UUID
	at   time.Time
	used atomic.Bool
}

// machineTicketAge bounds the age of a ticket the host still sends: the row expires 15 seconds after the
// authentication, and a ticket close to that is left alone (RequireInTx writes a transaction-bound proof instead).
const machineTicketAge = 10 * time.Second

// releaseTicket deletes the ticket of a request that no plugin transaction took (the handler never reached
// RequireInTx, or only on a transaction the host did not open).
func (s *Service) releaseTicket(ctx context.Context, t *machineTicket) {
	if t.used.CompareAndSwap(false, true) {
		s.dropMachineProof(ctx, t.id)
	}
}

// HasMachineCredential reports a pending credential that only a MachineOnly route may use.
func HasMachineCredential(ctx context.Context) bool {
	_, ok := ctx.Value(machineKey{}).(machineRequest)
	return ok
}

// MachineRoute only promotes a verified machine to an actor on its own explicitly
// marked POST. Ordinary session and API token requests cannot enter that route.
func MachineRoute(r *http.Request, id, permission string) (*http.Request, *module.ScopeRef, error) {
	ctx := r.Context()
	m, ok := ctx.Value(machineKey{}).(machineRequest)
	if !ok || m.Scope.Module != id || actorctx.Plugin(ctx) != id || permission != id+":runner" || r.Method != http.MethodPost {
		return nil, nil, module.ErrPermissionDenied
	}
	ctx = actorctx.With(ctx, module.Actor{SubjectType: OwnerServiceAccount, ID: m.ServiceAccountID, IP: m.meta.IP, RequestID: m.meta.RequestID})
	ctx = actorctx.WithMachineRequest(ctx)
	// Restrict all subsequent RBAC calls to this permission and scope. MachineScope: the authentication of this request
	// (machineAuthSQL) found the exact binding of the service account with this permission on this scope.
	scope := m.Scope
	ctx = WithToken(ctx, &TokenInfo{OwnerType: OwnerServiceAccount, OwnerID: m.ServiceAccountID, Permissions: []string{permission}, ScopeModule: id, ScopeID: &m.Scope.ID,
		MachineScope: &scope})
	return r.WithContext(ctx), &m.Scope, nil
}

func (a machineAdapter) RequireInTx(ctx context.Context, tx pgx.Tx, i module.MachineIntent) (module.MachineRef, error) {
	m, ok := ctx.Value(machineKey{}).(machineRequest)
	actor, trusted := actorctx.From(ctx)
	public, _ := module.ActorFrom(ctx)
	req, live := requestFrom(ctx)
	if !ok || !trusted || !live || req.ctx.Err() != nil || actor != public || actor.SubjectType != OwnerServiceAccount || actor.ID != m.ServiceAccountID ||
		req.method != http.MethodPost || actorctx.Plugin(ctx) != a.plugin || i.Permission != a.plugin+":runner" || i.Scope.Module != a.plugin ||
		m.Scope != i.Scope || m.RunnerID != i.RunnerID || m.Env != i.Env || m.Protocol != i.Protocol {
		// Not audited: no identified actor yet, and an audit row inside the plugin transaction would roll back with it.
		a.s.Log.Warn("machine_tx denied", "plugin", a.plugin, "permission", i.Permission, "target_id", i.RunnerID, "reason", "intent")
		return module.MachineRef{}, module.ErrPermissionDenied
	}
	if err := a.consume(ctx, tx, "require", m, nil, nil, nil); err != nil {
		if errors.Is(err, module.ErrPermissionDenied) {
			a.s.Log.Warn("machine_tx denied", "plugin", a.plugin, "permission", i.Permission, "target_id", i.RunnerID, "reason", "database")
		}
		return module.MachineRef{}, err
	}
	return m.MachineRef, nil
}

func (a machineAdapter) CreateEnrollmentInTx(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) (module.EnrollmentRef, error) {
	return a.manage(ctx, tx, i, false)
}
func (a machineAdapter) RevokeInTx(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) error {
	_, err := a.manage(ctx, tx, i, true)
	return err
}
func (a machineAdapter) manage(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent, revoke bool) (module.EnrollmentRef, error) {
	if i.Human.Scope == nil || !i.Human.RequireElevated || i.Human.Permission != a.plugin+":manage" ||
		i.RunnerID == uuid.Nil || i.ServiceAccountID == uuid.Nil || i.Env == "" || i.Protocol == "" || (!revoke && (a.s.machineCA == nil || !actorctx.TransactionalReplay(ctx))) {
		return module.EnrollmentRef{}, module.ErrPermissionDenied
	}
	// H-A: an enrollment binds a runner only to a service account the enrolling user owns. The SQL gate repeats the
	// check against the consumed human proof; this host check refuses before any proof row is written.
	if !revoke {
		if err := a.ownsServiceAccount(ctx, i.ServiceAccountID); err != nil {
			return module.EnrollmentRef{}, err
		}
	}
	human, err := a.s.humanProof(ctx, tx, a.plugin, a.authz, i.Human)
	if err != nil {
		return module.EnrollmentRef{}, err
	}
	proof := human.id
	m := machineRequest{MachineRef: module.MachineRef{RunnerID: i.RunnerID, ServiceAccountID: i.ServiceAccountID, Scope: *i.Human.Scope, Env: i.Env}, Protocol: i.Protocol}
	// machine_require consumes the human proof too; a refused one is removed at once, as in RequireInTx.
	finish := func(err error) error {
		if err != nil {
			a.s.dropProof(ctx, proof)
			return human.denied(err)
		}
		human.accept()
		return nil
	}
	if revoke {
		return module.EnrollmentRef{}, finish(a.consume(ctx, tx, "revoke", m, proof, nil, nil))
	}
	if err := a.s.DB.QueryRow(ctx, `SELECT nextval('core.machine_generation')`).Scan(&m.Generation); err != nil {
		a.s.dropProof(ctx, proof)
		return module.EnrollmentRef{}, err
	}
	ref := module.EnrollmentRef{Token: enrollPrefix + randToken(32), ExpiresAt: a.s.now().Add(10 * time.Minute), Generation: m.Generation}
	if err := finish(a.consume(ctx, tx, "enroll", m, proof, sha([]byte(ref.Token)), ref.ExpiresAt)); err != nil {
		return module.EnrollmentRef{}, err
	}
	return ref, nil
}

// ownsServiceAccount reports ErrPermissionDenied unless the acting user owns the active service account.
func (a machineAdapter) ownsServiceAccount(ctx context.Context, sa uuid.UUID) error {
	actor, trusted := actorctx.From(ctx)
	if !trusted || actor.SubjectType != "user" || actor.ID == uuid.Nil || a.s.DB == nil {
		return module.ErrPermissionDenied
	}
	var owned bool
	if err := a.s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.service_accounts
 WHERE id = $1 AND owner_user_id = $2 AND status = 'active')`, sa, actor.ID).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		a.s.Log.Warn("machine enrollment denied", "plugin", a.plugin, "user_id", actor.ID, "reason", "service_account_not_owned")
		return module.ErrPermissionDenied
	}
	return nil
}

func (a machineAdapter) consume(ctx context.Context, tx pgx.Tx, action string, m machineRequest, human, hash, expiry any) error {
	if tx == nil || a.s.DB == nil {
		return module.ErrPermissionDenied
	}
	if action == "require" {
		if done, err := a.consumeTicket(ctx, tx, m); done {
			return err
		}
	}
	var txid int64
	var isolation string
	if err := tx.QueryRow(ctx, `SELECT txid_current(), current_setting('transaction_isolation')`).Scan(&txid, &isolation); err != nil {
		return err
	}
	if isolation != "read committed" { // as for human_tx: a snapshot taken before the proof insert could never see it
		return fmt.Errorf("%w (got %s)", ErrMachineTxIsolation, isolation)
	}
	proof := uuid.New()
	var ticket *uuid.UUID
	if m.ticket != nil && m.ticket.used.CompareAndSwap(false, true) {
		ticket = &m.ticket.id // not sent on this transaction: replaced by the transaction-bound proof below
	}
	_, err := a.s.DB.Exec(ctx, `WITH unused AS (DELETE FROM core.machine_tx_proofs WHERE id = $15 AND transaction_id IS NULL)
 INSERT INTO core.machine_tx_proofs
 (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,token_hash,credential_expiry,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,clock_timestamp()+interval '15 seconds')`,
		proof, a.plugin, txid, action, m.RunnerID, m.ServiceAccountID, m.Scope.Kind, m.Scope.ID, m.Env, m.Protocol, m.Generation, human, hash, expiry, ticket)
	if err != nil {
		return err
	}
	var runner uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, pgx.QueryExecModeExec, proof).Scan(&runner); err != nil {
		// A refused proof may stay unconsumed: remove it now rather than at expiry (SKIP LOCKED, never wait on tx).
		a.s.dropMachineProof(ctx, proof)
		if human == nil { // an enrollment maps the error through its human grant (audit, WK401)
			return machineGateError(err)
		}
		return err
	}
	if runner != m.RunnerID {
		return module.ErrPermissionDenied
	}
	return nil
}

// consumeTicket sends the request ticket to core_api.machine_require when tx is a transaction the host opened for the
// plugin (hosttx) and the ticket is unused and fresh: one statement on the plugin transaction, nothing on the host
// pool. done is false when the ticket path does not apply; consume then writes a transaction-bound proof.
func (a machineAdapter) consumeTicket(ctx context.Context, tx pgx.Tx, m machineRequest) (done bool, err error) {
	t := m.ticket
	if t == nil || time.Since(t.at) > machineTicketAge || !t.used.CompareAndSwap(false, true) {
		return false, nil
	}
	// Deleted as soon as the transaction ends without a commit: a refusal, a later error, a rollback. Registered first,
	// so the ticket is never sent on a transaction whose end the host does not see.
	if !hosttx.OnAbort(tx, func() { a.s.dropMachineProof(ctx, t.id) }) {
		t.used.Store(false) // not a host transaction: the ticket stays for a transaction-bound proof (or release)
		return false, nil
	}
	var runner uuid.UUID
	// Always a bound parameter, whatever db.query_exec_mode the plugin pool uses: under the simple protocol pgx would
	// write the id into the statement text, which other sessions of the plugin role can read in pg_stat_activity.
	if err := tx.QueryRow(ctx, machineRequireTicketSQL, pgx.QueryExecModeExec, t.id).Scan(&runner); err != nil {
		return true, machineGateError(err)
	}
	if runner != m.RunnerID {
		return true, module.ErrPermissionDenied
	}
	return true, nil
}

// machineRequireTicketSQL consumes a request ticket in the plugin transaction (consumeTicket).
const machineRequireTicketSQL = `SELECT core_api.machine_require($1)`

// machineGateError maps a machine_require error: the isolation refusal (202612291000) to ErrMachineTxIsolation, the
// rest as gateError.
func machineGateError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "25004" { // inappropriate_isolation_level_for_branch_transaction
		return fmt.Errorf("%w (got %s)", ErrMachineTxIsolation, pe.Detail)
	}
	return gateError(err)
}

// dropMachineProof removes a rejected machine proof at once, like dropProof for human proofs.
func (s *Service) dropMachineProof(ctx context.Context, id uuid.UUID) {
	if _, err := s.DB.Exec(context.WithoutCancel(ctx), `DELETE FROM core.machine_tx_proofs p USING (
		SELECT id FROM core.machine_tx_proofs WHERE id = $1 FOR UPDATE SKIP LOCKED) x WHERE p.id = x.id`, id); err != nil {
		s.Log.Warn("machine_tx proof cleanup failed", "err", err)
	}
}

// CleanupMachineProofs deletes expired machine proofs in bounded batches, like CleanupHumanProofs.
func (s *Service) CleanupMachineProofs(ctx context.Context) (int64, error) {
	return s.cleanupExpired(ctx, `WITH expired AS (
			SELECT id FROM core.machine_tx_proofs WHERE expires_at <= clock_timestamp()
			ORDER BY expires_at LIMIT $1 FOR UPDATE SKIP LOCKED
		) DELETE FROM core.machine_tx_proofs p USING expired e WHERE p.id = e.id`)
}
