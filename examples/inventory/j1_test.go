package inventory_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/testkit"
)

// items is the items [{id, version}] of a version-checked batch (M3, spec 5.1): the current version of each
// resource (version 1 for an id without a row).
func (e *env) items(ids ...string) []map[string]any {
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		v := 1
		if e.count(`SELECT count(*) FROM inventory.resources WHERE id = $1`, id) == 1 {
			v = e.count(`SELECT version::int FROM inventory.resources WHERE id = $1`, id)
		}
		out = append(out, map[string]any{"id": id, "version": v})
	}
	return out
}

func batchErrors(w resp) map[string]string {
	out := map[string]string{}
	errs, _ := w.json()["errors"].([]any)
	for _, e := range errs {
		m, _ := e.(map[string]any)
		id, _ := m["id"].(string)
		code, _ := m["code"].(string)
		out[id] = code
	}
	return out
}

// J1: :batchUpdate checks resource:write on the scope of EVERY resource, like PATCH /resources/{id}: a batch mixing
// a resource of the caller's customer with one of another customer is 422 batch_failed (only the foreign one
// permission_denied) and changes nothing; the allowed resources alone commit, one audit entry each, one batch_id.
func TestJ_InventoryBatchPerItemScopeAndAudit(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	a1 := admin.create("j1-a1", map[string]any{"scope_id": custA.String()}).json()["id"].(string)
	a2 := admin.create("j1-a2", map[string]any{"scope_id": custA.String()}).json()["id"].(string)
	b1 := admin.create("j1-b1", map[string]any{"scope_id": custB.String()}).json()["id"].(string)
	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))

	body := map[string]any{"items": admin.items(a1, b1, a2), "labels": map[string]any{"tier": "gold"}}
	w := scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, body)
	if w.Code != http.StatusUnprocessableEntity || w.problemCode() != "batch_failed" {
		t.Fatalf("mixed scopes: %d %s", w.Code, w.Body.String())
	}
	if errs := batchErrors(w); len(errs) != 1 || errs[b1] != "permission_denied" {
		t.Fatalf("errors[] must name only the foreign resource: %v", errs)
	}
	if n := admin.count(`SELECT count(*) FROM inventory.resources WHERE labels ? 'tier'`); n != 0 {
		t.Fatalf("all_or_nothing: %d resources changed", n)
	}

	body["items"] = admin.items(a1, a2)
	w = scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, body)
	if w.Code != http.StatusOK || w.json()["succeeded"] != float64(2) || w.json()["mode"] != "all_or_nothing" {
		t.Fatalf("allowed batch: %d %s", w.Code, w.Body.String())
	}
	batchID := w.json()["batch_id"].(string)
	if n := admin.count(`SELECT count(*) FROM core.audit_events WHERE action = 'resource.update' AND batch_id = $1`, batchID); n != 2 {
		t.Fatalf("one audit entry per resource with the batch_id: %d", n)
	}

	// Archiving needs resource:archive too (MorePermissions), on each resource's scope, and a reason.
	writer := newEnv2(t, admin, global("resource:read", "resource:write"))
	w = writer.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"items": admin.items(a1), "status": "archived", "reason": "eol"})
	if w.Code != http.StatusUnprocessableEntity || batchErrors(w)[a1] != "permission_denied" {
		t.Fatalf("archive without resource:archive: %d %s", w.Code, w.Body.String())
	}
	if w = admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"items": admin.items(a1), "status": "archived"}); w.Code != 422 || w.problemCode() != "validation_failed" {
		t.Fatalf("archive without reason: %d %s", w.Code, w.Body.String())
	}

	// batchDelete: only archived resources; active ones fail and roll the batch back.
	if w = admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"items": admin.items(a1), "status": "archived", "reason": "eol"}); w.Code != 200 {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if w = admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"items": admin.items(a1, a2)}); w.Code != 422 || batchErrors(w)[a2] != "invalid_state_transition" {
		t.Fatalf("delete active: %d %s", w.Code, w.Body.String())
	}
	if w = admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"items": admin.items(a1)}); w.Code != 200 {
		t.Fatalf("delete archived: %d %s", w.Code, w.Body.String())
	}
	if n := admin.count(`SELECT count(*) FROM inventory.resources WHERE id = $1`, a1); n != 0 {
		t.Fatalf("archived resource not deleted")
	}
	if n := admin.auditCount("resource.delete", a1); n != 1 {
		t.Fatalf("delete audit: %d", n)
	}
}

// J1: cap (201 items -> 422 batch_too_large with count), malformed/duplicate items and two targets are 422
// validation_failed, bare ids are 428 (M3); an Idempotency-Key replays the same response (same batch_id) without a
// second run.
func TestJ_InventoryBatchCapAndIdempotency(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	many := make([]map[string]any, 201)
	for i := range many {
		many[i] = map[string]any{"id": uuid.NewString(), "version": 1}
	}
	w := e.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"items": many})
	if w.Code != 422 || w.problemCode() != "batch_too_large" || w.json()["count"] != float64(201) || w.json()["max"] != float64(200) {
		t.Fatalf("cap: %d %s", w.Code, w.Body.String())
	}
	dup := uuid.NewString()
	one := []map[string]any{{"id": dup, "version": 1}}
	for _, body := range []map[string]any{
		{"items": []map[string]any{{"id": dup, "version": 1}, {"id": dup, "version": 1}}},
		{"items": []map[string]any{{"id": "nope", "version": 1}}},
		{"items": []map[string]any{}},
		{"items": one, "filter": map[string]any{"kind": "server"}},
		{"items": one, "unknown": 1},
		{"items": []map[string]any{{"id": dup, "version": 1, "etag": "x"}}},
	} {
		if w := e.do("POST", "/api/v1/resources:batchDelete", "", nil, body); w.Code != 422 || w.problemCode() != "validation_failed" {
			t.Errorf("%v: %d %s", body, w.Code, w.Body.String())
		}
	}

	id := e.create("j1-idem", nil).json()["id"].(string)
	key := map[string]string{"Idempotency-Key": uuid.NewString()}
	body := map[string]any{"items": e.items(id), "labels": map[string]any{"n": "1"}}
	first := e.do("POST", "/api/v1/resources:batchUpdate", "", key, body)
	second := e.do("POST", "/api/v1/resources:batchUpdate", "", key, body)
	if first.Code != 200 || second.Code != 200 || second.Header().Get("Idempotent-Replayed") != "true" ||
		first.json()["batch_id"] != second.json()["batch_id"] {
		t.Fatalf("replay: %d %d %v %s / %s", first.Code, second.Code, second.Header(), first.Body.String(), second.Body.String())
	}
	if n := e.auditCount("resource.update", id); n != 1 {
		t.Fatalf("replay must not run again: %d audit entries", n)
	}
}

// J1 filter mode is gone (M3): a filter carries no versions, so both actions answer 428 for it and change nothing;
// "select all N" lists GET /resources (each resource with its version) and sends items.
func TestJ_InventoryBatchFilterMode(t *testing.T) {
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	tag := "j1f" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	admin.create(tag+"-a", map[string]any{"labels": map[string]string{"grp": tag}})
	w := admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{
		"filter": map[string]any{"label": "grp:" + tag}, "labels": map[string]any{"hit": "y"}})
	if w.Code != http.StatusPreconditionRequired || w.problemCode() != "if_match_required" {
		t.Fatalf("filter: %d %s", w.Code, w.Body.String())
	}
	if n := admin.count(`SELECT count(*) FROM inventory.resources WHERE labels->>'hit' = 'y'`); n != 0 {
		t.Fatalf("filter changed %d resources", n)
	}
	// The list carries the version the items need (the ETag of the single resource).
	list := admin.do("GET", "/api/v1/resources?label=grp:"+tag, "", nil, nil)
	items, _ := list.json()["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["version"] != float64(1) {
		t.Fatalf("list version: %s", list.Body.String())
	}
}

// J1 review M3: an id that does not exist is checked system-wide first, like Scoped on a single route: a caller
// holding the permission only on some customers gets permission_denied (no existence oracle); a global holder
// gets not_found.
func TestJ_M3_MissingIDIsNoOracle(t *testing.T) {
	custA := uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))
	ghost := uuid.NewString()
	body := map[string]any{"items": admin.items(ghost), "labels": map[string]any{"x": "y"}}
	if w := scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, body); batchErrors(w)[ghost] != "permission_denied" {
		t.Fatalf("scoped caller, unknown id: %d %s", w.Code, w.Body.String())
	}
	if w := admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, body); batchErrors(w)[ghost] != "not_found" {
		t.Fatalf("global caller, unknown id: %d %s", w.Code, w.Body.String())
	}
	if w := admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"filter": map[string]any{"stauts": "archived"}}); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("filter: %d", w.Code)
	}
}

// J1 review M1: batches over the same resources in opposite orders, racing single-resource PATCHes (row lock, then
// audit chain head) never deadlock: ids are sorted and pre-locked, and the batch appends its audit entries last.
func TestJ_M1_ConcurrentBatchesNoDeadlock(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	ids := make([]string, 4)
	for i := range ids {
		ids[i] = e.create(fmt.Sprintf("j1-dl-%d-%s", i, uuid.NewString()[:6]), nil).json()["id"].(string)
	}
	rev := []string{ids[3], ids[2], ids[1], ids[0]}
	var wg sync.WaitGroup
	codes := make(chan int, 200)
	committed := make(chan int, 200)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				switch g {
				case 0, 1:
					order := ids
					if g == 1 {
						order = rev
					}
					w := e.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"items": e.items(order...), "labels": map[string]any{"g": fmt.Sprint(g, i)}})
					if w.Code == http.StatusUnprocessableEntity && w.problemCode() == "batch_failed" { // lost the race (stale version): expected
						w.Code = 200
					} else if w.Code == 200 {
						committed <- 1
					}
					codes <- w.Code
				default:
					id := ids[(g+i)%len(ids)]
					get := e.do("GET", "/api/v1/resources/"+id, "", nil, nil)
					w := e.do("PATCH", "/api/v1/resources/"+id, "application/merge-patch+json",
						map[string]string{"If-Match": get.Header().Get("ETag")}, map[string]any{"labels": map[string]any{"p": fmt.Sprint(g, i)}})
					if w.Code == http.StatusPreconditionFailed { // lost the race to a batch: expected
						w.Code = 200
					}
					codes <- w.Code
				}
			}
		}(g)
	}
	wg.Wait()
	close(codes)
	close(committed)
	for c := range codes {
		if c != 200 {
			t.Fatalf("concurrent write answered %d (deadlock or lock failure)", c)
		}
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE action = 'resource.update' AND batch_id IS NOT NULL
		AND target_id = ANY($1::uuid[])`, ids); n != len(committed)*len(ids) {
		t.Fatalf("batch audit entries: %d want %d (one per resource of each committed batch)", n, len(committed)*len(ids))
	}
}
