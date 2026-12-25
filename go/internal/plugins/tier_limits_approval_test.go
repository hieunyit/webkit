package plugins

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// TestR_1_TierLimits: tier defaults, manifest overrides, core ceilings (plugin-contract §R.7).
func TestR_1_TierLimits(t *testing.T) {
	c := Config{}
	c.defaults()
	c.MaxDBPool, c.MaxJobWorkers = 8, 4
	std := c.effective(module.PluginLimits{}, "")
	if std.Tier != module.TierStandard || std.DBPool != 4 || std.Concurrency != 64 || std.RateLimit != 500 || std.Burst != 1000 || std.JobWorkers != 2 {
		t.Fatalf("standard: %+v", std)
	}
	light := c.effective(module.PluginLimits{}, module.TierLight)
	if light.DBPool != 2 || light.RateLimit != 200 || light.Concurrency != 16 || light.JobWorkers != 1 {
		t.Fatalf("light: %+v", light)
	}
	heavy := c.effective(module.PluginLimits{}, module.TierHeavy)
	if heavy.DBPool != 8 || heavy.Concurrency != 256 || heavy.JobWorkers != 4 || heavy.RateLimit != 2000 {
		t.Fatalf("heavy: %+v", heavy)
	}
	o := c.effective(module.PluginLimits{DBPool: 50, RateLimit: 9000, Concurrency: 3, Timeout: time.Second}, module.TierLight)
	if o.DBPool != 8 || o.RateLimit != 5000 || o.Burst != 10000 || o.Concurrency != 3 || o.Timeout != time.Second {
		t.Fatalf("overrides clamped by the core ceilings: %+v", o)
	}
	if b := c.effective(module.PluginLimits{Burst: 1 << 30}, ""); b.RateLimit != 500 || b.Burst != 10000 {
		t.Fatalf("burst clamped to twice the rate ceiling: %+v", b)
	}
	if c.MaxRateLimit != 5000 {
		t.Fatalf("default plugins.max_rate_limit: %v", c.MaxRateLimit)
	}
	if TierDBPool(module.TierHeavy, 8) != 8 || TierDBPool(module.TierLight, 8) != 2 || TierDBPool("", 3) != 3 {
		t.Fatal("TierDBPool")
	}
}

// TestR_1_LegacyApprovalOnlyForDefaults: a pre-P7 approval hash covers the capabilities alone; anything else of the
// manifest that raises what the plugin may do (or a new version) needs a new approval.
func TestR_1_LegacyApprovalOnlyForDefaults(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*module.PluginManifest)
		want bool
	}{
		"same":         {func(*module.PluginManifest) {}, true},
		"trusted":      {func(m *module.PluginManifest) { m.Isolation = module.IsolationTrusted }, false},
		"critical":     {func(m *module.PluginManifest) { m.Critical = true }, false},
		"limits":       {func(m *module.PluginManifest) { m.Limits.DBPool = 8 }, false},
		"dependencies": {func(m *module.PluginManifest) { m.Dependencies = append(m.Dependencies, "example.com/x") }, false},
		"heavy":        {func(m *module.PluginManifest) { m.Tier = module.TierHeavy }, false},
		"version":      {func(m *module.PluginManifest) { m.Version = "1.0.1" }, false},
		"capabilities": {func(m *module.PluginManifest) { m.Capabilities.CoreRead = []string{"users_public"} }, false},
	} {
		m := &module.PluginManifest{Version: "1.0.0"}
		caps, err := json.Marshal(m.Capabilities)
		if err != nil {
			t.Fatal(err)
		}
		r := Row{VersionInstalled: "1.0.0", ApprovedHash: m.Capabilities.Hash(), Approved: caps}
		c.edit(m)
		if got := legacyApproved(&Plugin{Manifest: m}, r); got != c.want {
			t.Errorf("%s: carried over = %v", name, got)
		}
	}
}

// TestR_1_GitSnapshotMatchesManifest: the committed plugins.capabilities.json (written by `webkit-plugin sync`)
// yields the approval hash of the compiled inventory manifest, so approval_mode git approves it at startup; any
// change of an approval field makes them differ.
func TestR_1_GitSnapshotMatchesManifest(t *testing.T) {
	file, err := os.ReadFile("../../../plugins.capabilities.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../plugins/inventory/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := module.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	g, err := ParseGitApprovals("f", "c", file)
	if err != nil {
		t.Fatal(err)
	}
	if g.Hashes["inventory"] != m.ApprovalHash() {
		t.Fatalf("snapshot hash %s != manifest %s: run webkit-plugin sync", g.Hashes["inventory"], m.ApprovalHash())
	}
	m.Tier = module.TierHeavy
	if g.Hashes["inventory"] == m.ApprovalHash() {
		t.Fatal("a tier change must not match the committed snapshot")
	}
}
