package plugins

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
)

// Spec is what the core knows about one compiled plugin when building its Deps (plugin-contract §4).
type Spec struct {
	ID       string
	Manifest *module.PluginManifest
	Limits   Limits
	Gate     plugingate.Gate
	// Violate reports a runtime capability violation (logged, counted, counts toward the breaker).
	Violate func(kind, value string)
	// Caps returns the effective capabilities: the manifest narrowed to the approved set (Manager.Capabilities, P7
	// review H3). Builders check every call against it, never against Manifest.Capabilities directly. nil = manifest.
	Caps func() module.Capabilities
}

// Capabilities returns s.Caps() (the manifest's when unset).
func (s Spec) Capabilities() module.Capabilities {
	if s.Caps != nil {
		return s.Caps()
	}
	if s.Manifest == nil {
		return module.Capabilities{}
	}
	return s.Manifest.Capabilities
}

// PoolStats are the plugin pool statistics exported as webkit_plugin_db_pool_*.
type PoolStats struct {
	Acquired, Idle, Max int32
	WaitCount           int64
	WaitDuration        time.Duration
}

// DepsBuilder builds the per-plugin module.Deps (implemented by P2 in go/internal/platform/pluginiso). base has
// every shared field filled, including the shared DB/Tx/Audit/Events/Jobs; the builder replaces DB, Tx, Audit,
// Events, Jobs, HTTP and Secrets with plugin-scoped implementations. An error marks the plugin failed (deps_failed)
// unless the manifest says critical: true.
type DepsBuilder interface {
	Deps(ctx context.Context, s Spec, base module.Deps) (module.Deps, error)
	Stats(id string) *PoolStats
	Close(ctx context.Context) error
}

// SpecFor returns the Spec of a compiled plugin.
func (m *Manager) SpecFor(id string) Spec {
	p := m.plugins[id]
	return Spec{ID: id, Manifest: p.Manifest, Limits: p.Limits, Gate: m,
		Violate: func(kind, value string) { m.Violate(id, kind, value) },
		Caps:    func() module.Capabilities { return m.Capabilities(id) }}
}

// Violate records a runtime capability violation of a plugin.
func (m *Manager) Violate(id, kind, value string) {
	metrics.PluginViolations.WithLabelValues(id, kind).Inc()
	m.log.Error("plugin capability violation", "plugin", id, "kind", kind, "value", value)
	if p := m.plugins[id]; p != nil {
		p.rt.fail("capability_violation")
	}
}

// ErrCapability is returned by the plugin Deps wrappers for a call outside the declared capabilities.
var ErrCapability = errors.New("outside the plugin's declared capabilities")

// SharedDeps adds Go-level capability checks to Audit/Events/Jobs. It does not provide database or network isolation:
// the caller must supply already-scoped Deps when isolation is required. The application wires pluginiso.Builder for
// non-trusted plugins; pluginiso also uses SharedDeps to add these checks around its isolated Deps. A direct fallback
// to SharedDeps (for example in a harness without pluginiso configured) must not be treated as production isolation.
type SharedDeps struct{}

// Deps implements DepsBuilder.
func (SharedDeps) Deps(_ context.Context, s Spec, base module.Deps) (module.Deps, error) {
	actions := map[string]bool{}
	if p, ok := s.Gate.(*Manager); ok && p.plugins[s.ID] != nil {
		for _, a := range p.plugins[s.ID].Module.AuditActions() {
			actions[a.Code] = true
		}
	}
	if base.Audit != nil {
		base.Audit = capAudit{inner: base.Audit, s: s, declared: actions}
	}
	if base.Events != nil {
		base.Events = capEvents{inner: base.Events, s: s}
	}
	if base.Jobs != nil {
		base.Jobs = capJobs{inner: base.Jobs, s: s}
	}
	base.Secrets = envSecrets{s: s}
	base.HTTP = module.NewHTTPClient(&http.Client{Timeout: 10 * time.Second, Transport: denyTransport{id: s.ID}})
	base.Integrations = denyIntegrations{s: s} // pluginiso replaces it with the policy-enforcing transport
	return base, nil
}

// denyIntegrations refuses every integration request until the isolated egress client of pluginiso is wired.
type denyIntegrations struct{ s Spec }

func (d denyIntegrations) Client(id string) (module.HTTPClient, error) {
	if d.s.Manifest == nil || !slices.Contains(d.s.Manifest.Capabilities.Integrations, id) {
		return nil, fmt.Errorf("integration %q: %w", id, module.ErrIntegrationNotDeclared)
	}
	return module.NewHTTPClient(&http.Client{Timeout: 10 * time.Second, Transport: denyTransport{id: d.s.ID}}), nil
}

// Stats implements DepsBuilder (shared pool: no per-plugin stats).
func (SharedDeps) Stats(string) *PoolStats { return nil }

// Close implements DepsBuilder.
func (SharedDeps) Close(context.Context) error { return nil }

type capAudit struct {
	inner    module.Audit
	s        Spec
	declared map[string]bool
}

func (a capAudit) InTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	if !a.declared[e.Action] || !module.MatchCapability(a.s.Capabilities().AuditActions, e.Action) {
		a.s.Violate("audit_action", e.Action)
		return fmt.Errorf("audit action %q: %w", e.Action, ErrCapability)
	}
	return a.inner.InTx(ctx, tx, e)
}

type capEvents struct {
	inner module.Events
	s     Spec
}

func (e capEvents) Publish(ctx context.Context, tx pgx.Tx, eventType string, data any) error {
	if !module.MatchCapability(e.s.Capabilities().EventsPublish, eventType) {
		e.s.Violate("event_publish", eventType)
		return fmt.Errorf("event %q: %w", eventType, ErrCapability)
	}
	return e.inner.Publish(ctx, tx, eventType, data)
}

// batchSetter is jobs.Service.SetBatchHandler (also forwarded by pluginiso.Events).
type batchSetter interface {
	SetBatchHandler(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error)
}

// SetBatchHandler lets a plugin deliver its own subscription in batches (the audit forwarder idiom: type-assert
// Deps.Events). name must be one of the plugin's module.Subscription names; anything else (a core or another
// plugin's subscription) is a capability violation and is ignored. The handler is isolated at dispatch time
// (plugingate.Jobs.WrapBatch: recover, worker cap, breaker) and runs the plugin's own code, hence its own Deps/pool.
func (e capEvents) SetBatchHandler(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error) {
	own := false
	if m, ok := e.s.Gate.(*Manager); ok && m.plugins[e.s.ID] != nil {
		for _, sub := range m.plugins[e.s.ID].Module.Events() {
			own = own || sub.Name == name
		}
	}
	if !own {
		e.s.Violate("event_subscribe", "batch:"+name)
		return
	}
	if b, ok := e.inner.(batchSetter); ok {
		b.SetBatchHandler(name, size, maxAttempts, fn)
	}
}

type capJobs struct {
	inner module.Jobs
	s     Spec
}

func (j capJobs) Enqueue(ctx context.Context, tx pgx.Tx, r module.EnqueueRequest) error {
	if !module.MatchCapability(j.s.Capabilities().Jobs, r.Name) {
		j.s.Violate("job", r.Name)
		return fmt.Errorf("job %q: %w", r.Name, ErrCapability)
	}
	return j.inner.Enqueue(ctx, tx, r)
}

type envSecrets struct{ s Spec }

func (s envSecrets) Get(name string) (string, error) {
	if !slices.Contains(s.s.Capabilities().Secrets, name) || module.IsPluginDBCredentialEnv(name) {
		return "", module.ErrSecretNotDeclared
	}
	if m, ok := s.s.Gate.(*Manager); ok { // COR-06: a name in the env namespace of a longer plugin id is not ours
		for _, id := range m.order {
			if id != s.s.ID && strings.HasPrefix(id, s.s.ID+"_") && strings.HasPrefix(name, "WEBKIT_PLUGIN_"+strings.ToUpper(id)+"_") {
				return "", module.ErrSecretNotDeclared
			}
		}
	}
	return os.Getenv(name), nil
}

// denyTransport refuses every outbound call until the egress-allowlisted client of P2 is wired.
type denyTransport struct{ id string }

func (d denyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("plugin %s: egress to %s denied (isolated egress client not configured)", d.id, r.URL.Host)
}
