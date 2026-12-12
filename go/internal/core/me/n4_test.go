package me

import (
	"encoding/json"
	"net/http"
	"testing"
)

// N4 (UI-01, §5 #2): is_sidebar_collapsed is a per-user preference stored on the server (default false, boolean only).
func TestN_10_SidebarCollapsedPreference(t *testing.T) {
	e := setup(t)
	read := func() (map[string]any, string) {
		g := e.do("GET", "/me/preferences", "", nil, false)
		var m map[string]any
		_ = json.Unmarshal(g.Body.Bytes(), &m)
		return m, g.Header().Get("ETag")
	}
	m, tag := read()
	if v, ok := m["is_sidebar_collapsed"].(bool); !ok || v {
		t.Fatalf("default is_sidebar_collapsed: %#v", m["is_sidebar_collapsed"])
	}
	hdr := map[string]string{"If-Match": tag, "Content-Type": "application/merge-patch+json"}
	if w := e.do("PATCH", "/me/preferences", `{"is_sidebar_collapsed":"yes"}`, hdr, false); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-boolean: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("PATCH", "/me/preferences", `{"is_sidebar_collapsed":true}`, hdr, false); w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	if m, _ = read(); m["is_sidebar_collapsed"] != true {
		t.Fatalf("not persisted: %#v", m["is_sidebar_collapsed"])
	}
}
