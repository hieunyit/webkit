package inventory_test

import (
	"net/http"
	"strings"
	"testing"
)

// L4: after moving to validate tags, crud.Rows and module.Write, the 422 field errors keep their pointer, code and
// message; a PATCH that changes nothing keeps the ETag and writes no audit row; a label-only PATCH is audited with
// before/after computed by crud.Diff.
func TestL4_InventoryValidationAndPatchDiff(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	field := func(w resp) (string, string, string) {
		fs, _ := w.json()["errors"].([]any)
		if len(fs) == 0 {
			return "", "", ""
		}
		f, _ := fs[0].(map[string]any)
		p, _ := f["pointer"].(string)
		c, _ := f["code"].(string)
		m, _ := f["message"].(string)
		return p, c, m
	}
	for _, c := range []struct {
		body              map[string]any
		ptr, code, msgTxt string
	}{
		{map[string]any{"name": "   ", "kind": "server"}, "/name", "invalid_format", "Name must be 1-120 characters"},
		// M5: enum and label-key violations are caught first by the runtime schema check (api.validate_requests,
		// enforce in tests), with the same pointer and code as the handler and an English message (DECISIONS N3) naming the allowed values.
		{map[string]any{"name": "ok", "kind": "vm"}, "/kind", "not_in_enum", "Value must be one of: server, database, cluster"},
		{map[string]any{"name": "ok", "kind": "server", "labels": map[string]string{"Bad": "v"}}, "/labels/Bad", "invalid_format", "Invalid key name"},
	} {
		w := e.do("POST", "/api/v1/resources", "", nil, c.body)
		if p, code, m := field(w); w.Code != http.StatusUnprocessableEntity || p != c.ptr || code != c.code || m != c.msgTxt {
			t.Errorf("%v: %d %s %s %q", c.body, w.Code, p, code, m)
		}
	}
	w := e.create("l4-res", map[string]any{"labels": map[string]string{"env": "dev"}})
	if w.Code != http.StatusCreated || w.Header().Get("Location") == "" || w.Header().Get("ETag") == "" {
		t.Fatalf("create: %d %v", w.Code, w.Header())
	}
	id, tag := w.json()["id"].(string), w.Header().Get("ETag")
	path, mp := "/api/v1/resources/"+id, "application/merge-patch+json"
	w = e.do("PATCH", path, mp, map[string]string{"If-Match": tag}, map[string]any{"name": " l4-res "})
	if w.Code != http.StatusOK || w.Header().Get("ETag") != tag || e.auditCount("resource.update", id) != 0 {
		t.Fatalf("no-op patch: %d etag %s (was %s) audits %d", w.Code, w.Header().Get("ETag"), tag, e.auditCount("resource.update", id))
	}
	w = e.do("PATCH", path, mp, map[string]string{"If-Match": tag}, map[string]any{"labels": map[string]any{"env": nil, "tier": "1"}})
	if w.Code != http.StatusOK || w.Header().Get("ETag") == tag || e.auditCount("resource.update", id) != 1 {
		t.Fatalf("label patch: %d %s", w.Code, w.Body.String())
	}
	if l, _ := w.json()["labels"].(map[string]any); len(l) != 1 || l["tier"] != "1" {
		t.Fatalf("labels after merge patch: %v", l)
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE action = 'resource.update' AND target_id = $1
		AND changes->'before'->'labels'->>'env' = 'dev' AND changes->'after'->'labels'->>'tier' = '1'
		AND NOT (changes->'after' ? 'name')`, id); n != 1 {
		t.Fatalf("audit diff before/after labels only: %d", n)
	}
}
