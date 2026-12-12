package plugins

import (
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
	if c.MaxRateLimit != 5000 {
		t.Fatalf("default plugins.max_rate_limit: %v", c.MaxRateLimit)
	}
	if TierDBPool(module.TierHeavy, 8) != 8 || TierDBPool(module.TierLight, 8) != 2 || TierDBPool("", 3) != 3 {
		t.Fatal("TierDBPool")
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
