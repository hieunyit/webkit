package dataio

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/module"
)

// tokenRestriction is the part of an API token that limits what a job may do on its owner's behalf (SECREV L6).
type tokenRestriction struct {
	TokenID     uuid.UUID  `json:"token_id"`
	Permissions []string   `json:"permissions"`
	ScopeModule string     `json:"scope_module,omitempty"`
	ScopeID     *uuid.UUID `json:"scope_id,omitempty"`
	OwnerType   string     `json:"owner_type,omitempty"` // "service_account", else a user
}

// snapshotToken captures the restriction of the token authenticating ctx; nil when the request used a session.
func snapshotToken(ctx context.Context) []byte {
	t, ok := auth.TokenFrom(ctx)
	if !ok || t == nil {
		return nil
	}
	b, _ := json.Marshal(tokenRestriction{TokenID: t.ID, Permissions: t.Permissions, ScopeModule: t.ScopeModule, ScopeID: t.ScopeID, OwnerType: t.OwnerType}) //nolint:errcheck // strings and UUIDs cannot fail to marshal
	return b
}

// jobActor is the context a job acts in: the creator of the import or export, limited by its token when it used one. Only
// tokens authenticate service accounts, so the snapshot tells which kind of subject createdBy is.
func jobActor(ctx context.Context, createdBy uuid.UUID, raw []byte) context.Context {
	var r tokenRestriction
	if len(raw) > 0 && json.Unmarshal(raw, &r) != nil {
		r = tokenRestriction{} // unreadable: withTokenRestriction below fails closed
	}
	a := module.Actor{SubjectType: "user", ID: createdBy}
	if r.OwnerType == auth.OwnerServiceAccount {
		a.SubjectType = auth.OwnerServiceAccount
	}
	return withTokenRestriction(actorctx.With(ctx, a), raw)
}

// withTokenRestriction re-applies a snapshot to the job context so Authz intersects with the token as it did on the request.
// A snapshot that cannot be read fails closed: the job runs with an empty permission set.
func withTokenRestriction(ctx context.Context, raw []byte) context.Context {
	if len(raw) == 0 {
		return ctx
	}
	var r tokenRestriction
	if err := json.Unmarshal(raw, &r); err != nil {
		return auth.WithToken(ctx, &auth.TokenInfo{})
	}
	return auth.WithToken(ctx, &auth.TokenInfo{ID: r.TokenID, Permissions: r.Permissions, ScopeModule: r.ScopeModule, ScopeID: r.ScopeID})
}
