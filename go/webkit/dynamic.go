package webkit

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Hand-written SQL of the bootstrap CLI (create-admin, reset-mfa), kept in this one file per docs/en/CONVENTIONS.md.
//
// Why not sqlc: these statements belong to no component. The users table is owned by iam and role_bindings by rbac, while
// package webkit is the wiring layer (it has no store/ of its own and must not import the components' internal stores).
// They run once per operator command, in the caller's transaction, so no query reuse or type generation is needed.

// userIDByEmail returns the id of the user with this (lower-case) email; pgx.ErrNoRows when absent.
func userIDByEmail(ctx context.Context, tx pgx.Tx, email string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM core.users WHERE email=$1`, email).Scan(&id)
	return id, err
}

// insertInvitedSuperAdmin creates the first admin (status invited, is_super_admin) and binds the super_admin role globally.
func insertInvitedSuperAdmin(ctx context.Context, tx pgx.Tx, id, bindingID uuid.UUID, email, name, locale string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO core.users(id,email,name,status,is_super_admin,locale) VALUES($1,$2,$3,'invited',true,$4)`,
		id, email, name, locale); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id)
		SELECT $1,'user',$2,id FROM core.roles WHERE code='super_admin'`, bindingID, id)
	return err
}
