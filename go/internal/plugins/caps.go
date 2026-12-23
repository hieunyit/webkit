package plugins

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/hieunyit/webkit/go/module"
)

// Capabilities returns the effective capabilities of plugin id (P7, review H3): the shipped manifest narrowed to the
// set an administrator approved (core.plugins.approved_capabilities). A plugin whose manifest grew since the last
// approval (pending_approval) keeps only what was approved: its Deps (core_read, egress, secrets, notify, audit,
// events, jobs) are checked against this set on every call, so an update cannot use a new capability before the
// approval, and an approval takes effect on the next cache refresh (NOTIFY) without a restart. A2: with a database, a
// plugin without a core.plugins row gets nothing (Prepare writes the row of every compiled plugin before Init, so a
// missing row is a removed one); without a database (memory-only harness, nothing to persist) the manifest applies
// only when its first install would be approved (firstInstallUnapproved, R-04).
func (m *Manager) Capabilities(id string) module.Capabilities {
	p := m.plugins[id]
	if p == nil {
		return module.Capabilities{}
	}
	c := p.Manifest.Capabilities
	r, ok := m.row(id)
	if !ok && (m.db != nil || m.firstInstallUnapproved(p)) {
		return module.Capabilities{}
	}
	if !ok || r.ApprovedHash == p.Hash {
		return c
	}
	var approved module.Capabilities
	if len(r.Approved) == 0 || json.Unmarshal(r.Approved, &approved) != nil {
		return module.Capabilities{} // unreadable approval: nothing beyond the gate
	}
	return IntersectCapabilities(c, approved)
}

// IntersectCapabilities keeps the entries of c that approved covers: an exact entry, or one under an approved
// "<prefix>.*" / "<prefix>:*" pattern (a manifest pattern broader than the approved entries is dropped); booleans are
// and-ed; egress keeps the approved hosts with the approved ports.
func IntersectCapabilities(c, approved module.Capabilities) module.Capabilities {
	keep := func(vals, ok []string) []string {
		out := []string{}
		for _, v := range vals {
			if slices.Contains(ok, v) || (!strings.HasSuffix(v, "*") && module.MatchCapability(ok, v)) {
				out = append(out, v)
			}
		}
		return out
	}
	o := module.Capabilities{
		Routes: keep(c.Routes, approved.Routes), Permissions: keep(c.Permissions, approved.Permissions),
		Resources: keep(c.Resources, approved.Resources), AuditActions: keep(c.AuditActions, approved.AuditActions),
		EventsPublish: keep(c.EventsPublish, approved.EventsPublish), EventsSubscribe: keep(c.EventsSubscribe, approved.EventsSubscribe),
		Jobs: keep(c.Jobs, approved.Jobs), CoreRead: keep(c.CoreRead, approved.CoreRead), Secrets: keep(c.Secrets, approved.Secrets),
		CSVExports: keep(c.CSVExports, approved.CSVExports), SavedFilters: keep(c.SavedFilters, approved.SavedFilters),
		Slots: keep(c.Slots, approved.Slots), Settings: keep(c.Settings, approved.Settings), MCPTools: keep(c.MCPTools, approved.MCPTools),
		Datasets: keep(c.Datasets, approved.Datasets), DatasetsRead: keep(c.DatasetsRead, approved.DatasetsRead),
		PluginRead: keepOpt(c.PluginRead, approved.PluginRead), Exports: keepOpt(c.Exports, approved.Exports),
		CoreReferences: keepOpt(c.CoreReferences, approved.CoreReferences),
		Integrations:   keepOpt(c.Integrations, approved.Integrations), // A4
		PersonalData:   c.PersonalData && approved.PersonalData, Search: c.Search && approved.Search,
		Notify: c.Notify && approved.Notify, HumanTx: c.HumanTx && approved.HumanTx, MachineTx: c.MachineTx && approved.MachineTx,
	}
	o.Storage = intersectStorage(c.Storage, approved.Storage)
	for _, pr := range c.PublicRoutes {
		for _, a := range approved.PublicRoutes {
			if strings.EqualFold(a.Method, pr.Method) && a.Path == pr.Path {
				o.PublicRoutes = append(o.PublicRoutes, pr)
				break
			}
		}
	}
	for _, e := range c.Egress {
		for _, a := range approved.Egress {
			if !strings.EqualFold(a.Host, e.Host) {
				continue
			}
			want, have := e.Ports, a.Ports
			if len(want) == 0 {
				want = []int{443}
			}
			if len(have) == 0 {
				have = []int{443}
			}
			var ports []int
			for _, p := range want {
				if slices.Contains(have, p) {
					ports = append(ports, p)
				}
			}
			if len(ports) > 0 {
				o.Egress = append(o.Egress, module.EgressRule{Host: e.Host, Ports: ports})
			}
		}
	}
	return o
}

// keepOpt keeps the exact entries of vals that ok lists (R1: plugin_read, exports, core_references); nil when none.
func keepOpt(vals, ok []string) []string {
	var out []string
	for _, v := range vals {
		if slices.Contains(ok, v) {
			out = append(out, v)
		}
	}
	return out
}

// Pending reports whether the shipped manifest of plugin id differs from the approved one (its core.plugins row has
// another approval hash). A legacy "sha256:" approval counts as approved as in Sync (legacyApproved).
func (m *Manager) Pending(id string) bool {
	p := m.plugins[id]
	if p == nil {
		return false
	}
	r, ok := m.row(id)
	if !ok {
		// Before Prepare (setupPlugins: limits, criticality) the decision Prepare will persist; afterwards every
		// compiled plugin has a row.
		return m.firstInstallUnapproved(p)
	}
	return r.ApprovedHash != p.Hash && !legacyApproved(p, r)
}

// firstInstallUnapproved (R-04, docs/DECISIONS.md, superseding v2 A2.1): the first install of p is not approved by
// this deploy, so Prepare writes it pending_approval with nothing approved. Only a committed snapshot entry that
// matches the compiled manifest (approval_mode git, CODEOWNERS) approves a first install; an isolated plugin is also
// approved by the deploy when plugins.approval.dev_auto_approve is on (never in production). A trusted plugin always
// needs the snapshot. Upgrades of an approved plugin are unaffected: the approval hash decides (reconcile).
func (m *Manager) firstInstallUnapproved(p *Plugin) bool {
	if m.GitApproved(p.ID) {
		return false
	}
	return !m.cfg.DevAutoApprove || p.Manifest.EffectiveIsolation() == module.IsolationTrusted
}

// legacyApproved: row r holds an approval from before the approval hash covered the other security fields (P7: the
// "sha256:" hash of the capabilities alone) that still stands for p. That hash says nothing about isolation, critical,
// limits, dependencies and the rest, so it is carried over only when nothing security-sensitive can have been upgraded:
// same installed version, isolated, non-critical, default limits, no declared dependencies, non-heavy tier.
func legacyApproved(p *Plugin, r Row) bool {
	return p.Manifest.EffectiveIsolation() == module.IsolationIsolated &&
		!p.Manifest.Critical &&
		p.Manifest.Limits == (module.PluginLimits{}) &&
		len(p.Manifest.Dependencies) == 0 &&
		p.Manifest.EffectiveTier() != module.TierHeavy &&
		r.VersionInstalled == p.Manifest.Version &&
		r.ApprovedHash == p.Manifest.Capabilities.Hash() &&
		approvedEqual(r.Approved, p.Manifest)
}

// Critical is manifest.critical, only once approved (P7 re-review, M1): an update that sets critical: true is not
// critical before a super admin approves it, so a failing Init of that update cannot stop the server.
func (m *Manager) Critical(id string) bool {
	p := m.plugins[id]
	return p != nil && p.Manifest.Critical && !m.Pending(id)
}

// ApplyApproval recomputes the runtime limits after the core.plugins rows were loaded (before any plugin runs): a
// pending plugin runs with the core default limits, not the ones its unapproved manifest asks for (P7 re-review, M1).
func (m *Manager) ApplyApproval() {
	for _, id := range m.order {
		p := m.plugins[id]
		l, tier := p.Manifest.Limits, p.Manifest.EffectiveTier()
		if m.Pending(id) {
			l, tier = module.PluginLimits{}, module.TierStandard
		}
		p.Limits = m.cfg.effective(l, tier)
		p.rt = newRuntime(m, p)
	}
}

// intersectStorage keeps the smaller of each storage quota field (R3): an update cannot raise its quota before the
// approval. nil on either side = no storage.
func intersectStorage(c, approved *module.StorageCapability) *module.StorageCapability {
	if c == nil || approved == nil {
		return nil
	}
	mo := min(c.MaxObjects, approved.MaxObjects)
	if c.MaxObjects == 0 || approved.MaxObjects == 0 { // 0 = the core ceiling: the other side is the smaller one
		mo = max(c.MaxObjects, approved.MaxObjects)
	}
	return &module.StorageCapability{QuotaMB: min(c.QuotaMB, approved.QuotaMB),
		MaxObjectMB: min(c.MaxObjectMB, approved.MaxObjectMB), MaxObjects: mo}
}
