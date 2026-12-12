package dataio

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

// tokenRestriction is the part of an API token that limits what a job may do on its owner's behalf (SECREV L6).
type tokenRestriction struct {
	TokenID     uuid.UUID  `json:"token_id"`
	Permissions []string   `json:"permissions"`
	ScopeModule string     `json:"scope_module,omitempty"`
	ScopeID     *uuid.UUID `json:"scope_id,omitempty"`
}

// snapshotToken captures the restriction of the token authenticating ctx; nil when the request used a session.
func snapshotToken(ctx context.Context) []byte {
	t, ok := auth.TokenFrom(ctx)
	if !ok || t == nil {
		return nil
	}
	b, _ := json.Marshal(tokenRestriction{TokenID: t.ID, Permissions: t.Permissions, ScopeModule: t.ScopeModule, ScopeID: t.ScopeID})
	return b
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
