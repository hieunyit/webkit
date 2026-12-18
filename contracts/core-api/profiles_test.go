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
	},
	// plan v2 A8: internal@1 plus the three reporting bundles; the first four bundles are internal@1's, unchanged
	"internal@2": {
		"iam.directory":        {CoreRead: []string{"users_public", "users_directory"}},
		"iam.groups":           {CoreRead: []string{"groups_public"}},
		"iam.membership":       {CoreRead: []string{"group_members_public", "group_member_counts"}},
		"notify.send":          {Notify: true},
		"reporting.iam":        {DatasetsRead: []string{"core.users_by_status"}},
		"reporting.security":   {DatasetsRead: []string{"core.logins_daily", "core.audit_daily"}},
		"reporting.operations": {DatasetsRead: []string{"core.jobs", "core.plugins"}},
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
			got[b.ID] = Bundle{CoreRead: b.CoreRead, Notify: b.Notify, DatasetsRead: b.DatasetsRead}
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
	if _, err := s.Lookup("internal"); err == nil || !strings.Contains(err.Error(), "internal@2") {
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

// TestCoreAPIDatasetBundles (plan v2 A8): the reporting bundles exist only in internal@2, no bundle grants every
// core dataset, and only the five catalog datasets are named.
func TestCoreAPIDatasetBundles(t *testing.T) {
	s := Profiles()
	for _, ref := range []string{"standard@1", "internal@1"} {
		p, _ := s.Lookup(ref)
		for _, b := range p.Bundles {
			if len(b.DatasetsRead) > 0 {
				t.Errorf("%s %s: released versions never gain datasets", ref, b.ID)
			}
		}
	}
	if _, err := s.Lookup("standard@2"); err == nil {
		t.Error("standard@2 is not offered (see profiles.yaml)")
	}
	p, _ := s.Lookup("internal@2")
	all := map[string]bool{}
	for _, b := range p.Bundles {
		if len(b.DatasetsRead) == len(Default().Datasets) {
			t.Errorf("bundle %s grants every core dataset", b.ID)
		}
		for _, d := range b.DatasetsRead {
			all[d] = true
		}
	}
	if len(all) != len(Default().Datasets) || len(Default().Datasets) != 5 {
		t.Errorf("bundles cover %v, catalog has %d datasets", all, len(Default().Datasets))
	}
	if e := s.UseError(p, "reporting.read"); !strings.Contains(e, "no bundle grants every core dataset") {
		t.Errorf("reporting.read: %q", e)
	}
	if e := s.UseError(mustProfile(t, "internal@1"), "reporting.iam"); !strings.Contains(e, "internal@2") {
		t.Errorf("reporting.iam in internal@1: %q", e)
	}
	for _, d := range Default().Datasets {
		if d.Risk != "L2" || len(d.Permissions) == 0 || d.Capability != "datasets_read:"+d.ID {
			t.Errorf("%s: %+v", d.ID, d)
		}
	}
	// an unknown dataset in a bundle is refused
	bad := strings.Replace(string(rawProfiles), "datasets_read: [core.users_by_status]", "datasets_read: [core.users_by_statu]", 1)
	if _, err := ProfilesFrom([]byte(bad), Default()); err == nil {
		t.Error("unknown dataset accepted in a bundle")
	}
}

func mustProfile(t *testing.T, ref string) Profile {
	t.Helper()
	p, err := Profiles().Lookup(ref)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestCoreAPILogicalCapabilities (plan v2 A7): an alias resolves to exactly the objects it maps to (plus the read
// functions granted with a view), never more; its mapping is frozen; widening it changes the effective set.
func TestCoreAPILogicalCapabilities(t *testing.T) {
	c := Default()
	if len(c.LogicalCapabilities) < 5 {
		t.Fatalf("logical capabilities: %d", len(c.LogicalCapabilities))
	}
	e, err := c.ResolveLogical("reporting.audit.aggregate")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(e.CoreRead, ",") != "stats_audit_daily" || strings.Join(e.ReadFunctions, ",") != "stats_audit_range" || len(e.DatasetsRead) != 0 {
		t.Fatalf("reporting.audit.aggregate resolves to %+v", e)
	}
	for _, l := range c.LogicalCapabilities {
		e, err := c.ResolveLogical(l.ID)
		if err != nil {
			t.Fatal(err)
		}
		// never more than maps_to: every resolved view/dataset is listed, every function is a read function of a listed view
		if len(e.CoreRead) != len(l.MapsTo.CoreRead) || len(e.DatasetsRead) != len(l.MapsTo.DatasetsRead) {
			t.Errorf("%s resolves to more or less than maps_to: %+v", l.ID, e)
		}
		for _, f := range e.ReadFunctions {
			o, _ := c.Lookup(f)
			if v, ok := o.ReadView(); !ok || !slicesContains(l.MapsTo.CoreRead, v) {
				t.Errorf("%s: function %s is not a read function of a mapped view", l.ID, f)
			}
		}
		if r := c.LogicalRisk(l); r > MaxBundleRisk {
			t.Errorf("%s: risk %s", l.ID, r)
		}
		if _, ok := Profiles().Lookup(l.ID); ok == nil || Profiles().UseError(mustProfile(t, "internal@2"), l.ID) == "" {
			t.Errorf("%s collides with a profile or bundle id", l.ID)
		}
	}
	if _, err := c.ResolveLogical("reporting.nothing.aggregate"); err == nil {
		t.Error("unknown logical capability resolved")
	}
	// widening: the same alias mapped to one more view resolves to a different set (the approval hash covers the
	// resolved set, so a manifest approved for the old mapping becomes pending_approval)
	wide := strings.Replace(string(Raw()), "maps_to: {core_read: [stats_audit_daily]}", "maps_to: {core_read: [stats_audit_daily, stats_jobs]}", 1)
	wc, err := Parse([]byte(wide))
	if err != nil {
		t.Fatal(err)
	}
	we, _ := wc.ResolveLogical("reporting.audit.aggregate")
	if strings.Join(we.CoreRead, ",") == strings.Join(e.CoreRead, ",") {
		t.Error("widened mapping resolves to the same set")
	}
	// the freeze record notices it
	frozen, err := Profiles().ProfilesFrozen(wc, Profiles().CLICatalog(c))
	if err != nil || len(frozen) != 1 || !strings.Contains(frozen[0], "reporting.audit.aggregate") {
		t.Errorf("freeze of logical mapping: %v %v", frozen, err)
	}
	// bad entries
	for name, edit := range map[string]func(string) string{
		"unknown view": func(s string) string {
			return strings.Replace(s, "core_read: [stats_jobs]}", "core_read: [stats_job]}", 1)
		},
		"L3 view": func(s string) string {
			return strings.Replace(s, "core_read: [stats_jobs]}", "core_read: [users_contact]}", 1)
		},
		"unknown dataset": func(s string) string {
			return strings.Replace(s, "maps_to: {core_read: [stats_jobs]}", "maps_to: {datasets_read: [core.nope]}", 1)
		},
		"object name": func(s string) string { return strings.Replace(s, "id: reporting.jobs.aggregate", "id: stats_jobs", 1) },
		"no scope": func(s string) string {
			return strings.Replace(s, "scope: Every module's jobs, counts only. Same data as stats_jobs.", "scope: \"\"", 1)
		},
	} {
		if _, err := Parse([]byte(edit(string(Raw())))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func slicesContains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
