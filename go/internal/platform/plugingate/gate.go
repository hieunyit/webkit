// Package plugingate is the read-only view of plugin state that core components consult to leave out the
// contributions of plugins that are not enabled (PLATFORM-EXT-PLAN §1.3 "Gate", plugin-contract §5). It has no
// dependencies so every core package can import it; go/internal/plugins implements Gate.
package plugingate

import (
	"context"

	"github.com/hieunyit/webkit/go/module"
)

// Plugin states as returned by the API (plugin-contract §3).
const (
	Enabled         = "enabled"
	Disabled        = "disabled"
	Failed          = "failed"
	Tripped         = "tripped"
	Missing         = "missing"
	PendingApproval = "pending_approval"
)

// Gate answers whether a module's contributions are live. Core components and plain modules are always active.
type Gate interface {
	// IsPlugin reports whether module is a registered plugin.
	IsPlugin(module string) bool
	// Active is true for non-plugins, and for plugins whose state is enabled.
	Active(module string) bool
	// State is the plugin state ("" for non-plugins).
	State(module string) string
}

// Aware is implemented by core components that filter by plugin state; App.Build calls SetPluginGate before Init.
type Aware interface{ SetPluginGate(g Gate) }

// PanicReporter is implemented by the plugin runtime: a core component that runs plugin code outside the HTTP/job
// wrappers (search fan-out) reports a recovered panic, counted in webkit_plugin_panics_total and by the breaker.
type PanicReporter interface {
	RecordPanic(module, kind string, v any)
}

// Active is the nil-safe form of g.Active: a nil gate means "no plugins", everything is active.
func Active(g Gate, module string) bool { return g == nil || g.Active(module) }

// Jobs is what core/jobs needs from the plugin runtime: claim filtering, isolation wrappers and the backlog view.
type Jobs interface {
	Gate
	// Claimable reports whether a job/delivery of module may be claimed now (active and under the worker cap).
	// obligation jobs (module.JobHandler.Obligation) are claimable while gated.
	Claimable(module string, obligation bool) bool
	// WrapJob / WrapSubscription add recover (plugin label), worker cap, breaker accounting.
	WrapJob(module string, h module.JobHandler) module.JobHandler
	WrapSubscription(module string, s module.Subscription) module.Subscription
	// WrapBatch adds the same isolation to a batch handler (jobs.Service.SetBatchHandler) of a plugin subscription.
	WrapBatch(module string, fn BatchFunc) BatchFunc
}

// BatchFunc is a batch event handler (jobs.Service.SetBatchHandler).
type BatchFunc = func(ctx context.Context, evs []module.Event) error
