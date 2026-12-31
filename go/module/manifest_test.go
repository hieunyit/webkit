package module

import (
	"strings"
	"testing"
)

const p1Base = `
id: demo
name: {vi: Demo, en: Demo}
version: 1.0.0
webkit_compat: "^1.0.0"
capabilities:
  permissions: ["demo:*"]
  audit_actions: ["demo.*", "widget.*"]
  resources: [widget]
  secrets: [WEBKIT_PLUGIN_DEMO_TOKEN]
`

func TestP_P1_ManifestParseDefaultsAndHash(t *testing.T) {
	m, err := ParseManifest([]byte(p1Base))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Capabilities.Routes) != 1 || m.Capabilities.Routes[0] != "/demo" {
		t.Fatalf("default route prefix: %v", m.Capabilities.Routes)
	}
	if m.Backend.Constructor != "New" || m.Frontend.Entry != "frontend/index.ts" || !m.Disablable() {
		t.Fatalf("defaults: %+v", m)
	}
	// Hash is order-insensitive and changes with the declared set.
	re := strings.Replace(p1Base, `["demo.*", "widget.*"]`, `["widget.*", "demo.*", "demo.*"]`, 1)
	m2, err := ParseManifest([]byte(re))
	if err != nil {
		t.Fatal(err)
	}
	if m.Capabilities.Hash() != m2.Capabilities.Hash() || !strings.HasPrefix(m.Capabilities.Hash(), "sha256:") {
		t.Fatalf("hash must be canonical: %s vs %s", m.Capabilities.Hash(), m2.Capabilities.Hash())
	}
	m2.Capabilities.Jobs = []string{"demo.x"}
	if m.Capabilities.Hash() == m2.Capabilities.Hash() {
		t.Fatal("hash must change when capabilities change")
	}
	if !MatchCapability([]string{"demo.*"}, "demo.a.b") || MatchCapability([]string{"demo.*"}, "demox.a") ||
		!MatchCapability([]string{"demo:read"}, "demo:read") || MatchCapability([]string{"demo:read"}, "demo:write") {
		t.Fatal("MatchCapability")
	}
	c := Capabilities{Routes: []string{"/demo"}, PublicRoutes: []PublicRoute{{Method: "GET", Path: "/demo/{id}/x", Reason: "r"}}}
	if !c.AllowsRoute("/demo") || !c.AllowsRoute("/demo/1") || !c.AllowsRoute("/demo:batchX") || c.AllowsRoute("/demox") {
		t.Fatal("AllowsRoute must match on segment boundaries")
	}
	if !c.AllowsPublicRoute("GET", "/demo/{item_id}/x") || c.AllowsPublicRoute("POST", "/demo/{id}/x") {
		t.Fatal("AllowsPublicRoute")
	}
}

func TestP_P1_ManifestValidateRejects(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"unknown key":       {"version: 1.0.0", "version: 1.0.0\nbogus: 1", "bogus"},
		"bad id":            {"id: demo", "id: Demo", "must match"},
		"reserved id":       {"id: demo", "id: user", "reserved"},
		"no en name":        {"{vi: Demo, en: Demo}", "{vi: Demo}", "name needs"},
		"bad version":       {"version: 1.0.0", "version: one", "semver"},
		"bad compat":        {`"^1.0.0"`, `"^x"`, "webkit_compat"},
		"core route":        {"capabilities:\n", "capabilities:\n  routes: [/users]\n", "overlaps the core"},
		"public w/o reason": {"capabilities:\n", "capabilities:\n  public_routes: [{method: GET, path: /demo/x}]\n", "reason is required"},
		"foreign perm":      {`["demo:*"]`, `["user:manage"]`, "must start with"},
		"reserved resource": {"resources: [widget]", "resources: [user]", "reserved"},
		// "scope" is reserved: scope.deleted/scope.archived drive the core's binding cleanup.
		"reserved scope id":       {"id: demo", "id: scope", "reserved"},
		"reserved scope resource": {"resources: [widget]", "resources: [scope]", "reserved"},
		"foreign secret":          {"WEBKIT_PLUGIN_DEMO_TOKEN", "WEBKIT_KEYS_TOTP", "must start with WEBKIT_PLUGIN_DEMO_"},
		// COR-06: below WEBKIT_PLUGIN_DEMO_ these are the DB credentials of demo itself or of a plugin demo_x.
		"own db password":    {"WEBKIT_PLUGIN_DEMO_TOKEN", "WEBKIT_PLUGIN_DEMO_DB_PASSWORD", "database credential"},
		"nested db password": {"WEBKIT_PLUGIN_DEMO_TOKEN", "WEBKIT_PLUGIN_DEMO_X_DB_PASSWORD", "database credential"},
		"lower-case secret":  {"WEBKIT_PLUGIN_DEMO_TOKEN", "WEBKIT_PLUGIN_DEMO_x_db_password", "must match"},
		"nested db url":      {"WEBKIT_PLUGIN_DEMO_TOKEN", "WEBKIT_PLUGIN_DEMO_X_DB_URL", "database credential"},
		"ip egress":          {"capabilities:\n", "capabilities:\n  egress: [{host: 169.254.169.254}]\n", "IP literal"},
		"csv not declared":   {"capabilities:\n", "backend: {csv_lists: [/demo]}\ncapabilities:\n", "csv_lists"},
		"self require":       {"version: 1.0.0", "version: 1.0.0\nrequires: [demo]", "requires"},
	} {
		src := strings.Replace(p1Base, c.from, c.to, 1)
		if src == p1Base {
			t.Fatalf("%s: fixture replace did not apply", name)
		}
		_, err := ParseManifest([]byte(src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

func TestP_P1_SemverRange(t *testing.T) {
	for _, c := range []struct {
		rng, v string
		ok     bool
	}{
		{"^1.2.0", "1.9.0", true}, {"^1.2.0", "2.0.0", false}, {"^1.2.0", "1.1.9", false},
		{"~1.2.0", "1.2.9", true}, {"~1.2.0", "1.3.0", false},
		{">=1.0.0 <2.0.0", "1.5.0", true}, {">=1.0.0 <2.0.0", "2.0.0", false},
		{"1.0.0", "1.0.0", true}, {"*", "9.9.9", true}, {"^1.0.0", "dev", true},
	} {
		r, err := ParseSemverRange(c.rng)
		if err != nil {
			t.Fatal(err)
		}
		if r.Contains(c.v) != c.ok {
			t.Errorf("%s contains %s: want %v", c.rng, c.v, c.ok)
		}
	}
}

// PR-14A: a duration in the manifest is a Go duration string. A bare integer is refused (plugin.schema.json agrees).
func TestP_PR14A_ManifestDurationIsString(t *testing.T) {
	ok := p1Base + "limits: {timeout: 30s, statement_timeout: 1m30s}\n"
	if _, err := ParseManifest([]byte(ok)); err != nil {
		t.Fatalf("string durations: %v", err)
	}
	for _, v := range []string{"30", "0"} {
		if _, err := ParseManifest([]byte(p1Base + "limits: {timeout: " + v + "}\n")); err == nil {
			t.Errorf("integer duration %s accepted", v)
		}
	}
}
