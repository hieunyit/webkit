package inventory_test

import (
	"net/http"
	"strings"
	"testing"
)

// EXT W6: a duplicate active name still reports the conflicting id although the write transaction is aborted.
func TestEXT_W6_InventoryConflictingID(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	w := e.create("ext-w6-dup", nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	id := w.json()["id"].(string)
	w = e.create("EXT-W6-DUP", nil)
	if w.Code != http.StatusConflict || w.json()["conflicting_id"] != id {
		t.Fatalf("duplicate: %d %s", w.Code, w.Body.String())
	}
}
