// Package backend reproduces the PoC of the P7 re-review (C2, note 1): every escape must be reported.
package backend

import (
	"context"
	"net/http"

	"github.com/acme/undeclared"   // want `import "github.com/acme/undeclared" is not declared`
	"github.com/pressly/goose/v3"  // want `import "github.com/pressly/goose/v3" is forbidden in plugins: goose`
	"github.com/prometheus/procfs" // want `import "github.com/prometheus/procfs" is forbidden in plugins: procfs`
	"golang.org/x/oauth2"
)

// env without os.Getenv: procfs reads /proc/self/environ.
func Env() []string {
	p, _ := procfs.Self()
	env, _ := p.Environ()
	return env
}

// the core DB through goose's driver registry.
func CoreDB(url string) { _, _ = goose.OpenDBWithDriver("pgx", url) }

// egress without Deps.HTTP: oauth2.NewClient(ctx, nil) uses http.DefaultClient.
func SSRF(ctx context.Context) *http.Client {
	return oauth2.NewClient(ctx, nil) // want `golang.org/x/oauth2.NewClient is forbidden in plugins`
}

// allowed oauth2 use: Deps.HTTP in the context.
func Allowed(ctx context.Context, c *http.Client) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, c)
}

// the core *http.Server from the request context.
func Server(r *http.Request) *http.Server {
	srv, _ := r.Context().Value(http.ServerContextKey).(*http.Server) // want `net/http.ServerContextKey is forbidden in plugins`
	_ = r.Context().Value(http.LocalAddrContextKey)                   // want `net/http.LocalAddrContextKey is forbidden in plugins`
	undeclared.X()
	return srv
}
