package iam

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// AuthOps abstracts A2 (go/internal/core/auth) operations needed by IAM: sessions, invitations, MFA reset,
// password reset, elevated session checks, and service-account API tokens.
type AuthOps interface {
	RequireElevated(ctx context.Context) error
	IssueInvitation(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error)
	SendLink(ctx context.Context, to, template, path, token string) error
	ResetMFA(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error)
	IssuePasswordReset(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error)
	RevokeUserSessions(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (int64, error)
	// VoidOneTimeTokens voids the user's unused invitation, reset, reactivation and email change links.
	VoidOneTimeTokens(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error
	RevokeOwnerTokens(ctx context.Context, tx pgx.Tx, ownerType string, ownerID uuid.UUID) error
	IssueServiceAccountToken(ctx context.Context, tx pgx.Tx, p auth.IssueTokenParams) (string, *auth.APIToken, error)
	ListServiceAccountTokens(ctx context.Context, saID uuid.UUID) ([]auth.APIToken, error)
	RevokeServiceAccountToken(ctx context.Context, tx pgx.Tx, saID, tokenID uuid.UUID) error
}

// batchInvitationIssuer is optionally implemented by an AuthOps to issue the invitations of POST /users:batchInvite in
// one statement (P3b). Without it each user gets IssueInvitation.
type batchInvitationIssuer interface {
	IssueInvitations(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) ([]string, error)
}

// issueInvitations uses batchInvitationIssuer when ops has it, else one IssueInvitation per user.
func issueInvitations(ctx context.Context, ops AuthOps, tx pgx.Tx, userIDs []uuid.UUID) ([]string, error) {
	if b, ok := ops.(batchInvitationIssuer); ok {
		return b.IssueInvitations(ctx, tx, userIDs)
	}
	toks := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		tok, err := ops.IssueInvitation(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		toks = append(toks, tok)
	}
	return toks, nil
}

// authServiceAdapter wraps A2's *auth.Service to implement AuthOps.
type authServiceAdapter struct {
	svc *auth.Service
}

func NewAuthServiceAdapter(s *auth.Service) AuthOps {
	return &authServiceAdapter{svc: s}
}

func (a *authServiceAdapter) RequireElevated(ctx context.Context) error {
	return a.svc.RequireElevated(ctx)
}

func (a *authServiceAdapter) IssueInvitation(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	return a.svc.IssueInvitation(ctx, tx, userID)
}

func (a *authServiceAdapter) IssueInvitations(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) ([]string, error) {
	return a.svc.IssueInvitations(ctx, tx, userIDs)
}

func (a *authServiceAdapter) SendLink(ctx context.Context, to, template, path, token string) error {
	return a.svc.SendLink(ctx, to, template, path, token)
}

func (a *authServiceAdapter) ResetMFA(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	return a.svc.ResetMFA(ctx, tx, userID)
}

func (a *authServiceAdapter) IssuePasswordReset(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	return issuePasswordReset(ctx, tx, userID, a.svc.Clock.Now())
}

// issuePasswordReset stores a 30-minute reset token for userID and returns the raw token.
func issuePasswordReset(ctx context.Context, tx pgx.Tx, userID uuid.UUID, now time.Time) (string, error) {
	tok := auth.RandomToken(32)
	err := store.New(tx).InsertPasswordReset(ctx, store.InsertPasswordResetParams{
		UserID: userID, Kind: "reset", TokenHash: auth.HashToken(tok), ExpiresAt: now.Add(30 * time.Minute),
	})
	return tok, err
}

func (a *authServiceAdapter) RevokeUserSessions(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (int64, error) {
	return a.svc.RevokeUserSessions(ctx, tx, userID, nil)
}

func (a *authServiceAdapter) VoidOneTimeTokens(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	return a.svc.VoidOneTimeTokens(ctx, tx, userID)
}

func (a *authServiceAdapter) RevokeOwnerTokens(ctx context.Context, tx pgx.Tx, ownerType string, ownerID uuid.UUID) error {
	return a.svc.RevokeOwnerTokens(ctx, tx, ownerType, ownerID)
}

func (a *authServiceAdapter) IssueServiceAccountToken(ctx context.Context, tx pgx.Tx, p auth.IssueTokenParams) (string, *auth.APIToken, error) {
	p.OwnerType = auth.OwnerServiceAccount
	return a.svc.IssueToken(ctx, tx, p)
}

func (a *authServiceAdapter) ListServiceAccountTokens(ctx context.Context, saID uuid.UUID) ([]auth.APIToken, error) {
	return a.svc.ListTokens(ctx, auth.OwnerServiceAccount, saID)
}

func (a *authServiceAdapter) RevokeServiceAccountToken(ctx context.Context, tx pgx.Tx, saID, tokenID uuid.UUID) error {
	return a.svc.RevokeToken(ctx, tx, auth.OwnerServiceAccount, saID, tokenID)
}

// defaultAuthOps provides a DB-backed fallback when *auth.Service is not explicitly injected.
type defaultAuthOps struct {
	db          *pgxpool.Pool
	now         func() time.Time
	tokenPrefix string
	saMaxDays   int // policies.sa_token_max_days (0 -> auth.MaxSATokenDays)
}

func (d *defaultAuthOps) RequireElevated(ctx context.Context) error {
	sess, ok := auth.SessionFrom(ctx)
	if !ok || sess.State != auth.StateActive || !sess.Elevated(d.now()) {
		return apierr.New("reauthentication_required")
	}
	return nil
}

func (d *defaultAuthOps) IssueInvitation(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	tok := auth.RandomToken(32)
	q := store.New(tx)
	if err := q.RevokeInvitations(ctx, userID); err != nil {
		return "", err
	}
	err := q.InsertInvitation(ctx, store.InsertInvitationParams{UserID: userID, TokenHash: auth.HashToken(tok), ExpiresAt: d.now().Add(72 * time.Hour)})
	return tok, err
}

func (d *defaultAuthOps) SendLink(context.Context, string, string, string, string) error { return nil }

func (d *defaultAuthOps) ResetMFA(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	q := store.New(tx)
	if err := q.DeleteUserMFAFactors(ctx, userID); err != nil {
		return "", err
	}
	if err := q.DeleteUserRecoveryCodes(ctx, userID); err != nil {
		return "", err
	}
	if err := q.DeleteUserCredentials(ctx, userID); err != nil {
		return "", err
	}
	if _, err := q.DeleteSessionsOfUser(ctx, userID); err != nil {
		return "", err
	}
	tok := auth.RandomToken(32)
	err := q.InsertPasswordReset(ctx, store.InsertPasswordResetParams{
		UserID: userID, Kind: "reactivate", TokenHash: auth.HashToken(tok), ExpiresAt: d.now().Add(24 * time.Hour),
	})
	return tok, err
}

func (d *defaultAuthOps) IssuePasswordReset(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	return issuePasswordReset(ctx, tx, userID, d.now())
}

func (d *defaultAuthOps) RevokeUserSessions(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (int64, error) {
	return store.New(tx).DeleteSessionsOfUser(ctx, userID)
}

func (d *defaultAuthOps) VoidOneTimeTokens(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	q := store.New(tx)
	if err := q.RevokeInvitations(ctx, userID); err != nil {
		return err
	}
	if err := q.DeleteOpenPasswordResets(ctx, userID); err != nil {
		return err
	}
	return q.DeleteOpenEmailChanges(ctx, userID)
}

func (d *defaultAuthOps) RevokeOwnerTokens(ctx context.Context, tx pgx.Tx, ownerType string, ownerID uuid.UUID) error {
	return store.New(tx).RevokeOwnerAPITokens(ctx, store.RevokeOwnerAPITokensParams{OwnerType: ownerType, OwnerID: ownerID})
}

func (d *defaultAuthOps) IssueServiceAccountToken(ctx context.Context, tx pgx.Tx, p auth.IssueTokenParams) (string, *auth.APIToken, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len(p.Name) > 100 {
		return "", nil, apierr.Validation(apierr.Field("/name", "invalid_format", "Invalid token name"))
	}
	now := d.now()
	maxDays := d.saMaxDays
	if maxDays <= 0 {
		maxDays = auth.MaxSATokenDays
	}
	if p.ExpiresAt.IsZero() {
		p.ExpiresAt = now.AddDate(0, 0, maxDays)
		if p.NotAfter != nil && p.NotAfter.Before(p.ExpiresAt) {
			p.ExpiresAt = *p.NotAfter
		}
	}
	if !p.ExpiresAt.After(now) || p.ExpiresAt.After(now.AddDate(0, 0, maxDays).Add(time.Minute)) {
		return "", nil, apierr.Validation(apierr.Field("/expires_at", "out_of_range", fmt.Sprintf("Token expiry must be at most %d days", maxDays)))
	}
	prefix := d.tokenPrefix
	if prefix == "" {
		prefix = "wkt"
	}
	raw := prefix + "_" + randAlnum32()
	if p.Permissions == nil {
		p.Permissions = []string{}
	}
	t := &auth.APIToken{
		OwnerType:   auth.OwnerServiceAccount,
		OwnerID:     p.OwnerID,
		Name:        p.Name,
		Permissions: p.Permissions,
		ScopeModule: p.ScopeModule,
		ScopeID:     p.ScopeID,
		ExpiresAt:   p.ExpiresAt,
	}
	row, err := store.New(tx).InsertServiceAccountToken(ctx, store.InsertServiceAccountTokenParams{
		OwnerType: auth.OwnerServiceAccount, OwnerID: p.OwnerID, Name: p.Name, TokenHash: auth.HashToken(raw),
		Permissions: p.Permissions, ScopeModule: p.ScopeModule, ScopeID: p.ScopeID, ExpiresAt: p.ExpiresAt,
	})
	if err != nil {
		return "", nil, err
	}
	t.ID, t.CreatedAt = row.ID, row.CreatedAt
	return raw, t, nil
}

func (d *defaultAuthOps) ListServiceAccountTokens(ctx context.Context, saID uuid.UUID) ([]auth.APIToken, error) {
	rows, err := store.New(d.db).ListServiceAccountTokens(ctx, store.ListServiceAccountTokensParams{OwnerID: saID, Now: d.now()})
	if err != nil {
		return nil, err
	}
	out := make([]auth.APIToken, 0, len(rows))
	for _, r := range rows {
		t := auth.APIToken{ID: r.ID, OwnerType: r.OwnerType, OwnerID: r.OwnerID, Name: r.Name, Permissions: r.Permissions,
			ScopeModule: r.ScopeModule, ScopeID: r.ScopeID, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt, CreatedAt: r.CreatedAt}
		if t.Permissions == nil {
			t.Permissions = []string{}
		}
		out = append(out, t)
	}
	return out, nil
}

func (d *defaultAuthOps) RevokeServiceAccountToken(ctx context.Context, tx pgx.Tx, saID, tokenID uuid.UUID) error {
	n, err := store.New(tx).RevokeServiceAccountToken(ctx, store.RevokeServiceAccountTokenParams{ID: tokenID, OwnerID: saID})
	if err != nil {
		return err
	}
	if n == 0 {
		return apierr.NotFound()
	}
	return nil
}

func randAlnum32() string {
	const alpha = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	b := make([]byte, 32)
	_, _ = rand.Read(b) //nolint:errcheck // crypto/rand.Read never returns an error (Go 1.24+)
	for i := range b {
		b[i] = alpha[int(b[i])%len(alpha)]
	}
	return string(b)
}
