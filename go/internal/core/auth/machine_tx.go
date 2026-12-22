package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/module"
)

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
	// Restrict all subsequent RBAC calls to this permission and scope.
	ctx = WithToken(ctx, &TokenInfo{OwnerType: OwnerServiceAccount, OwnerID: m.ServiceAccountID, Permissions: []string{permission}, ScopeModule: id, ScopeID: &m.Scope.ID})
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
		return module.MachineRef{}, module.ErrPermissionDenied
	}
	if err := a.consume(ctx, tx, "require", m, nil, nil, nil); err != nil {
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

func (a machineAdapter) consume(ctx context.Context, tx pgx.Tx, action string, m machineRequest, human, hash, expiry any) error {
	if tx == nil || a.s.DB == nil {
		return module.ErrPermissionDenied
	}
	var txid int64
	if err := tx.QueryRow(ctx, `SELECT txid_current()`).Scan(&txid); err != nil {
		return err
	}
	proof := uuid.New()
	_, err := a.s.DB.Exec(ctx, `INSERT INTO core.machine_tx_proofs
 (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,token_hash,credential_expiry,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,clock_timestamp()+interval '15 seconds')`,
		proof, a.plugin, txid, action, m.RunnerID, m.ServiceAccountID, m.Scope.Kind, m.Scope.ID, m.Env, m.Protocol, m.Generation, human, hash, expiry)
	if err != nil {
		return err
	}
	var runner uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, proof).Scan(&runner); err != nil {
		if human == nil { // an enrollment maps the error through its human grant (audit, WK401)
			return gateError(err)
		}
		return err
	}
	if runner != m.RunnerID {
		return module.ErrPermissionDenied
	}
	return nil
}

// CleanupMachineProofs deletes expired machine proofs in bounded batches, like CleanupHumanProofs.
func (s *Service) CleanupMachineProofs(ctx context.Context) (int64, error) {
	return s.cleanupExpired(ctx, `WITH expired AS (
			SELECT id FROM core.machine_tx_proofs WHERE expires_at <= clock_timestamp()
			ORDER BY expires_at LIMIT $1 FOR UPDATE SKIP LOCKED
		) DELETE FROM core.machine_tx_proofs p USING expired e WHERE p.id = e.id`)
}
