package webkit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// TestP_5_InventoryPluginIsolated: plugins/inventory registered like cmd/server does (App.UsePlugin) runs on its own
// login role and pool, reads owners through core_api (users_public + users_contact), and every core integration it
// uses keeps working across the isolation boundary: CRUD with audit and events, DSAR export, CSV export and import
// (rows committed on the plugin pool), ownership transfer when a user is disabled (job on the plugin pool), and
// disable/enable with the data intact.
func TestP_5_InventoryPluginIsolated(t *testing.T) {
	e := p5DBApp(t, []string{"inventory"}, inventory.New())
	ctx := context.Background()
	if st := e.app.pm().State("inventory"); st != plugingate.Enabled {
		r, d := e.app.pm().Get("inventory").Failed()
		t.Fatalf("inventory state %s (%s: %s)", st, r, d)
	}
	// The plugin's tables belong to its role; the plugin pool logs in as that role and cannot see the core.
	if n := e.count(`SELECT count(*) FROM pg_tables WHERE schemaname='inventory' AND tablename='resources' AND tableowner='webkit_plugin_inventory'`); n != 1 {
		t.Fatal("inventory.resources must belong to webkit_plugin_inventory")
	}
	owner := e.user("Owner Person")
	w := e.do("POST", "/api/v1/resources", `{"name":"p5-srv-`+owner.String()[:8]+`","kind":"server","owner_user_id":"`+owner.String()+`"}`)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	res := p5JSON(t, w)
	id, _ := res["id"].(string)
	// unknown owner: the same 422 as the former FK to core.users (now checked through core_api.users_public)
	if w := e.do("POST", "/api/v1/resources", `{"name":"p5-x","kind":"server","owner_user_id":"`+uuid.NewString()+`"}`); w.Code != 422 ||
		!strings.Contains(w.Body.String(), "not_found_reference") {
		t.Fatalf("unknown owner: %d %s", w.Code, w.Body)
	}
	// owner_user (UserRef: id, name, email) through core_api.users_contact
	w = e.do("GET", "/api/v1/resources/"+id+"?expand=owner_user", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Owner Person"`) || !strings.Contains(w.Body.String(), "@example.com") {
		t.Fatalf("expand owner_user: %d %s", w.Code, w.Body)
	}
	tag := w.Header().Get("ETag")
	if w := e.do("PATCH", "/api/v1/resources/"+id, `{"labels":{"env":"prod"}}`, "Content-Type", "application/merge-patch+json", "If-Match", tag); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE module='inventory' AND target_id=$1 AND action IN ('resource.create','resource.update')`, uuid.MustParse(id)); n != 2 {
		t.Fatalf("audit rows through core_api: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM core.outbox_events WHERE source='inventory' AND type='inventory.resource.created' AND data->>'id'=$1`, id); n != 1 {
		t.Fatalf("event through core_api.publish_event: %d", n)
	}
	// list + search + CSV list
	if w := e.do("GET", "/api/v1/resources?q=p5-srv", ""); w.Code != 200 || !strings.Contains(w.Body.String(), id) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/search?q=p5-srv", ""); !strings.Contains(w.Body.String(), id) {
		t.Fatalf("search: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/resources", "", "Accept", "text/csv"); w.Code != 200 || !strings.Contains(w.Body.String(), "p5-srv") {
		t.Fatalf("csv list: %d %.300s", w.Code, w.Body)
	}
	// DSAR export of the owner (plugin provider on the plugin pool)
	if pd := e.app.core.privacy.ModulePersonalData(ctx, owner); pd["inventory"] == nil {
		t.Fatalf("DSAR must include inventory: %v", pd)
	}

	// CSV import: rows are committed on the plugin pool (the core role cannot write inventory.*).
	name := "p5-imp-" + uuid.NewString()[:8]
	w = e.upload("resources", "create_only", "name,kind,owner_user_id\n"+name+",database,"+owner.String()+"\n")
	if w.Code != 202 && w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	impID, _ := p5JSON(t, w)["id"].(string)
	e.drain()
	if w := e.do("POST", "/api/v1/imports/"+impID+":commit", "", "If-Match", e.etag("/api/v1/imports/"+impID)); w.Code != 202 && w.Code != 200 {
		t.Fatalf("commit: %d %s", w.Code, w.Body)
	}
	e.drain()
	if w := e.do("GET", "/api/v1/imports/"+impID, ""); !strings.Contains(w.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("import: %s", w.Body)
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE module='inventory' AND action='resource.create' AND batch_id IS NOT NULL AND occurred_at >= $1`, e.start); n != 1 {
		t.Fatalf("import row audit (batch_id): %d", n)
	}
	if e.audits("dataio.import.commit", "") < 1 {
		t.Fatal("import summary audit missing")
	}

	// Disable the owner with a transfer: the plugin's OwnershipProvider runs as an obligation job on its pool.
	to := e.user("New Owner")
	if w := e.do("GET", "/api/v1/users/"+owner.String()+"/ownerships", ""); !strings.Contains(w.Body.String(), `"kind":"resource"`) {
		t.Fatalf("owned preview: %d %s", w.Code, w.Body)
	}
	w = e.do("POST", "/api/v1/users/"+owner.String()+":disable", `{"reason":"left","transfer_to_user_id":"`+to.String()+`"}`,
		"If-Match", e.etag("/api/v1/users/"+owner.String()))
	if w.Code != 200 {
		t.Fatalf("disable with transfer: %d %s", w.Code, w.Body)
	}
	e.drain()
	if n := e.count(`SELECT count(*) FROM inventory.resources WHERE owner_user_id=$1`, to); n != 2 {
		t.Fatalf("transferred rows: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE module='inventory' AND action='resource.transfer_owner' AND occurred_at >= $1`, e.start); n != 2 {
		t.Fatalf("transfer audit rows: %d", n)
	}

	// Disable the plugin: 404 plugin_disabled, no search hits; enable: data intact.
	if w := e.action("inventory", "disable"); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/resources", ""); w.Code != 404 || p5Code(w) != "plugin_disabled" {
		t.Fatalf("disabled route: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/search?q=p5-srv", ""); strings.Contains(w.Body.String(), id) {
		t.Fatal("search must skip a disabled plugin")
	}
	if w := e.action("inventory", "enable"); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	w = e.do("GET", "/api/v1/resources/"+id, "")
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || got["owner_user_id"] != to.String() {
		t.Fatalf("data after re-enable: %d %s", w.Code, w.Body)
	}
}
