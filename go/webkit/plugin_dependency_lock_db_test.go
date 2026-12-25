package webkit

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// p6Quiet changes core.plugins without firing the webkit_plugins NOTIFY trigger, so this pod's gate cache keeps the
// old value: what another pod's write looks like before the notification arrives.
func (e *p1Env) p6Quiet(q string) {
	e.t.Helper()
	ctx := context.Background()
	conn, err := e.app.Pool().Acquire(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET session_replication_role = replica`); err != nil {
		e.t.Skipf("cannot bypass triggers (needs superuser): %v", err)
	}
	defer func() { _, _ = conn.Exec(ctx, `SET session_replication_role = DEFAULT`) }()
	if _, err := conn.Exec(ctx, q); err != nil {
		e.t.Fatal(err)
	}
}

// TestP_6_DBDependencyChecksUseLockedRows: :enable / :disable evaluate requires / required_by from the rows locked
// in their transaction (not the gate cache, which another pod's write may not have reached yet), with State ==
// enabled (not the enabled flag); :approveCapabilities needs a super admin.
func TestP_6_DBDependencyChecksUseLockedRows(t *testing.T) {
	e := p1DBApp(t)

	// p1dep requires p1fake. Disable p1dep, then another pod disables p1fake: the cache still says enabled.
	if w := e.action("p1dep", "disable", ""); w.Code != 200 {
		t.Fatalf("disable p1dep: %d %s", w.Code, w.Body)
	}
	e.p6Quiet(`UPDATE core.plugins SET enabled=false, version=version+1 WHERE id='p1fake'`)
	if e.state("p1fake") != "enabled" {
		t.Fatalf("test setup: cache must still say enabled, got %s", e.state("p1fake"))
	}
	if w := e.action("p1dep", "enable", ""); w.Code != 409 || p1Code(w) != "dependency_disabled" || !p1Has(w.Body.Bytes(), `"missing":["p1fake"]`) {
		t.Fatalf("enable must see the locked row of p1fake (disabled): %d %s", w.Code, w.Body)
	}

	// another pod enables p1dep while this pod's cache says disabled: disabling p1fake must be refused
	e.p6Quiet(`UPDATE core.plugins SET enabled=true, version=version+1 WHERE id IN ('p1fake','p1dep')`)
	if err := e.app.pm().Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.p6Quiet(`UPDATE core.plugins SET enabled=false, version=version+1 WHERE id='p1dep'`)
	e.p6Quiet(`UPDATE core.plugins SET enabled=true, version=version+1 WHERE id='p1dep'`)
	if w := e.action("p1fake", "disable", ""); w.Code != 409 || p1Code(w) != "plugin_required_by" {
		t.Fatalf("disable with an enabled dependent: %d %s", w.Code, w.Body)
	}
	// a tripped dependent (enabled=true but not State enabled) does not block
	e.p6Quiet(`UPDATE core.plugins SET state='tripped', state_reason='breaker_tripped', version=version+1 WHERE id='p1dep'`)
	if w := e.action("p1fake", "disable", ""); w.Code != 200 {
		t.Fatalf("a tripped dependent must not block disable: %d %s", w.Code, w.Body)
	}

	// :approveCapabilities: super admin only (403 permission_denied, required_role super_admin)
	r := httptest.NewRequest("POST", "/api/v1/plugins/p1fake:approveCapabilities", strings.NewReader(`{"capabilities_hash":"`+e.app.pm().Get("p1fake").Hash+`"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("If-Match", e.etag("p1fake"))
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor}))
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	if w.Code != 403 || p1Code(w) != "permission_denied" || !p1Has(w.Body.Bytes(), `"required_role":"super_admin"`) {
		t.Fatalf("approve by a non-super admin: %d %s", w.Code, w.Body)
	}
	if w := e.action("p1fake", "approveCapabilities", `{"capabilities_hash":"`+e.app.pm().Get("p1fake").Hash+`"}`); w.Code != 200 {
		t.Fatalf("approve by a super admin: %d %s", w.Code, w.Body)
	}
}
