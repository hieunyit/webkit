package pluginiso

import (
	"context"

	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// Deps implements plugins.DepsBuilder: the isolated Deps of Build, plus the Go-level capability checks of
// plugins.SharedDeps on Audit/Events/Jobs (a call outside the manifest is reported with Spec.Violate, which counts
// toward the breaker, before the database refuses it too).
func (b *Builder) Deps(ctx context.Context, s plugins.Spec, base module.Deps) (module.Deps, error) {
	d, err := b.BuildWith(ctx, s.ID, s.Manifest, s.Limits.DBPool, base, s.Capabilities)
	if err != nil {
		return base, err
	}
	httpc, secrets, ints := d.HTTP, d.Secrets, d.Integrations
	w, err := plugins.SharedDeps{}.Deps(ctx, s, d)
	if err != nil {
		return base, err
	}
	w.HTTP, w.Secrets, w.Integrations = httpc, secrets, ints
	return w, nil
}

var _ plugins.DepsBuilder = (*Builder)(nil)

// GrantsFor derives the migrate-time Grants of a compiled plugin from its manifest and Module declarations.
func GrantsFor(m *module.PluginManifest, mod module.Module, dbPool int) Grants {
	c := m.Capabilities
	g := Grants{
		ID: m.ID, Resources: c.Resources, AuditActions: c.AuditActions, EventsPublish: c.EventsPublish,
		Jobs: c.Jobs, CoreRead: c.CoreRead, Notify: c.Notify, HumanTx: c.HumanTx, MachineTx: c.MachineTx, PoolSize: dbPool, AuditFields: map[string][]string{},
		PluginRead: c.PluginRead, Exports: c.Exports, CoreReferences: c.CoreReferences,
	}
	if mod != nil {
		for _, a := range mod.AuditActions() {
			if a.Fields != nil && module.MatchCapability(c.AuditActions, a.Code) {
				g.AuditFields[a.Code] = a.Fields
			}
		}
	}
	return g
}
