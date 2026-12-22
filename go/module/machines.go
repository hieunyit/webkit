package module

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MachineIntent names the locked target. The host derives identity from the
// dedicated credential and verified client certificate on a MachineOnly POST.
type MachineIntent struct {
	Permission    string
	RunnerID      uuid.UUID
	Scope         ScopeRef
	Env, Protocol string
}

type MachineRef struct {
	RunnerID, ServiceAccountID uuid.UUID
	Scope                      ScopeRef
	Env                        string
	Generation                 int64
}

// EnrollmentIntent requires an elevated cookie session with <plugin>:manage
// on the exact scope. The account must already exist in IAM.
type EnrollmentIntent struct {
	Human                      HumanIntent
	RunnerID, ServiceAccountID uuid.UUID
	Env, Protocol              string
}

type EnrollmentRef struct {
	Token      string // disclose once after commit, never log or persist
	ExpiresAt  time.Time
	Generation int64
}

// Machines provides transaction-bound checks for isolated plugins. Call the
// relevant method as the final gate in Deps.Tx.WithTx and propagate any error.
type Machines interface {
	RequireInTx(context.Context, pgx.Tx, MachineIntent) (MachineRef, error)
	CreateEnrollmentInTx(context.Context, pgx.Tx, EnrollmentIntent) (EnrollmentRef, error)
	RevokeInTx(context.Context, pgx.Tx, EnrollmentIntent) error
}
