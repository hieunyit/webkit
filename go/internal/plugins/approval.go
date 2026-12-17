package plugins

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/go/module"
)

// GitApprovals is the committed plugins.capabilities.json of this build (R1, plugin-contract §R.5): the file reviewed
// through CODEOWNERS, embedded by `webkit-plugin sync` in cmd/server/plugins_gen.go.
type GitApprovals struct {
	FileSHA256 string            // sha256 of the committed file
	Commit     string            // vcs.revision of the build ("" when unknown)
	Hashes     map[string]string // plugin id -> ApprovalHash of its committed entry
}

// ParseGitApprovals decodes plugins.capabilities.json ({"plugins": {"<id>": {<approval fields of plugin.yaml>}}}) and
// computes the ApprovalHash of each entry exactly as module.PluginManifest.ApprovalHash does for the compiled manifest.
func ParseGitApprovals(fileSHA256, commit string, file []byte) (GitApprovals, error) {
	var doc struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(file, &doc); err != nil {
		return GitApprovals{}, fmt.Errorf("plugins.capabilities.json: %w", err)
	}
	out := GitApprovals{FileSHA256: fileSHA256, Commit: commit, Hashes: map[string]string{}}
	for id, raw := range doc.Plugins {
		// JSON is YAML: decoding through yaml.v3 reads durations ("30s") like plugin.yaml does. Unknown keys
		// (version) are ignored.
		var m module.PluginManifest
		if err := yaml.Unmarshal(raw, &m); err != nil {
			return GitApprovals{}, fmt.Errorf("plugins.capabilities.json: plugin %s: %w", id, err)
		}
		if len(m.Capabilities.Routes) == 0 {
			m.Capabilities.Routes = []string{"/" + id}
		}
		out.Hashes[id] = m.ApprovalHash()
	}
	return out, nil
}

// SetGitApprovals installs the committed approvals of this build (App.PluginGitApprovals).
func (m *Manager) SetGitApprovals(g GitApprovals) { m.git = &g }

// GitHash is the approval hash of plugin id's committed entry ("" without one).
func (m *Manager) GitHash(id string) string {
	if m.git == nil {
		return ""
	}
	return m.git.Hashes[id]
}

// GitApproved reports whether plugin id is in approval_mode git and its compiled manifest equals the committed entry.
func (m *Manager) GitApproved(id string) bool {
	p := m.plugins[id]
	if p == nil || m.git == nil || p.Manifest.EffectiveApprovalMode() != module.ApprovalGit {
		return false
	}
	return m.git.Hashes[id] == p.Hash
}

// gitApprove records the deploy's approval of plugin p in tx (Sync): approved hash and set, audit
// plugin.capabilities_approved with approved_by "deploy", the file hash and the commit.
func (m *Manager) gitApprove(ctx context.Context, tx pgx.Tx, p *Plugin, prev string) error {
	caps, _ := json.Marshal(p.Manifest.Capabilities.Canonical())
	if _, err := tx.Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash=$2, approved_capabilities=$3,
		state = CASE WHEN state = 'pending_approval' THEN 'active' ELSE state END, updated_by=NULL, updated_at=now(),
		version=version+1 WHERE id=$1`, p.ID, p.Hash, caps); err != nil {
		return err
	}
	m.log.Info("plugin capabilities approved by the deploy (approval_mode git; audit plugin.capabilities_approved)", "plugin", p.ID)
	if m.hooks.OnGitApprove != nil {
		return m.hooks.OnGitApprove(ctx, tx, p.ID, prev, p.Hash, m.git.FileSHA256, m.git.Commit)
	}
	return nil
}

// applyPluginRead re-applies the plugin_read grants (core.plugin_read_apply) in tx after a state or approval change.
// Always, also when no compiled plugin declares plugin_read: a reader that left the build still has its recorded
// pairs, and its grants must go (external review #7, 1.2). PR-04: the core_api privileges of every plugin role follow
// the approval too (core.plugin_core_api_apply: a narrowed approval revokes, an approval gives back what the migrate
// job provisioned, a plugin role without core.plugin_grants loses everything).
func (m *Manager) applyPluginRead(ctx context.Context, tx pgx.Tx) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT core.plugin_read_apply()`).Scan(&n); err != nil {
		return fmt.Errorf("plugins: plugin_read apply: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_apply()`).Scan(&n); err != nil {
		return fmt.Errorf("plugins: core_api apply: %w", err)
	}
	return nil
}
