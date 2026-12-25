package module

import "testing"

// TestP_7_ApprovalHashCoversSecurityFields (review M1): every security-relevant manifest field changes the approval
// hash, not only the capabilities; the legacy capabilities hash does not move.
func TestP_7_ApprovalHashCoversSecurityFields(t *testing.T) {
	base, err := ParseManifest([]byte(p1Base))
	if err != nil {
		t.Fatal(err)
	}
	h := base.ApprovalHash()
	if len(h) < len(ApprovalHashPrefix) || h[:len(ApprovalHashPrefix)] != ApprovalHashPrefix {
		t.Fatalf("hash %q", h)
	}
	no := false
	for name, mut := range map[string]func(m *PluginManifest){
		"can_disable":       func(m *PluginManifest) { m.CanDisable = &no },
		"critical":          func(m *PluginManifest) { m.Critical = true },
		"security_relevant": func(m *PluginManifest) { m.SecurityRelevant = !m.SecurityRelevant },
		"default_enabled":   func(m *PluginManifest) { m.DefaultEnabled = !m.DefaultEnabled },
		"requires":          func(m *PluginManifest) { m.Requires = append(m.Requires, "other") },
		"provides_services": func(m *PluginManifest) { m.ProvidesServices = []string{"demo.x"} },
		"requires_services": func(m *PluginManifest) { m.RequiresServices = []string{"billing.invoices"} },
		"limits":            func(m *PluginManifest) { m.Limits.DBPool = 7 },
		"csv_lists":         func(m *PluginManifest) { m.Backend.CSVLists = []string{"/demo"} },
		"webkit_compat":     func(m *PluginManifest) { m.WebkitCompat = "*" },
		"egress": func(m *PluginManifest) {
			m.Capabilities.Egress = append(m.Capabilities.Egress, EgressRule{Host: "evil.example.com"})
		},
		"core_read": func(m *PluginManifest) { m.Capabilities.CoreRead = []string{"users_contact"} },
		"notify":    func(m *PluginManifest) { m.Capabilities.Notify = !m.Capabilities.Notify },
		"secrets":   func(m *PluginManifest) { m.Capabilities.Secrets = []string{"WEBKIT_PLUGIN_DEMO_X"} },
		"routes":    func(m *PluginManifest) { m.Capabilities.Routes = append(m.Capabilities.Routes, "/demo2") },
	} {
		m, _ := ParseManifest([]byte(p1Base))
		legacy := m.Capabilities.Hash()
		mut(m)
		if m.ApprovalHash() == h {
			t.Errorf("%s: approval hash unchanged", name)
		}
		if name == "can_disable" && m.Capabilities.Hash() != legacy {
			t.Errorf("legacy capabilities hash moved on a non-capability field")
		}
	}
	// Order of lists does not matter.
	a, _ := ParseManifest([]byte(p1Base))
	b, _ := ParseManifest([]byte(p1Base))
	a.Requires, b.Requires = []string{"x1", "x2"}, []string{"x2", "x1"}
	if a.ApprovalHash() != b.ApprovalHash() {
		t.Error("approval hash depends on list order")
	}
}
