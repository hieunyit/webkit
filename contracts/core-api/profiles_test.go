package corecatalog

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// releasedProfiles is the expansion of every released profile version, written out by hand: a released version never
// changes (plan v2 §2.2 "Profile không tự động nhận thêm quyền khi framework nâng cấp"). Editing an entry here is
// changing what installed plugins were approved for; add <id>@<version+1> to profiles.yaml instead.
var releasedProfiles = map[string]map[string]Bundle{
	"standard@1": {
		"iam.directory": {CoreRead: []string{"users_public", "users_directory"}},
		"iam.groups":    {CoreRead: []string{"groups_public"}},
		"notify.send":   {Notify: true},
	},
	"internal@1": {
		"iam.directory":  {CoreRead: []string{"users_public", "users_directory"}},
		"iam.groups":     {CoreRead: []string{"groups_public"}},
		"iam.membership": {CoreRead: []string{"group_members_public", "group_member_counts"}},
		"notify.send":    {Notify: true},
		"reporting.system_stats": {CoreRead: []string{"stats_users_by_status", "stats_logins_daily", "stats_audit_daily",
			"stats_jobs", "stats_plugins"}},
	},
}

func TestCoreAPIProfilesReleasedVersionsUnchanged(t *testing.T) {
	s := Profiles()
	for ref, want := range releasedProfiles {
		p, err := s.Lookup(ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		got := map[string]Bundle{}
		for _, b := range p.Bundles {
			got[b.ID] = Bundle{CoreRead: b.CoreRead, Notify: b.Notify}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s expands to %+v, want %+v: a released profile version never changes", ref, got, want)
		}
	}
	// no bundle of any profile grants L3+ (users_contact)
	for _, p := range s.Profiles {
		for _, b := range p.Bundles {
			if r := b.Risk(Default()); r > MaxBundleRisk {
				t.Errorf("%s %s: risk %s", p.Ref(), b.ID, r)
			}
			for _, v := range b.CoreRead {
				if v == "users_contact" {
					t.Errorf("%s %s grants users_contact", p.Ref(), b.ID)
				}
			}
		}
	}
}

func TestCoreAPIProfilesLookup(t *testing.T) {
	s := Profiles()
	if _, err := s.Lookup("internal"); err == nil || !strings.Contains(err.Error(), "internal@1") {
		t.Errorf("bare profile id: %v", err)
	}
	if _, err := s.Lookup("internal@9"); err == nil {
		t.Error("unknown version accepted")
	}
	p, err := s.Lookup("standard@1")
	if err != nil {
		t.Fatal(err)
	}
	if e := s.UseError(p, "iam.membership"); !strings.Contains(e, "internal@1") {
		t.Errorf("bundle of another profile: %q", e)
	}
	if e := s.UseError(p, "storage.files"); !strings.Contains(e, "capabilities.storage") {
		t.Errorf("unsupported bundle: %q", e)
	}
	if e := s.UseError(p, "iam.directory"); e != "" {
		t.Errorf("valid bundle: %q", e)
	}
}

func TestCoreAPIProfilesRejectBadEntries(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"L3 view in a bundle": func(s string) string {
			return strings.Replace(s, "core_read: [groups_public]", "core_read: [groups_public, users_contact]", 1)
		},
		"unknown view":   func(s string) string { return strings.Replace(s, "[groups_public]", "[groups_publc]", 1) },
		"max_risk L3":    func(s string) string { return strings.Replace(s, "max_risk: L2", "max_risk: L3", 1) },
		"risk above max": func(s string) string { return strings.Replace(s, "max_risk: L2", "max_risk: L1", 1) },
		"same id, other grants": func(s string) string {
			return strings.Replace(s, "core_read: [groups_public]", "core_read: [groups_public, users_public]", 1)
		},
		"unknown key":      func(s string) string { return strings.Replace(s, "max_risk: L2", "max_risk: L2\n    auto: true", 1) },
		"empty bundle":     func(s string) string { return strings.Replace(s, "        notify: true", "        notify: false", 1) },
		"duplicate bundle": func(s string) string { return strings.Replace(s, "id: iam.groups", "id: iam.directory", 1) },
	} {
		if _, err := ProfilesFrom([]byte(edit(string(rawProfiles))), Default()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestCoreAPIGeneratedFilesProfiles is the drift check of the files generated from profiles.yaml and catalog.yaml for
// the CLI and the admin UI (PR-06), and the freeze of released profile versions. Its name starts with
// TestCoreAPIGeneratedFiles so `make core-api-gen` (WEBKIT_CORE_API_UPDATE=1) rewrites them too.
func TestCoreAPIGeneratedFilesProfiles(t *testing.T) {
	c, s := Default(), Profiles()
	update := os.Getenv("WEBKIT_CORE_API_UPDATE") == "1"
	read := func(rel string) []byte {
		b, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil && (!update || !os.IsNotExist(err) || rel == PluginSchemaFile) {
			t.Fatal(err)
		}
		return b
	}
	frozen, err := s.ProfilesFrozen(c, read(CLICatalogFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(frozen) > 0 && (!update || os.Getenv("WEBKIT_CORE_API_ALLOW_BREAKING") != "1") {
		t.Fatalf("released profile versions changed against %s:\n  %s\n(add a new profile version instead; to record it "+
			"anyway: WEBKIT_CORE_API_ALLOW_BREAKING=1 make core-api-gen)", CLICatalogFile, strings.Join(frozen, "\n  "))
	}
	schema, err := s.PluginSchemaProfiles(read(PluginSchemaFile))
	if err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string][]byte{CLICatalogFile: s.CLICatalog(c), WebCatalogFile: c.WebCatalog(), PluginSchemaFile: schema} {
		if bytes.Equal(read(rel), want) {
			continue
		}
		if update {
			if err := os.WriteFile(filepath.Join(repoRoot, rel), want, 0o644); err != nil {
				t.Fatal(err)
			}
			t.Logf("wrote %s", rel)
			continue
		}
		t.Errorf("%s is stale against contracts/core-api/catalog.yaml or profiles.yaml: run make core-api-gen", rel)
	}
}
