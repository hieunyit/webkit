package auth

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

const (
	OwnerUser           = "user"
	OwnerServiceAccount = "service_account"
	// SubjectMachine is the actor of a runner request (MachineRoute): the core-managed runner identity, ID = runner id.
	SubjectMachine   = "machine"
	MaxUserTokenDays = 90
	MaxSATokenDays   = 365
	tokenRandLen     = 32
)

// IssueTokenParams: Permissions are the *write-side* permissions stored on the token; the effective set is the
// intersection with the owner's current permissions, computed by Authz at each request (see TokenPermissions).
type IssueTokenParams struct {
	OwnerType   string
	OwnerID     uuid.UUID
	Name        string
	Permissions []string
	ScopeModule string
	ScopeID     *uuid.UUID
	ExpiresAt   time.Time
	NotAfter    *time.Time // caps the default expiry (the caller's own grant ends then); nil = no cap
}

type APIToken struct {
	ID          uuid.UUID  `json:"id"`
	OwnerType   string     `json:"owner_type"`
	OwnerID     uuid.UUID  `json:"owner_id"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"` // first 8 characters of the token, to recognise it (spec ApiToken.prefix)
	Permissions []string   `json:"permissions"`
	ScopeModule string     `json:"scope_module,omitempty"`
	ScopeID     *uuid.UUID `json:"scope_id,omitempty"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// IssueToken creates a token "<prefix>_<32 chars>"; the plaintext is returned once, only its SHA-256 is stored.
// It enforces the maximum lifetime (90 days personal, 365 service account). It does NOT check that the permissions
// are a subset of the owner's: personal tokens are checked by /me/api-tokens, service-account tokens by iam (A3).
func (s *Service) IssueToken(ctx context.Context, q dbq, p IssueTokenParams) (string, *APIToken, error) {
	maxDays := s.Cfg.PersonalTokenMaxDays
	if p.OwnerType == OwnerServiceAccount {
		maxDays = s.Cfg.SATokenMaxDays
	} else if p.OwnerType != OwnerUser {
		return "", nil, apierr.InvalidRequest("Invalid owner_type")
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len(p.Name) > 100 {
		return "", nil, apierr.Validation(apierr.Field("/name", "invalid_format", "Invalid token name"))
	}
	now := s.now()
	if p.ExpiresAt.IsZero() {
		p.ExpiresAt = now.AddDate(0, 0, maxDays)
		if p.NotAfter != nil && p.NotAfter.Before(p.ExpiresAt) {
			p.ExpiresAt = *p.NotAfter
		}
	}
	if !p.ExpiresAt.After(now) || p.ExpiresAt.After(now.AddDate(0, 0, maxDays).Add(time.Minute)) {
		return "", nil, apierr.Validation(apierr.Field("/expires_at", "out_of_range", "Token expiry exceeds the allowed maximum"))
	}
	raw := s.Cfg.TokenPrefix + "_" + randAlnum(tokenRandLen)
	if p.Permissions == nil {
		p.Permissions = []string{}
	}
	t := &APIToken{OwnerType: p.OwnerType, OwnerID: p.OwnerID, Name: p.Name, Prefix: raw[:8], Permissions: p.Permissions, ScopeModule: p.ScopeModule, ScopeID: p.ScopeID, ExpiresAt: p.ExpiresAt}
	r, err := store.New(q).TokenInsert(ctx, store.TokenInsertParams{OwnerType: p.OwnerType, OwnerID: p.OwnerID, Name: p.Name, TokenHash: sha([]byte(raw)),
		Permissions: p.Permissions, ScopeModule: p.ScopeModule, ScopeID: p.ScopeID, ExpiresAt: p.ExpiresAt, Prefix: raw[:8]})
	t.ID, t.CreatedAt = r.ID, r.CreatedAt
	return raw, t, err
}

// TokenInfo is what the middleware knows about an authenticated token.
type TokenInfo struct {
	ID          uuid.UUID
	Name        string
	Prefix      string
	OwnerType   string
	OwnerID     uuid.UUID
	Permissions []string // write-side permissions on the token; effective = this ∩ owner's current permissions
	ScopeModule string
	ScopeID     *uuid.UUID
	OwnerSuper  bool // owner is a super admin (user owners only)
	OwnerName   string
	OwnerEmail  string
	// MachineScope is set by MachineRoute only: the authentication of this machine request (machineAuthSQL) found the
	// exact binding of the owner service account with the token's permission on this scope, so the router's pre-check
	// on exactly this scope needs no second lookup (rbac.Service.Check). core_api.machine_require stays the final gate.
	MachineScope *module.ScopeRef `json:"-"`
}

// VerifyToken checks format, hash, expiry, revocation and that the owner is still active (user active; service account
// per ServiceAccountActive). Any failure returns the same 401. Exported for A3 / tests.
func (s *Service) VerifyToken(ctx context.Context, raw string) (*TokenInfo, error) {
	fail := apierr.Unauthenticated()
	if !strings.HasPrefix(raw, s.Cfg.TokenPrefix+"_") || len(raw) != len(s.Cfg.TokenPrefix)+1+tokenRandLen {
		return nil, fail
	}
	r, err := s.q().TokenByHash(ctx, store.TokenByHashParams{TokenHash: sha([]byte(raw)), Now: s.now()})
	if err != nil {
		if db.IsNoRows(err) {
			return nil, fail
		}
		return nil, err
	}
	t := TokenInfo{ID: r.ID, Name: r.Name, Prefix: r.Prefix, OwnerType: r.OwnerType, OwnerID: r.OwnerID, Permissions: r.Permissions, ScopeID: r.ScopeID}
	if r.ScopeModule != nil {
		t.ScopeModule = *r.ScopeModule
	}
	last := r.LastUsedAt
	switch t.OwnerType {
	case OwnerUser:
		if r.OwnerStatus != "active" {
			return nil, fail
		}
		t.OwnerSuper, t.OwnerName, t.OwnerEmail = r.OwnerSuper, r.OwnerName, r.OwnerEmail
	case OwnerServiceAccount:
		if s.ServiceAccountActive != nil {
			if ok, err := s.ServiceAccountActive(ctx, t.OwnerID); err != nil || !ok {
				return nil, fail
			}
		}
	}
	if last == nil || s.now().Sub(*last) > time.Minute {
		besteffort.Do(ctx, besteffort.OpHousekeeping, s.q().TokenTouch(ctx, t.ID), "kind", "token_touch")
	}
	return &t, nil
}

func (s *Service) ListTokens(ctx context.Context, ownerType string, ownerID uuid.UUID) ([]APIToken, error) {
	rows, err := s.q().TokenList(ctx, store.TokenListParams{OwnerType: ownerType, OwnerID: ownerID, Now: s.now()})
	if err != nil {
		return nil, err
	}
	out := make([]APIToken, 0, len(rows))
	for _, r := range rows {
		out = append(out, APIToken{ID: r.ID, OwnerType: r.OwnerType, OwnerID: r.OwnerID, Name: r.Name, Prefix: r.Prefix, Permissions: r.Permissions, ScopeModule: r.ScopeModule,
			ScopeID: r.ScopeID, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

// RevokeToken revokes one token of the owner; ErrNotFound-style 404 when it is not theirs.
func (s *Service) RevokeToken(ctx context.Context, q dbq, ownerType string, ownerID, tokenID uuid.UUID) error {
	n, err := store.New(q).TokenRevoke(ctx, store.TokenRevokeParams{ID: tokenID, OwnerType: ownerType, OwnerID: ownerID})
	if err != nil {
		return err
	}
	if n == 0 {
		return apierr.NotFound()
	}
	return nil
}

// RevokeOwnerTokens revokes all tokens of an owner (user disabled, service account deleted).
func (s *Service) RevokeOwnerTokens(ctx context.Context, q dbq, ownerType string, ownerID uuid.UUID) error {
	return store.New(q).TokenRevokeOwner(ctx, store.TokenRevokeOwnerParams{OwnerType: ownerType, OwnerID: ownerID})
}

// RandomToken returns n random bytes, base64url (used for SCIM tokens).
func RandomToken(n int) string { return randToken(n) }

// HashToken is the SHA-256 stored for API/SCIM tokens.
func HashToken(raw string) []byte { return sha([]byte(raw)) }
