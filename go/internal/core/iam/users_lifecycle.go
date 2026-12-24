package iam

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
)

// POST /users/{user_id}:lock (IAM-03, IAM-09, AUTH-13)
func (s *Service) handleLockUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if actor.SubjectType == "user" && actor.ID == id {
		httpx.Fail(w, r, apierr.New("self_action_forbidden"))
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/reason", "required", "A reason is required")))
		return
	}

	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockUserStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		if st != "active" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT2 R2-S1
			return err
		}
		if err := q.LockUser(r.Context(), store.LockUserParams{ID: id, Reason: &in.Reason}); err != nil {
			return err
		}
		if err := s.auth().VoidOneTimeTokens(r.Context(), tx, id); err != nil {
			return err
		}
		if _, err := s.auth().RevokeUserSessions(r.Context(), tx, id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.locked",
			TargetType: "user",
			TargetID:   id,
			Reason:     in.Reason,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:unlock (IAM-03)
func (s *Service) handleUnlockUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct{}
	if err := decodeOptionalJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockUserStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		if st != "locked" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT4 #1: locked super admin
			return err
		}
		if err := q.UnlockUser(r.Context(), id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.unlocked",
			TargetType: "user",
			TargetID:   id,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// stripUserAccessTx removes every role binding and group membership of userID, auditing each item (IAM-03).
func (s *Service) stripUserAccessTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	q := store.New(tx)
	dbs, err := q.DeleteUserBindings(ctx, userID)
	if err != nil {
		return err
	}
	for _, d := range dbs {
		if err := s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "role_binding.deleted",
			TargetType: "role_binding",
			TargetID:   d.ID,
			Changes:    map[string]any{"user_id": userID, "role_id": d.RoleID, "scope_module": d.ScopeModule, "scope_kind": d.ScopeKind, "scope_id": d.ScopeID, "cause": "user_disabled"},
		}); err != nil {
			return err
		}
	}

	dms, err := q.DeleteUserGroupMemberships(ctx, userID)
	if err != nil {
		return err
	}
	for _, d := range dms {
		if err := s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "group.member_removed",
			TargetType: "group",
			TargetID:   d.GroupID,
			Changes:    map[string]any{"user_id": userID, "source": d.Source, "cause": "user_disabled"},
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) disableUserTx(ctx context.Context, id uuid.UUID, reason string, transferTo *uuid.UUID, pre func(pgx.Tx) error) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		if pre != nil {
			if err := pre(tx); err != nil {
				return err
			}
		}
		return s.disableUserIn(ctx, tx, id, reason, transferTo, &audit.Deferred{})
	})
}

// disableUserIn is the body of :disable inside a transaction the caller owns (also used by :batchDisable).
// A user never disables itself (self_action_forbidden); a super admin target needs a super admin (EXT2 R2-S1).
// A single disable owns a buffer. Batch disables pass nil because the batch already buffers across objects.
func (s *Service) disableUserIn(ctx context.Context, tx pgx.Tx, id uuid.UUID, reason string, transferTo *uuid.UUID, audits *audit.Deferred) error {
	eventCtx := ctx // publishing after Flush must not inherit the local audit buffer
	if audits != nil {
		ctx = audit.WithDeferred(ctx, audits)
	}
	if actor, _ := module.ActorFrom(ctx); actor.SubjectType == "user" && actor.ID == id {
		return apierr.New("self_action_forbidden")
	}
	q := store.New(tx)
	st, err := q.LockUserStatus(ctx, id)
	if err != nil {
		return db.NotFound(err)
	}
	if st == "disabled" {
		return apierr.New("invalid_state_transition")
	}
	if err := s.checkSuperAdminTarget(ctx, tx, id); err != nil { // EXT2 R2-S1
		return err
	}
	if transferTo != nil {
		if *transferTo == id {
			return apierr.Validation(apierr.Field("/transfer_to_user_id", "invalid_format", "Cannot transfer ownership to the user being disabled"))
		}
		targetStatus, err := q.GetUserStatus(ctx, *transferTo)
		if err != nil {
			if db.IsNoRows(err) {
				return apierr.Validation(apierr.Field("/transfer_to_user_id", "not_found_reference", "Transfer target user not found"))
			}
			return err
		}
		if targetStatus != "active" {
			return apierr.Validation(apierr.Field("/transfer_to_user_id", "invalid_format", "Transfer target user must be active"))
		}
		// Transfer owned service accounts.
		moved, err := q.TransferServiceAccounts(ctx, store.TransferServiceAccountsParams{FromUserID: id, ToUserID: *transferTo})
		if err != nil {
			return err
		}
		if moved > 0 {
			if err := s.auditInTx(ctx, tx, module.AuditEntry{
				Action:     "user.ownership_transferred",
				TargetType: "user",
				TargetID:   id,
				Changes:    map[string]any{"kind": "service_account", "module": "iam", "to_user_id": *transferTo, "count": moved},
			}); err != nil {
				return err
			}
		}
		// Transfer module-owned objects via OwnershipProvider (IAM-04).
		for _, oe := range s.getOwnershipProviders() {
			var n int
			var err error
			if _, isPlugin := s.pluginRunner(oe.Module); isPlugin {
				// P5: a plugin's rows belong to its own login role; the transfer runs on its pool, via the outbox.
				if s.Jobs == nil {
					return errors.New("iam: plugin ownership transfer needs the job queue")
				}
				// The count is informative (audit); a plugin that cannot count right now (failed, pool down) still gets
				// the job, which retries until the plugin can move its rows.
				if n, err = s.countOwned(ctx, oe, id); err != nil {
					s.Log.Warn("ownership count of a plugin failed; transfer queued anyway", "plugin", oe.Module, "err", err)
					n = 0
				}
				err = s.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name: JobTransferPlugin, Payload: map[string]any{
					"module": oe.Module, "kind": oe.Provider.Kind(), "from_user_id": id, "to_user_id": *transferTo}})
			} else {
				n, err = oe.Provider.Transfer(ctx, tx, id, *transferTo)
			}
			if err != nil {
				return err
			}
			if n > 0 {
				if err := s.auditInTx(ctx, tx, module.AuditEntry{
					Action:     "user.ownership_transferred",
					TargetType: "user",
					TargetID:   id,
					Changes:    map[string]any{"kind": oe.Provider.Kind(), "module": oe.Module, "to_user_id": *transferTo, "count": n},
				}); err != nil {
					return err
				}
			}
		}
	}

	// Revoke sessions, tokens, invitations.
	if _, err := s.auth().RevokeUserSessions(ctx, tx, id); err != nil {
		return err
	}
	if err := s.auth().RevokeOwnerTokens(ctx, tx, auth.OwnerUser, id); err != nil {
		return err
	}
	if err := s.auth().VoidOneTimeTokens(ctx, tx, id); err != nil {
		return err
	}

	// Strip bindings & group memberships (auditing each).
	if err := s.stripUserAccessTx(ctx, tx, id); err != nil {
		return err
	}

	if err := q.DisableUser(ctx, store.DisableUserParams{ID: id, Reason: &reason}); err != nil {
		return err
	}
	if err := s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "user.disabled",
		TargetType: "user",
		TargetID:   id,
		Reason:     reason,
		Changes:    map[string]any{"transfer_to_user_id": transferTo},
	}); err != nil {
		return err
	}
	// Prepare transfers and access removals before locking the chain head. Keep audit.recorded
	// ahead of user.disabled in the outbox, in the same transaction.
	if audits != nil {
		if err := audits.Flush(tx); err != nil {
			return err
		}
	}
	if s.Events != nil {
		if err := s.Events.Publish(eventCtx, tx, "core.user.disabled", map[string]any{"user_id": id, "transfer_to_user_id": transferTo}); err != nil {
			return err
		}
	}
	return nil
}

// POST /users/{user_id}:disable (IAM-03, IAM-04, IAM-09)
func (s *Service) handleDisableUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if actor.SubjectType == "user" && actor.ID == id {
		httpx.Fail(w, r, apierr.New("self_action_forbidden"))
		return
	}
	var in struct {
		Reason           string     `json:"reason"`
		TransferToUserID *uuid.UUID `json:"transfer_to_user_id"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/reason", "required", "A reason is required")))
		return
	}
	if err := s.disableUserTx(r.Context(), id, in.Reason, in.TransferToUserID, func(tx pgx.Tx) error { return s.ifMatchTx(r, tx, "users", id) }); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// enableUserIn is the body of :enable inside a transaction the caller owns (also :batchEnable).
func (s *Service) enableUserIn(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	q := store.New(tx)
	st, err := q.LockUserStatus(ctx, id)
	if err != nil {
		return db.NotFound(err)
	}
	if st != "disabled" {
		return apierr.New("invalid_state_transition")
	}
	// EXT M7 / PRIV-04: anonymization is irreversible; an anonymized account is never re-enabled.
	if anon, err := q.UserIsAnonymized(ctx, id); err != nil {
		return err
	} else if anon {
		return apierr.New("invalid_state_transition").WithDetail("An anonymized user cannot be re-enabled")
	}
	if err := q.EnableUser(ctx, id); err != nil {
		return err
	}
	return s.auditInTx(ctx, tx, module.AuditEntry{Action: "user.enabled", TargetType: "user", TargetID: id})
}

// POST /users/{user_id}:enable (IAM-03)
func (s *Service) handleEnableUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct{}
	if err := decodeOptionalJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		return s.enableUserIn(r.Context(), tx, id)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}
