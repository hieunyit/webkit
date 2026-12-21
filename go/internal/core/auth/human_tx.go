package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/module"
)

const humanProofTTL = "15 seconds"

// HumanForPlugin returns the host-owned adapter bound to one plugin. A plugin cannot choose a different plugin id.
func (s *Service) HumanForPlugin(pluginID string) module.Human {
	return module.HumanFunc(func(ctx context.Context, tx pgx.Tx, intent module.HumanIntent) (module.HumanRef, error) {
		return s.requireHumanInTx(ctx, tx, pluginID, intent)
	})
}

func (s *Service) requireHumanInTx(ctx context.Context, tx pgx.Tx, pluginID string, intent module.HumanIntent) (module.HumanRef, error) {
	deny := func() (module.HumanRef, error) { return module.HumanRef{}, module.ErrPermissionDenied }
	if s == nil || s.DB == nil || tx == nil || pluginID == "" || intent.Permission == "" {
		return deny()
	}
	if intent.Scope != nil && (intent.Scope.Module != pluginID || intent.Scope.Kind == "" || intent.Scope.ID == uuid.Nil) {
		return deny()
	}
	actor, trusted := actorctx.From(ctx)
	session, hasSession := SessionFrom(ctx)
	request, hasRequest := requestFrom(ctx)
	routePlugin, hasPluginRoute := module.PluginRequestFrom(ctx)
	_, bearer := TokenFrom(ctx)
	if !trusted || !hasSession || !hasRequest || bearer || actor.SubjectType != "user" || actor.ID == uuid.Nil ||
		actor.SessionID == uuid.Nil || session.State != StateActive || session.UserID != actor.ID ||
		uuidFromHash(session.IDHash) != actor.SessionID || !isUnsafe(request.method) ||
		!hasPluginRoute || routePlugin != pluginID {
		return deny()
	}

	// The proof is bound to PostgreSQL's transaction id, plugin, user, exact cookie session and intent. The SQL
	// security-definer function consumes it in tx and locks the session and effective RBAC rows until commit.
	var txID int64
	if err := tx.QueryRow(ctx, `SELECT txid_current()`).Scan(&txID); err != nil {
		return module.HumanRef{}, err
	}
	proofID := uuid.New()
	var scopeModule any
	var scopeKind any
	var scopeID any
	if intent.Scope != nil {
		scopeModule, scopeKind, scopeID = intent.Scope.Module, intent.Scope.Kind, intent.Scope.ID
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO core.human_tx_proofs
		(id, plugin_id, transaction_id, user_id, session_id_hash, permission, scope_module, scope_kind, scope_id, require_elevated, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,clock_timestamp()+$11::interval)`,
		proofID, pluginID, txID, actor.ID, session.IDHash, intent.Permission, scopeModule, scopeKind, scopeID, intent.RequireElevated, humanProofTTL)
	if err != nil {
		return module.HumanRef{}, err
	}
	var userID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT core_api.human_require($1)`, proofID).Scan(&userID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return deny()
		}
		return module.HumanRef{}, err
	}
	if userID != actor.ID {
		return deny()
	}
	return module.HumanRef{UserID: userID, SessionID: actor.SessionID}, nil
}
