package rbac

import (
	"context"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

// Per-request authorization memo (PERF G6b). Entries live in module.RequestMemo, which the auth middleware
// creates per request; keys include the actor and token so a memo can never answer for another principal.
type who struct {
	subjectType string
	id          uuid.UUID
	token       uuid.UUID
}

type (
	checkKey struct {
		who      who
		perm     string
		scope    module.ScopeRef
		hasScope bool
	}
	scopeKey struct {
		who        who
		perm, kind string
	}
	anyKey struct {
		who  who
		perm string
	}
	ancestorsKey struct {
		who   who
		scope module.ScopeRef
	}
)

func memoWho(ctx context.Context) who {
	var w who
	if a, ok := module.ActorFrom(ctx); ok {
		w.subjectType, w.id = a.SubjectType, a.ID
	}
	if t, ok := auth.TokenFrom(ctx); ok && t != nil {
		w.token = t.ID
	}
	return w
}
