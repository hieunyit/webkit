package module

import (
	"encoding/json"
	"strings"
	"testing"
)

const r1Base = `
id: demo
name: {vi: Demo, en: Demo}
version: 1.0.0
`

// TestR_1_ManifestIsolationRules: isolation/approval_mode/tier defaults and the static rules of plugin-contract §R.1.
func TestR_1_ManifestIsolationRules(t *testing.T) {
	m, err := ParseManifest([]byte(r1Base))
	if err != nil {
		t.Fatal(err)
	}
	if m.EffectiveIsolation() != IsolationIsolated || m.EffectiveApprovalMode() != ApprovalGit || m.EffectiveTier() != TierStandard {
		t.Fatalf("defaults: %s %s %s", m.EffectiveIsolation(), m.EffectiveApprovalMode(), m.EffectiveTier())
	}
	if m, err := ParseManifest([]byte(r1Base + "isolation: remote\n")); err != nil || m.EffectiveApprovalMode() != ApprovalUI {
		t.Fatalf("remote defaults to ui: %v", err)
	}
	if _, err := ParseManifest([]byte(r1Base + "isolation: trusted\ntier: heavy\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseManifest([]byte(r1Base + "requires: [inv]\ncapabilities:\n  plugin_read: [inv.summary]\n  exports: [totals]\n  core_references: [users, groups]\n")); err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		"isolation: trusted\napproval_mode: ui\n":                         "trusted requires approval_mode: git",
		"isolation: remote\napproval_mode: git\n":                         "remote requires approval_mode: ui",
		"isolation: sandbox\n":                                            "isolation",
		"tier: huge\n":                                                    "tier",
		"approval_mode: auto\n":                                           "approval_mode",
		"capabilities:\n  plugin_read: [inv.summary]\n":                   "needs \"inv\" in requires",
		"requires: [inv]\ncapabilities:\n  plugin_read: [inv]\n":          "<plugin>.<table_or_view>",
		"capabilities:\n  plugin_read: [demo.x]\n":                        "names the plugin itself",
		"capabilities:\n  core_references: [roles]\n":                     "users or groups",
		"capabilities:\n  exports: [Bad-Name]\n":                          "exports",
		"isolation: trusted\ncapabilities:\n  core_references: [users]\n": "isolated only",
		"isolation: trusted\ncapabilities:\n  human_tx: true\n":           "human_tx is for isolation: isolated only",
		"isolation: remote\ncapabilities:\n  exports: [x]\n":              "isolated only",
	}
	for extra, want := range bad {
		if _, err := ParseManifest([]byte(r1Base + extra)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", extra, err, want)
		}
	}
	if _, err := ParseManifest([]byte(strings.Replace(r1Base, "id: demo", "id: demo_api", 1))); err == nil {
		t.Error("an id ending in _api must be refused (schema <id>_api is the export schema)")
	}
}

// TestR_1_ApprovalHashStable: a manifest that does not use the R1 fields keeps its approval hash (no re-approval
// after an upgrade); each R1 field, once set, is covered by the hash.
func TestR_1_ApprovalHashStable(t *testing.T) {
	m, _ := ParseManifest([]byte(r1Base))
	b, _ := json.Marshal(m.Capabilities.Canonical())
	for _, k := range []string{"plugin_read", "exports", "core_references"} {
		if strings.Contains(string(b), `"`+k+`"`) {
			t.Fatalf("canonical capabilities without %s must not mention it: %s", k, b)
		}
	}
	h := m.ApprovalHash()
	for _, extra := range []string{"isolation: isolated\n", "tier: standard\n", "approval_mode: git\n",
		"capabilities:\n  exports: [x]\n", "capabilities:\n  core_references: [users]\n"} {
		m2, err := ParseManifest([]byte(r1Base + extra))
		if err != nil {
			t.Fatal(err)
		}
		if m2.ApprovalHash() == h {
			t.Errorf("%q does not change the approval hash", extra)
		}
	}
}
