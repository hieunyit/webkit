package iam

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
)

// POST /users/{user_id}:resetMfa (AUTH-11, requires elevated session)
func (s *Service) handleResetMFA(w http.ResponseWriter, r *http.Request) {
	if err := s.auth().RequireElevated(r.Context()); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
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
	var email, tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		var err error
		if email, err = store.New(tx).LockUserEmail(r.Context(), id); err != nil {
			return db.NotFound(err)
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT M3
			return err
		}
		var e error
		tok, e = s.auth().ResetMFA(r.Context(), tx, id)
		if e != nil {
			return e
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.mfa_reset",
			TargetType: "user",
			TargetID:   id,
			Reason:     in.Reason,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpMFAResetMail, id, email, "auth.mfa_reset", "/reactivate", tok)
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:sendPasswordReset
func (s *Service) handleSendPasswordReset(w http.ResponseWriter, r *http.Request) {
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
	var email, tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		// O1 C: the spec declares If-Match (412/428) for every custom method on a user; compared on the locked row.
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		row, err := store.New(tx).GetUserEmailStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		email = row.Email
		if row.Status != "active" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTargetOthers(r.Context(), tx, id); err != nil { // EXT3: user:manage vs super admin
			return err
		}
		var e error
		tok, e = s.auth().IssuePasswordReset(r.Context(), tx, id)
		if e != nil {
			return e
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.password_reset_sent",
			TargetType: "user",
			TargetID:   id,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpPasswordResetMail, id, email, "auth.password_reset", "/reset", tok)
	w.WriteHeader(http.StatusAccepted)
}
