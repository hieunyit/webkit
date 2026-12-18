package webkit

import (
	"os"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/platform/config"
)

// R-04 (docs/DECISIONS.md "R-04", superseding v2 A2.1): only a matching committed snapshot approves a first install;
// plugins.approval.dev_auto_approve restores the deploy's approval of an isolated plugin outside production.

const r04Env = "WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE"

// TestR04_FirstInstallApproval: without the snapshot an isolated first install is pending with nothing approved, a
// super admin approves it in the UI, and a restart keeps that approval; the dev switch approves it from the manifest;
// a trusted plugin stays pending with the dev switch.
func TestR04_FirstInstallApproval(t *testing.T) {
	id := "r04iso"
	v := a2Manifest(id, "1.0.0", true, "")
	h := a2Hash(t, v)

	t.Setenv(r04Env, "false")
	e, o, _ := a2Start(t, id, v, false, true)
	a2Expect(t, "first install, no snapshot", o, "pending_approval", "", false, false)
	m := e.app.pm()
	if m.State(id) != plugingate.PendingApproval || m.Active(id) || len(m.Capabilities(id).CoreRead) != 0 {
		t.Fatalf("first install, no snapshot: state %q caps %+v", m.State(id), m.Capabilities(id))
	}
	w := e.do("POST", "/api/v1/plugins/"+id+":approveCapabilities", `{"capabilities_hash":"`+h+`"}`, "If-Match", e.etag("/api/v1/plugins/"+id))
	if w.Code != 200 || m.State(id) != plugingate.Enabled {
		t.Fatalf("UI approval: %d %s, state %q", w.Code, w.Body, m.State(id))
	}
	e.app.Close()
	e, o, _ = a2Start(t, id, v, false, false) // restart: the UI approval is kept
	a2Expect(t, "restart after UI approval", o, "active", h, true, true)
	e.app.Close()

	t.Setenv(r04Env, "true")
	e, o, _ = a2Start(t, id, v, false, true)
	a2Expect(t, "first install, dev_auto_approve", o, "active", h, true, true)
	e.app.Close()

	tid := "r04tru"
	e, o, _ = a2Start(t, tid, a2Manifest(tid, "1.0.0", true, "isolation: trusted\n"), false, true)
	a2Expect(t, "trusted first install, dev_auto_approve", o, "pending_approval", "", false, false)
	if st := e.app.pm().State(tid); st != plugingate.PendingApproval {
		t.Fatalf("trusted with dev_auto_approve: %s", st)
	}
}

// TestR04_NoDatabaseHarness: the memory-only harness follows the same rule (pending without the switch).
func TestR04_NoDatabaseHarness(t *testing.T) {
	t.Setenv(r04Env, "false")
	a, err := p1App(t, nil, newP1Fake())
	if err != nil {
		t.Fatal(err)
	}
	if st := a.pm().State("p1fake"); st != plugingate.PendingApproval || len(a.pm().Capabilities("p1fake").Routes) != 0 {
		t.Fatalf("no switch: %s", st)
	}
	if w := p1Do(a, "GET", "/api/v1/p1fake/ping"); w.Code != 404 {
		t.Fatalf("pending plugin served: %d", w.Code)
	}
	t.Setenv(r04Env, "true")
	if a, err = p1App(t, nil, newP1Fake()); err != nil || a.pm().State("p1fake") != plugingate.Enabled {
		t.Fatalf("dev switch: %v %s", err, a.pm().State("p1fake"))
	}
}

// TestR04_DevSwitchRefusedInProduction: the dev switch stops Build in production.
func TestR04_DevSwitchRefusedInProduction(t *testing.T) {
	t.Setenv(r04Env, "true")
	cfg := &config.Config{}
	cfg.App.DeployEnv = "production"
	if _, err := p1App(t, cfg, newP1Fake()); err == nil || !strings.Contains(err.Error(), "dev_auto_approve") {
		t.Fatalf("production with dev_auto_approve: %v", err)
	}
}

// r04DevApprove turns plugins.approval.dev_auto_approve on for a test harness (first installs approved from the
// manifest, as before R-04) unless the test set it itself.
func r04DevApprove(t *testing.T) {
	t.Helper()
	if _, ok := os.LookupEnv(r04Env); !ok {
		t.Setenv(r04Env, "true")
	}
}
