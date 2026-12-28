package corecatalog

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const repoRoot = "../.."

// TestCoreAPICatalogParses: the embedded catalog is valid and lists the 11 views and 4 functions of today.
func TestCoreAPICatalogParses(t *testing.T) {
	c, err := Parse(rawCatalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Views()) != 11 || len(c.Functions()) < 13 {
		t.Fatalf("views %d, functions %d", len(c.Views()), len(c.Functions()))
	}
	if !IsView("users_contact") || IsView("users_publc") || IsView("audit_append") {
		t.Fatal("IsView")
	}
	o, _ := c.Lookup("users_contact")
	if o.Risk != "L3" || !slices.Contains(o.PersonalData, "email") {
		t.Fatalf("users_contact must be L3 personal data: %+v", o)
	}
	// every migration the catalog names exists
	for _, o := range c.Objects {
		for _, m := range []string{o.IntroducedIn, o.DefinedIn} {
			src, err := os.ReadFile(filepath.Join(repoRoot, "go/internal/migrations/core", m))
			if err != nil {
				t.Fatalf("%s: %v", o.ID, err)
			}
			if !bytes.Contains(src, []byte("core_api."+o.ID)) {
				t.Errorf("%s: %s does not mention core_api.%s", o.ID, m, o.ID)
			}
		}
	}
}

func TestCoreAPICatalogRejectsBadEntries(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"unknown key": func(s string) string {
			return strings.Replace(s, "    version: 1\n", "    version: 1\n    extra: 1\n", 1)
		},
		"duplicate id":      func(s string) string { return strings.Replace(s, "id: users_contact", "id: users_public", 1) },
		"bad risk":          func(s string) string { return strings.Replace(s, "risk: L3", "risk: high", 1) },
		"revoked lifecycle": func(s string) string { return strings.Replace(s, "{status: stable}", "{status: revoked}", 1) },
		"wrong capability": func(s string) string {
			return strings.Replace(s, "core_read:users_contact", "core_read:users_public", 1)
		},
		"obligation+active": func(s string) string { return strings.Replace(s, "requires_active: false", "requires_active: true", 1) },
		// PR-04: a function is never granted to every plugin role, and names a capability pluginiso knows
		"function all_plugins": func(s string) string {
			return strings.Replace(s, "    grant: capability\n", "    grant: all_plugins\n", 1)
		},
		"function core_read": func(s string) string {
			return strings.Replace(s, "    grant: capability\n", "    grant: core_read\n", 1)
		},
		"unknown capability": func(s string) string {
			return strings.Replace(s, "capability: events_publish", "capability: users_search", 1)
		},
		// PR-07: a read function names a catalog view, gates like it and returns a table with its columns
		"read function unknown view": func(s string) string {
			return strings.Replace(s, "capability: core_read:users_directory\n    grant: capability", "capability: core_read:users_secret\n    grant: capability", 1)
		},
		"read function caller guard": func(s string) string {
			return strings.Replace(s, "capability: core_read:users_directory\n    grant: capability\n    guard: core.plugin_may_read",
				"capability: core_read:users_directory\n    grant: capability\n    guard: core.plugin_caller", 1)
		},
		"read function lifecycle": func(s string) string {
			return strings.Replace(s, "capability: core_read:groups_public\n    grant: capability\n    guard: core.plugin_may_read\n    risk: L1\n    personal_data: []\n    requires_active: false",
				"capability: core_read:groups_public\n    grant: capability\n    guard: core.plugin_may_read\n    risk: L1\n    personal_data: []\n    requires_active: true", 1)
		},
		// PR-07/PR-09: a read function names a catalog view, gates like it and returns a table with its columns
		"stats read function unknown view": func(s string) string {
			return strings.Replace(s, "capability: core_read:stats_audit_daily\n    grant: capability", "capability: core_read:stats_audit\n    grant: capability", 1)
		},
		"stats read function caller guard": func(s string) string {
			return strings.Replace(s, "capability: core_read:stats_audit_daily\n    grant: capability\n    guard: core.plugin_may_read",
				"capability: core_read:stats_audit_daily\n    grant: capability\n    guard: core.plugin_caller", 1)
		},
		"stats read function lifecycle": func(s string) string {
			return strings.Replace(s, "capability: core_read:stats_logins_daily\n    grant: capability\n    guard: core.plugin_may_read\n    risk: L2\n    personal_data: []\n    requires_active: true",
				"capability: core_read:stats_logins_daily\n    grant: capability\n    guard: core.plugin_may_read\n    risk: L2\n    personal_data: []\n    requires_active: false", 1)
		},
		// PR-14A: personal_data is a closed set (same as catalog.schema.json) without duplicates
		"unknown personal_data": func(s string) string {
			return strings.Replace(s, "personal_data: [membership]", "personal_data: [phone]", 1)
		},
		"duplicate personal_data": func(s string) string {
			return strings.Replace(s, "personal_data: [membership]", "personal_data: [membership, membership]", 1)
		},
		"table without columns": func(s string) string {
			return strings.Replace(s, "      returns: table\n      columns:\n", "      returns: table\n      zz:\n", 1)
		},
	} {
		if _, err := Parse([]byte(edit(string(rawCatalog)))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestCoreAPIGeneratedFiles is the drift check of every file generated from catalog.yaml. With
// WEBKIT_CORE_API_UPDATE=1 (make core-api-gen) it rewrites them instead; it refuses to record a breaking change in
// compatibility.yaml unless WEBKIT_CORE_API_ALLOW_BREAKING=1.
func TestCoreAPIGeneratedFiles(t *testing.T) {
	c := Default()
	update := os.Getenv("WEBKIT_CORE_API_UPDATE") == "1"
	read := func(rel string) []byte {
		b, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil && (!update || rel != CompatibilityFile || !os.IsNotExist(err)) {
			t.Fatal(err)
		}
		return b
	}
	compat := read(CompatibilityFile)
	if len(compat) > 0 {
		old, err := ParseSnapshot(compat)
		if err != nil {
			t.Fatal(err)
		}
		if br := Compatible(old, c.Snapshot()); len(br) > 0 && (!update || os.Getenv("WEBKIT_CORE_API_ALLOW_BREAKING") != "1") {
			t.Fatalf("breaking change of the core_api contract against %s:\n  %s\n(plan v2 §10: deprecate, then add a new "+
				"object; to record it anyway: WEBKIT_CORE_API_ALLOW_BREAKING=1 make core-api-gen)", CompatibilityFile, strings.Join(br, "\n  "))
		}
	}
	schema, err := c.PluginSchema(read(PluginSchemaFile))
	if err != nil {
		t.Fatal(err)
	}
	generated := map[string][]byte{CompatibilityFile: c.Snapshot().Render(), PluginSchemaFile: schema}
	for _, rel := range []string{DocsFileEN, DocsFileVI} {
		if generated[rel], err = c.Docs(rel, read(rel)); err != nil {
			t.Fatal(err)
		}
	}
	for rel, want := range generated {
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
		t.Errorf("%s is stale against contracts/core-api/catalog.yaml: run make core-api-gen", rel)
	}
	// the generated snapshot parses back to the same value (the renderer writes valid YAML)
	back, err := ParseSnapshot(c.Snapshot().Render())
	if err != nil || len(Compatible(back, c.Snapshot())) > 0 || len(back.Objects) != len(c.Objects) {
		t.Fatalf("snapshot round trip: %v", err)
	}
}

// TestCoreAPICompatibleWithBase checks the catalog against the compatibility.yaml of another revision, given in
// WEBKIT_CORE_API_BASE_SNAPSHOT (make core-api-compat BASE=<ref>). Skipped without it.
func TestCoreAPICompatibleWithBase(t *testing.T) {
	f := os.Getenv("WEBKIT_CORE_API_BASE_SNAPSHOT")
	if f == "" {
		t.Skip("WEBKIT_CORE_API_BASE_SNAPSHOT not set")
	}
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	old, err := ParseSnapshot(raw)
	if err != nil {
		t.Fatal(err)
	}
	if br := Compatible(old, Default().Snapshot()); len(br) > 0 {
		t.Fatalf("breaking changes against the base snapshot:\n  %s", strings.Join(br, "\n  "))
	}
}

func TestCoreAPICompatibleRules(t *testing.T) {
	base := Default().Snapshot()
	clone := func() Snapshot {
		s := Snapshot{Schema: base.Schema}
		for _, o := range base.Objects {
			o.Shape = slices.Clone(o.Shape)
			s.Objects = append(s.Objects, o)
		}
		return s
	}
	if br := Compatible(base, clone()); br != nil {
		t.Fatal(br)
	}
	added := clone()
	added.Objects = append(added.Objects, SnapshotObject{ID: "zz_added", Kind: KindFunction, Version: 1, Status: StatusExperimental})
	if br := Compatible(base, added); br != nil {
		t.Fatalf("an addition is compatible: %v", br)
	}
	// PR-04: all_plugins -> capability is a compatible tightening (the snapshot of PR-03 recorded all_plugins)
	loose := clone()
	for i := range loose.Objects {
		if loose.Objects[i].Kind == KindFunction {
			if base.Objects[i].Grant != GrantCapability {
				t.Fatalf("%s: grant %s", base.Objects[i].ID, base.Objects[i].Grant)
			}
			loose.Objects[i].Grant = GrantAllPlugins
		}
	}
	if br := Compatible(loose, base); br != nil {
		t.Fatalf("all_plugins -> capability must be compatible: %v", br)
	}
	cases := map[string]func(*Snapshot){
		"grant widened": func(s *Snapshot) { s.Objects[len(s.Objects)-1].Grant = GrantAllPlugins },
		"view widened":  func(s *Snapshot) { s.Objects[0].Grant = GrantAllPlugins },
		"removed":       func(s *Snapshot) { s.Objects = s.Objects[1:] },
		"widened":       func(s *Snapshot) { s.Objects[0].Shape = append(s.Objects[0].Shape, "email citext") },
		"retyped":       func(s *Snapshot) { s.Objects[0].Shape[0] = "id text" },
		"version":       func(s *Snapshot) { s.Objects[0].Version = 2 },
		"kind":          func(s *Snapshot) { s.Objects[0].Kind = KindFunction },
		"unstable":      func(s *Snapshot) { s.Objects[0].Status = StatusExperimental },
		"signature": func(s *Snapshot) {
			last := len(s.Objects) - 1
			s.Objects[last].Shape[len(s.Objects[last].Shape)-1] = "returns void"
		},
	}
	for name, edit := range cases {
		s := clone()
		edit(&s)
		if len(Compatible(base, s)) == 0 {
			t.Errorf("%s: not reported as breaking", name)
		}
	}
	// a deprecated object may go
	dep := clone()
	dep.Objects[0].Status = StatusDeprecated
	gone := clone()
	gone.Objects = gone.Objects[1:]
	if br := Compatible(dep, gone); br != nil {
		t.Fatalf("removing a deprecated object: %v", br)
	}
}

// TestCoreAPIFunctionSignaturesPinned: the first function signatures derived from the catalog are byte-for-byte the
// ones pluginiso.Provision granted before the catalog existed (same GRANT EXECUTE spelling in the DBA script; later
// functions follow them); since PR-04 each is granted only to the plugin roles whose manifest gives its capability.
func TestCoreAPIFunctionSignaturesPinned(t *testing.T) {
	want := []string{"core_api.publish_event(uuid, text, jsonb)",
		"core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid)",
		"core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, " +
			"uuid, text, bytea, text, text, text, text, boolean, bytea)",
		"core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb)"}
	if got := FunctionSignatures(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("FunctionSignatures:\n got %q\nwant %q", got, want)
	}
	wantViews := []string{"users_public", "users_contact", "groups_public", "group_members_public",
		"users_directory", "group_member_counts",
		"stats_users_by_status", "stats_logins_daily", "stats_audit_daily", "stats_jobs", "stats_plugins"}
	if got := ViewNames(); !slices.Equal(got, wantViews) {
		t.Fatalf("ViewNames: %q", got)
	}
}

func TestDatasetPersonalData(t *testing.T) {
	c, err := Parse(rawCatalog)
	if err != nil {
		t.Fatal(err)
	}
	d := &c.Datasets[0]
	for _, tc := range []struct {
		kinds []string
		want  string
	}{
		{nil, "is required"},
		{[]string{"phone"}, `"phone" must be one of`},
		{[]string{"name", "name"}, `"name" is listed twice`},
		{[]string{"name", "membership"}, ""},
		{[]string{}, ""},
	} {
		d.PersonalData = tc.kinds
		err := c.validate()
		if tc.want == "" {
			if err != nil {
				t.Errorf("valid personal_data %v: %v", tc.kinds, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), d.ID+": personal_data "+tc.want) {
			t.Errorf("personal_data %v: got %v, want %q", tc.kinds, err, tc.want)
		}
	}
}

// TestCoreAPIPersonalDataMatchesSchema: the Go set of personal_data values is the enum of catalog.schema.json.
func TestCoreAPIPersonalDataMatchesSchema(t *testing.T) {
	raw, err := os.ReadFile("catalog.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs map[string]struct {
			Properties map[string]struct {
				UniqueItems bool `json:"uniqueItems"`
				Items       struct {
					Enum []string `json:"enum"`
				} `json:"items"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"object", "dataset"} {
		p := s.Defs[kind].Properties["personal_data"]
		if !p.UniqueItems || !slices.Equal(p.Items.Enum, PersonalDataKinds) {
			t.Errorf("%s.personal_data: want unique items from %v, got %+v", kind, PersonalDataKinds, p)
		}
	}
}
