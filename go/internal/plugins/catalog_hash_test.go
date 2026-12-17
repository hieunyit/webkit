package plugins

import (
	"os"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// Approval hashes of plugins/inventory as of PR-03 (core_api catalog). The catalog changed how core_read is
// validated, not what the hash covers: an installed inventory must not go to pending_approval. If you change
// plugins/inventory/plugin.yaml on purpose, update both constants in the same commit as plugins.capabilities.json.
const (
	inventoryApprovalHash = "sha256v2:1422d4a9d295ae9f04b1b31aa4563099ed1e7ad9e910f27e8009b9d83996cba4"
	inventoryLegacyHash   = "sha256:0f592fa21fb4c950093b6f80a254c3721da774af967e17b80d074780cb96419c"
)

func TestPR03_InventoryApprovalHashUnchanged(t *testing.T) {
	raw, err := os.ReadFile("../../../plugins/inventory/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := module.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if h := m.ApprovalHash(); h != inventoryApprovalHash {
		t.Errorf("ApprovalHash of plugins/inventory = %s, want %s", h, inventoryApprovalHash)
	}
	if h := m.Capabilities.Hash(); h != inventoryLegacyHash {
		t.Errorf("legacy capabilities hash of plugins/inventory = %s, want %s", h, inventoryLegacyHash)
	}
	snap, err := os.ReadFile("../../../plugins.capabilities.json")
	if err != nil {
		t.Fatal(err)
	}
	g, err := ParseGitApprovals("", "", snap)
	if err != nil {
		t.Fatal(err)
	}
	if g.Hashes["inventory"] != inventoryApprovalHash {
		t.Errorf("plugins.capabilities.json hash of inventory = %s, want %s", g.Hashes["inventory"], inventoryApprovalHash)
	}
}
