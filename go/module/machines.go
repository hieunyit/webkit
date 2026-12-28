package module

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MachineIntent names the locked target. The host derives identity from the
// dedicated credential and verified client certificate on a MachineOnly POST.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type MachineIntent struct {
	Permission    string
	RunnerID      uuid.UUID
	Scope         ScopeRef
	Env, Protocol string
}

// MachineRef is the verified machine identity that Machines.RequireInTx returns.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type MachineRef struct {
	RunnerID   uuid.UUID
	Scope      ScopeRef
	Env        string
	Generation int64
}

// EnrollmentIntent enrolls or revokes a runner on Human.Scope. Human must ask for <plugin>:manage on exactly that
// scope with RequireElevated (elevation is asked only when the deployment turns policies.step_up on). The core then
// manages the runner's identity: it holds exactly <plugin>:runner on that scope, without a service account or a role
// binding, until the plugin revokes it, it expires, or the operator disables the plugin. A runner id stays bound to
// its first scope, env and protocol.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type EnrollmentIntent struct {
	Human         HumanIntent
	RunnerID      uuid.UUID
	Env, Protocol string
}

// EnrollmentRef is the one-time enrollment result of Machines.CreateEnrollmentInTx.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type EnrollmentRef struct {
	Token      string // disclose once after commit, never log or persist
	ExpiresAt  time.Time
	Generation int64
}

// Machines provides transaction-bound checks for isolated plugins. Call the
// relevant method as the final gate in Deps.Tx.WithTx and propagate any error.
// Call it on the transaction Deps.Tx.WithTx passed in, not inside a savepoint
// (tx.Begin or SQL SAVEPOINT) that may be rolled back: rolling back that
// savepoint undoes the check, including the locks it took, so the rest of the
// transaction is no longer ordered against a revocation.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type Machines interface {
	RequireInTx(context.Context, pgx.Tx, MachineIntent) (MachineRef, error)
	CreateEnrollmentInTx(context.Context, pgx.Tx, EnrollmentIntent) (EnrollmentRef, error)
	RevokeInTx(context.Context, pgx.Tx, EnrollmentIntent) error
}
