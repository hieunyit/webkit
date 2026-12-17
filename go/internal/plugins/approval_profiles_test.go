package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// profileFixtures is tools/webkit-plugin/test/fixtures/profiles/expected.json, written by the CLI test
// (profiles.test.mjs, WEBKIT_PROFILE_FIXTURES_UPDATE=1) and checked here against the Go implementation (PR-06).
type profileFixtures struct {
	Fixtures map[string]struct {
		File             string          `json:"file"`
		ID               string          `json:"id"`
		Canonical        string          `json:"canonical"`
		CapabilitiesHash string          `json:"capabilities_hash"`
		ApprovalHash     string          `json:"approval_hash"`
		Snapshot         json.RawMessage `json:"snapshot"`
	} `json:"fixtures"`
	Equal    [][]string `json:"equal"`
	Rejected map[string]struct {
		YAML  string `json:"yaml"`
		Error string `json:"error"`
	} `json:"rejected"`
}

const repoRoot = "../../.."

func loadProfileFixtures(t *testing.T) profileFixtures {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot, "tools/webkit-plugin/test/fixtures/profiles/expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f profileFixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Fixtures) < 6 || len(f.Rejected) < 5 {
		t.Fatalf("fixtures incomplete: %d manifests, %d rejected", len(f.Fixtures), len(f.Rejected))
	}
	return f
}

// TestPR06_GoCLIParity: for every shared fixture manifest, the Go canonical form, legacy hash and approval hash are the
// ones the CLI computed, and the CLI's plugins.capabilities.json entry gives the same approval hash through
// ParseGitApprovals (so approval_mode git approves exactly what the manifest declares).
func TestPR06_GoCLIParity(t *testing.T) {
	f := loadProfileFixtures(t)
	for name, fx := range f.Fixtures {
		raw, err := os.ReadFile(filepath.Join(repoRoot, fx.File))
		if err != nil {
			t.Fatal(err)
		}
		m, err := module.ParseManifest(raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		canon, _ := json.Marshal(m.Capabilities.Canonical())
		if string(canon) != fx.Canonical {
			t.Errorf("%s: canonical capabilities differ\n go: %s\ncli: %s", name, canon, fx.Canonical)
		}
		if h := m.Capabilities.Hash(); h != fx.CapabilitiesHash {
			t.Errorf("%s: capabilities hash go %s, cli %s", name, h, fx.CapabilitiesHash)
		}
		if h := m.ApprovalHash(); h != fx.ApprovalHash {
			t.Errorf("%s: approval hash go %s, cli %s", name, h, fx.ApprovalHash)
		}
		doc, _ := json.Marshal(map[string]any{"plugins": map[string]json.RawMessage{fx.ID: fx.Snapshot}})
		g, err := ParseGitApprovals("", "", doc)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if g.Hashes[fx.ID] != fx.ApprovalHash {
			t.Errorf("%s: snapshot entry hashes to %s, manifest to %s", name, g.Hashes[fx.ID], fx.ApprovalHash)
		}
	}
	if fx := f.Fixtures["inventory"]; fx.ApprovalHash != inventoryApprovalHash || fx.CapabilitiesHash != inventoryLegacyHash {
		t.Errorf("inventory fixture hashes %s / %s", fx.ApprovalHash, fx.CapabilitiesHash)
	}
	for _, group := range f.Equal {
		for _, name := range group[1:] {
			a, b := f.Fixtures[group[0]], f.Fixtures[name]
			if a.ApprovalHash != b.ApprovalHash || a.Canonical != b.Canonical || string(a.Snapshot) != string(b.Snapshot) {
				t.Errorf("%s and %s declare the same effective set but differ", group[0], name)
			}
		}
	}
	for name, r := range f.Rejected {
		_, err := module.ParseManifest([]byte(r.YAML))
		if err == nil || !strings.Contains(err.Error(), r.Error) {
			t.Errorf("%s: want an error containing %q, got %v", name, r.Error, err)
		}
	}
}

// TestPR06_ProfileExpansion: capabilities.use becomes explicit capabilities before anything reads them; use and
// profile never reach the canonical form, the approved set or the API JSON.
func TestPR06_ProfileExpansion(t *testing.T) {
	m, err := module.ParseManifest([]byte("id: demo\nname: {vi: D, en: D}\nversion: 1.0.0\nprofile: internal@1\n" +
		"capabilities:\n  use: [iam.membership, notify.send]\n  core_read: [users_public, group_members_public]\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := m.Capabilities
	if strings.Join(c.CoreRead, ",") != "users_public,group_members_public,group_member_counts" || !c.Notify {
		t.Fatalf("expanded: %+v", c)
	}
	b, _ := json.Marshal(c.Canonical())
	if strings.Contains(string(b), `"use"`) || strings.Contains(string(b), "internal@1") {
		t.Fatalf("canonical JSON carries the profile form: %s", b)
	}
	// idempotent
	if err := m.ExpandProfile(); err != nil || len(m.Capabilities.CoreRead) != 3 {
		t.Fatalf("second expansion: %v %v", err, m.Capabilities.CoreRead)
	}
	// a remote or trusted plugin cannot use a profile (no trust change through a profile)
	for _, iso := range []string{"trusted", "remote"} {
		_, err := module.ParseManifest([]byte("id: demo\nname: {vi: D, en: D}\nversion: 1.0.0\nisolation: " + iso +
			"\napproval_mode: " + map[string]string{"trusted": "git", "remote": "ui"}[iso] + "\nprofile: standard@1\n"))
		if err == nil || !strings.Contains(err.Error(), "isolation: isolated") {
			t.Errorf("%s: %v", iso, err)
		}
	}
}
