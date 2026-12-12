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

	body := map[string]any{"ids": []string{a1, b1, a2}, "labels": map[string]any{"tier": "gold"}}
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

	body["ids"] = []string{a1, a2}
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
	w = writer.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"ids": []string{a1}, "status": "archived", "reason": "eol"})
	if w.Code != http.StatusUnprocessableEntity || batchErrors(w)[a1] != "permission_denied" {
		t.Fatalf("archive without resource:archive: %d %s", w.Code, w.Body.String())
	}
	if w = admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"ids": []string{a1}, "status": "archived"}); w.Code != 422 || w.problemCode() != "validation_failed" {
		t.Fatalf("archive without reason: %d %s", w.Code, w.Body.String())
	}

	// batchDelete: only archived resources; active ones fail and roll the batch back.
	if w = admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"ids": []string{a1}, "status": "archived", "reason": "eol"}); w.Code != 200 {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if w = admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"ids": []string{a1, a2}}); w.Code != 422 || batchErrors(w)[a2] != "invalid_state_transition" {
		t.Fatalf("delete active: %d %s", w.Code, w.Body.String())
	}
	if w = admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"ids": []string{a1}}); w.Code != 200 {
		t.Fatalf("delete archived: %d %s", w.Code, w.Body.String())
	}
	if n := admin.count(`SELECT count(*) FROM inventory.resources WHERE id = $1`, a1); n != 0 {
		t.Fatalf("archived resource not deleted")
	}
	if n := admin.auditCount("resource.delete", a1); n != 1 {
		t.Fatalf("delete audit: %d", n)
	}
}

// J1: cap (201 ids -> 422 batch_too_large with count), malformed/duplicate ids and both ids+filter are 422
// validation_failed; an Idempotency-Key replays the same response (same batch_id) without a second run.
func TestJ_InventoryBatchCapAndIdempotency(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	ids := make([]string, 201)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	w := e.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"ids": ids})
	if w.Code != 422 || w.problemCode() != "batch_too_large" || w.json()["count"] != float64(201) || w.json()["max"] != float64(200) {
		t.Fatalf("cap: %d %s", w.Code, w.Body.String())
	}
	dup := uuid.NewString()
	for _, body := range []map[string]any{
		{"ids": []string{dup, dup}},
		{"ids": []string{"nope"}},
		{"ids": []string{}},
		{"ids": []string{dup}, "filter": map[string]any{"kind": "server"}},
		{"ids": []string{dup}, "unknown": 1},
	} {
		if w := e.do("POST", "/api/v1/resources:batchDelete", "", nil, body); w.Code != 422 || w.problemCode() != "validation_failed" {
			t.Errorf("%v: %d %s", body, w.Code, w.Body.String())
		}
	}

	id := e.create("j1-idem", nil).json()["id"].(string)
	key := map[string]string{"Idempotency-Key": uuid.NewString()}
	body := map[string]any{"ids": []string{id}, "labels": map[string]any{"n": "1"}}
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

// J1 filter mode: {"filter": {...}} resolves ids with the GET /resources query and the action's permission scope;
// more than 200 matches is 422 batch_too_large with the match count.
func TestJ_InventoryBatchFilterMode(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	tag := "j1f" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	for i := 0; i < 3; i++ {
		admin.create(fmt.Sprintf("%s-a%d", tag, i), map[string]any{"scope_id": custA.String(), "labels": map[string]string{"grp": tag}})
	}
	admin.create(tag+"-b", map[string]any{"scope_id": custB.String(), "labels": map[string]string{"grp": tag}})
	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))
	w := scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{
		"filter": map[string]any{"label": "grp:" + tag}, "labels": map[string]any{"hit": "y"}})
	if w.Code != 200 || w.json()["total"] != float64(3) {
		t.Fatalf("filter within the caller's scopes: %d %s", w.Code, w.Body.String())
	}
	if n := admin.count(`SELECT count(*) FROM inventory.resources WHERE labels->>'hit' = 'y'`); n != 3 {
		t.Fatalf("filter updated %d resources, want 3 (customer B excluded)", n)
	}
	if w := scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{
		"filter": map[string]any{"page_size": "5"}, "labels": map[string]any{"x": "y"}}); w.Code != 422 {
		t.Fatalf("paging param in filter: %d", w.Code)
	}
	if _, err := admin.pool.Exec(t.Context(), `INSERT INTO inventory.resources (id, name, kind, owner_user_id, labels)
		SELECT gen_random_uuid(), $1 || '-bulk-' || g, 'server', $2, jsonb_build_object('bulk', $1::text) FROM generate_series(1, 201) g`,
		tag, admin.actor); err != nil {
		t.Fatal(err)
	}
	w = admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"filter": map[string]any{"label": "bulk:" + tag}})
	if w.Code != 422 || w.problemCode() != "batch_too_large" || w.json()["count"] != float64(201) {
		t.Fatalf("filter over the cap: %d %s", w.Code, w.Body.String())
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
	body := map[string]any{"ids": []string{ghost}, "labels": map[string]any{"x": "y"}}
	if w := scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, body); batchErrors(w)[ghost] != "permission_denied" {
		t.Fatalf("scoped caller, unknown id: %d %s", w.Code, w.Body.String())
	}
	if w := admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, body); batchErrors(w)[ghost] != "not_found" {
		t.Fatalf("global caller, unknown id: %d %s", w.Code, w.Body.String())
	}
	if w := admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"filter": map[string]any{"stauts": "archived"}}); w.Code != 422 {
		t.Fatalf("unknown filter key: %d", w.Code)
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
					w := e.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"ids": order, "labels": map[string]any{"g": fmt.Sprint(g, i)}})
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
	for c := range codes {
		if c != 200 {
			t.Fatalf("concurrent write answered %d (deadlock or lock failure)", c)
		}
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE action = 'resource.update' AND batch_id IS NOT NULL
		AND target_id = ANY($1::uuid[])`, ids); n != 2*8*len(ids) {
		t.Fatalf("batch audit entries: %d want %d", n, 2*8*len(ids))
	}
}
