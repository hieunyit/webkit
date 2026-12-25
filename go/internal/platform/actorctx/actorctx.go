// Package actorctx carries the actor the core authenticated, under a context key only core packages can reach (P7,
// docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md, Low "actor set by the plugin"). module.WithActor is public: a plugin can
// put any Actor in a context it passes to Deps.Audit or Deps.Jobs. The core audit and jobs services take the actor of
// a plugin call from here instead, so a plugin records only the actor the core put in the request (or job) context.
package actorctx

import (
	"context"

	"github.com/hieunyit/webkit/go/module"
)

type key struct{}

// With returns ctx carrying a as both the trusted actor and the module.ActorFrom actor. Core code that authenticates a
// caller (auth middleware, SCIM, SSO, dataio commits) uses it instead of module.WithActor.
func With(ctx context.Context, a module.Actor) context.Context {
	return module.WithActor(context.WithValue(ctx, key{}, a), a)
}

// From returns the actor the core put in ctx with With (false when there is none, e.g. a plugin-made context).
func From(ctx context.Context) (module.Actor, bool) {
	a, ok := ctx.Value(key{}).(module.Actor)
	return a, ok
}

// Only the dispatcher can mark a plugin route. The key is private to the host.
type routeKey struct{}
type transactionalReplayKey struct{}

func WithTransactionalReplay(ctx context.Context) context.Context {
	return context.WithValue(ctx, transactionalReplayKey{}, true)
}

func TransactionalReplay(ctx context.Context) bool {
	enabled, _ := ctx.Value(transactionalReplayKey{}).(bool)
	return enabled
}

type noReplayStoreKey struct{}

// WithNoReplayStore marks a request of a module.NoReplayStore route: the idempotency middleware keeps the key but never
// the response. Only the router sets it.
func WithNoReplayStore(ctx context.Context) context.Context {
	return context.WithValue(ctx, noReplayStoreKey{}, true)
}

// NoReplayStore reports whether the route of the request opted out of storing its response (module.NoReplayStore).
func NoReplayStore(ctx context.Context) bool {
	enabled, _ := ctx.Value(noReplayStoreKey{}).(bool)
	return enabled
}

func WithPlugin(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, routeKey{}, id)
}
func Plugin(ctx context.Context) string {
	id, _ := ctx.Value(routeKey{}).(string)
	return id
}

type machineKey struct{}

// WithMachineRequest marks the request of a verified machine credential on its machine route (auth.MachineRoute).
func WithMachineRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, machineKey{}, true)
}

// MachineRequest reports whether ctx is a machine (runner) request: its plugin audit entries are chained by the drain
// loop rather than right after the commit (plugins.Manager.DrainingTx).
func MachineRequest(ctx context.Context) bool {
	enabled, _ := ctx.Value(machineKey{}).(bool)
	return enabled
}
