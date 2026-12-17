package module

import (
	"os"
	"strings"
	"testing"
)

// TestG11_CoreReadMustNameACatalogView: capabilities.core_read is checked against contracts/core-api/catalog.yaml at
// parse time (a typo used to surface only in the migrate job); every view of the catalog stays valid.
func TestG11_CoreReadMustNameACatalogView(t *testing.T) {
	base := p1Base + "  core_read: [%s]\n"
	if !strings.Contains(p1Base, "capabilities:\n") || !strings.HasSuffix(p1Base, "\n") {
		t.Fatalf("p1Base layout changed:\n%s", p1Base)
	}
	all := "users_public, users_contact, groups_public, group_members_public, users_directory, group_member_counts, " +
		"stats_users_by_status, stats_logins_daily, stats_audit_daily, stats_jobs, stats_plugins"
	if _, err := ParseManifest([]byte(strings.Replace(base, "%s", all, 1))); err != nil {
		t.Fatalf("every catalog view must stay valid: %v", err)
	}
	for _, bad := range []string{"users_publc", "audit_append", "core_users", "users"} {
		_, err := ParseManifest([]byte(strings.Replace(base, "%s", bad, 1)))
		if err == nil || !strings.Contains(err.Error(), `capabilities.core_read: "`+bad+`" is not a core_api view`) ||
			!strings.Contains(err.Error(), "contracts/core-api/catalog.yaml") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// the shipped manifests keep parsing
	raw, err := os.ReadFile("../../plugins/inventory/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseManifest(raw); err != nil {
		t.Fatal(err)
	}
}
