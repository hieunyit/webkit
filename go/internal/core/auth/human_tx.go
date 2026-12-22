package auth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/module"
)

const humanProofTTL = "15 seconds"

// Audit actions of the human_tx contract. They are recorded after the request (flushHumanAudit), never inside the
// plugin transaction: that transaction may hold the audit chain lock, and a second connection waiting for it would
// wait for a transaction that waits for us.
const (
	AuditHumanTxAuthorized = "auth.human_tx_authorized"
	AuditHumanTxDenied     = "auth.human_tx_denied"
)

// ErrHumanTxIsolation: RequireInTx runs only in a READ COMMITTED transaction. A REPEATABLE READ or SERIALIZABLE
// snapshot is taken before the host inserts the proof on another connection, so the proof could never be seen.
var ErrHumanTxIsolation = errors.New("human_tx: the plugin transaction must use READ COMMITTED isolation")

// maxHumanAuditPerRequest bounds the audit entries one request can queue (a plugin may call RequireInTx in a loop).
const maxHumanAuditPerRequest = 16

// humanAuditLog collects the human_tx outcomes of one request; the auth middleware records them after the handler.
type humanAuditLog struct {
	mu      sync.Mutex
	entries []humanAuditEntry
	dropped int
}

type humanAuditEntry struct {
	result string
	entry  module.AuditEntry
}

func (l *humanAuditLog) add(result string, e module.AuditEntry) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= maxHumanAuditPerRequest {
		l.dropped++
		return
	}
	l.entries = append(l.entries, humanAuditEntry{result: result, entry: e})
}

func (l *humanAuditLog) take() ([]humanAuditEntry, int) {
	if l == nil {
		return nil, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out, dropped := l.entries, l.dropped
	l.entries, l.dropped = nil, 0
	return out, dropped
}

// flushHumanAudit records the queued human_tx outcomes of the request in ctx, each in its own transaction.
func (s *Service) flushHumanAudit(ctx context.Context) {
	r, ok := requestFrom(ctx)
	if !ok {
		return
	}
	entries, dropped := r.human.take()
	if dropped > 0 {
		s.Log.Warn("human_tx audit entries dropped", "count", dropped)
	}
	rec, ok := s.Audit.(interface {
		RecordOutcome(ctx context.Context, result string, e module.AuditEntry) error
	})
	if !ok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	for _, e := range entries {
		if err := rec.RecordOutcome(ctx, e.result, e.entry); err != nil {
			s.Log.Error("human_tx audit failed", "action", e.entry.Action, "err", err)
		}
	}
}

// HumanForPlugin returns the host-owned adapter bound to one plugin. A plugin cannot choose a different plugin id.
// authz is the host permission check: it rejects a caller without the permission before any proof row is written
// (the SQL function stays the authority). nil denies every call.
func (s *Service) HumanForPlugin(pluginID string, authz module.Authz) module.Human {
	return module.HumanFunc(func(ctx context.Context, tx pgx.Tx, intent module.HumanIntent) (module.HumanRef, error) {
		return s.requireHumanInTx(ctx, tx, pluginID, authz, intent)
	})
}

func (s *Service) requireHumanInTx(ctx context.Context, tx pgx.Tx, pluginID string, authz module.Authz, intent module.HumanIntent) (module.HumanRef, error) {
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
	// From here the caller is an identified cookie-session user: every refusal is logged and audited.
	refuse := func(reason string) (module.HumanRef, error) {
		s.Log.Warn("human_tx denied", "plugin", pluginID, "permission", intent.Permission, "user_id", actor.ID, "reason", reason)
		request.human.add("denied", humanAudit(AuditHumanTxDenied, pluginID, intent, reason))
		return deny()
	}

	// Host pre-check (finding 1): a caller without the permission or the elevation never writes a proof row.
	if authz == nil {
		return refuse("permission")
	}
	if err := authz.Check(ctx, intent.Permission, intent.Scope); err != nil {
		if errors.Is(err, module.ErrPermissionDenied) {
			return refuse("permission")
		}
		return module.HumanRef{}, err
	}
	if intent.RequireElevated && !session.Elevated(s.now()) {
		return refuse("not_elevated")
	}

	// The proof is bound to PostgreSQL's transaction id, plugin, user, exact cookie session and intent. The SQL
	// security-definer function consumes it in tx and locks the session and effective RBAC rows until commit.
	var txID int64
	var isolation string
	if err := tx.QueryRow(ctx, `SELECT txid_current(), current_setting('transaction_isolation')`).Scan(&txID, &isolation); err != nil {
		return module.HumanRef{}, err
	}
	if isolation != "read committed" {
		return module.HumanRef{}, fmt.Errorf("%w (got %s)", ErrHumanTxIsolation, isolation)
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
	s.Log.Debug("human_tx proof issued", "plugin", pluginID, "permission", intent.Permission, "user_id", actor.ID)
	var userID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT core_api.human_require($1)`, proofID).Scan(&userID); err != nil {
		// The function locks the proof only when it consumes it, so a refused proof is unlocked: remove it now
		// rather than at expiry. SKIP LOCKED: never wait on the plugin transaction we are part of.
		s.dropProof(ctx, proofID)
		var pe *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pe) && pe.Code == "42501") {
			return refuse("database")
		}
		return module.HumanRef{}, err
	}
	if userID != actor.ID {
		return refuse("database")
	}
	s.Log.Info("human_tx authorized", "plugin", pluginID, "permission", intent.Permission, "user_id", actor.ID)
	request.human.add("success", humanAudit(AuditHumanTxAuthorized, pluginID, intent, ""))
	return module.HumanRef{UserID: userID, SessionID: actor.SessionID}, nil
}

func humanAudit(action, pluginID string, intent module.HumanIntent, reason string) module.AuditEntry {
	changes := map[string]any{"plugin": pluginID, "permission": intent.Permission, "require_elevated": intent.RequireElevated}
	if reason != "" {
		changes["reason"] = reason
	}
	return module.AuditEntry{Action: action, TargetType: "plugin", Scope: intent.Scope, Changes: changes}
}

func (s *Service) dropProof(ctx context.Context, id uuid.UUID) {
	if _, err := s.DB.Exec(context.WithoutCancel(ctx), `DELETE FROM core.human_tx_proofs p USING (
		SELECT id FROM core.human_tx_proofs WHERE id = $1 FOR UPDATE SKIP LOCKED) x WHERE p.id = x.id`, id); err != nil {
		s.Log.Warn("human_tx proof cleanup failed", "err", err)
	}
}

// Expired-proof cleanup: batches of humanProofBatch rows until none is left or the run budget is spent.
const (
	humanProofBatch  = 1000
	humanProofBudget = 30 * time.Second
)

// CleanupHumanProofs deletes every expired proof (rolled-back transactions leave theirs until expiry). It loops in
// bounded batches until a batch comes back short or humanProofBudget is spent; it returns the rows removed.
func (s *Service) CleanupHumanProofs(ctx context.Context) (int64, error) {
	if s == nil || s.DB == nil {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, humanProofBudget)
	defer cancel()
	var total int64
	for {
		t, err := s.DB.Exec(ctx, `WITH expired AS (
			SELECT id FROM core.human_tx_proofs WHERE expires_at <= clock_timestamp()
			ORDER BY expires_at LIMIT $1 FOR UPDATE SKIP LOCKED
		) DELETE FROM core.human_tx_proofs p USING expired e WHERE p.id = e.id`, humanProofBatch)
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return total, nil // budget spent: the next run continues
			}
			return total, err
		}
		total += t.RowsAffected()
		if t.RowsAffected() < humanProofBatch {
			return total, nil
		}
	}
}
