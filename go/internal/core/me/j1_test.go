package me

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// J1: PATCH /me/preferences validates table_layouts (the per-user, per-table layout of data tables): bounded number
// of tables, column ids, unique columns, widths 40-2000, no unknown fields, 32 KB in total; null removes a table.
func TestJ_PreferencesTableLayoutsValidation(t *testing.T) {
	e := setup(t)
	patch := func(body string) (int, string) {
		g := e.do("GET", "/me/preferences", "", nil, false)
		w := e.do("PATCH", "/me/preferences", body, map[string]string{"If-Match": g.Header().Get("ETag"), "Content-Type": "application/merge-patch+json"}, false)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		code, _ := m["code"].(string)
		return w.Code, code
	}
	if c, _ := patch(`{"table_layouts":{"admin.users":{"columns":["name","email"],"widths":{"name":240},"pinned":["name"]}}}`); c != http.StatusOK {
		t.Fatalf("valid layout: %d", c)
	}
	if c, _ := patch(`{"table_layouts":{"admin.users":{"columns":["name","email","role"],"hidden":["role"]}}}`); c != http.StatusOK {
		t.Fatalf("layout with hidden: %d", c)
	}
	if c, _ := patch(`{"table_layouts":{"admin.users":null}}`); c != http.StatusOK {
		t.Fatalf("null removes a layout: %d", c)
	}
	if c, _ := patch(`{"hidden_reports":["01900000-0000-7000-8000-00000000a002"]}`); c != http.StatusOK {
		t.Fatalf("valid hidden report preference: %d", c)
	}
	big := map[string]any{}
	for i := 0; i < 51; i++ {
		big[fmt.Sprintf("t%d", i)] = map[string]any{"columns": []string{"a"}}
	}
	tooMany, _ := json.Marshal(map[string]any{"table_layouts": big})
	cols := make([]string, 100)
	for i := range cols {
		cols[i] = fmt.Sprintf("c%02d_%s", i, strings.Repeat("x", 55))
	}
	huge := map[string]any{}
	for i := 0; i < 6; i++ {
		huge[fmt.Sprintf("h%d", i)] = map[string]any{"columns": cols}
	}
	tooBig, _ := json.Marshal(map[string]any{"table_layouts": huge})
	for _, c := range []struct {
		body string
		want int
	}{
		{`{"table_layouts":{"admin.users":{"columns":["a"],"color":"red"}}}`, 422},
		{`{"table_layouts":{"admin.users":{"widths":{"a":100}}}}`, 422},
		{`{"table_layouts":{"admin.users":{"columns":["a","a"]}}}`, 422},
		{`{"table_layouts":{"admin.users":{"columns":["a b"]}}}`, 422},
		{`{"table_layouts":{"admin.users":{"columns":["a"],"widths":{"a":10}}}}`, 422},
		{`{"table_layouts":{"admin.users":{"columns":["a"],"widths":{"a":120.5}}}}`, 422},
		{`{"table_layouts":{"bad key!":{"columns":["a"]}}}`, 422},
		{`{"table_layouts":{"admin.users":["a"]}}`, 422},
		{`{"table_layouts":"x"}`, 422},
		{`{"table_layouts":{"admin.users":{"columns":["a","b"],"hidden":["c"]}}}`, 422},
		{`{"table_layouts":{"admin.users":{"columns":["a","b"],"hidden":["b","b"]}}}`, 422},
		{`{"hidden_reports":["not-a-uuid"]}`, 422},
		{`{"hidden_reports":["01900000-0000-7000-8000-00000000a002","01900000-0000-7000-8000-00000000a002"]}`, 422},
		{string(tooMany), 422},
		{string(tooBig), 413},
	} {
		if got, _ := patch(c.body); got != c.want {
			t.Errorf("%.80s: %d want %d", c.body, got, c.want)
		}
	}
}

// J1 review L4: pinned columns must be among columns; invalid keys/column ids are not echoed in messages.
func TestJ_L4_TableLayoutsPinnedAndNoEcho(t *testing.T) {
	e := setup(t)
	g := e.do("GET", "/me/preferences", "", nil, false)
	w := e.do("PATCH", "/me/preferences", `{"table_layouts":{"t1":{"columns":["a"],"pinned":["b"]}}}`,
		map[string]string{"If-Match": g.Header().Get("ETag"), "Content-Type": "application/merge-patch+json"}, false)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "/table_layouts/t1/pinned/0") {
		t.Fatalf("pinned outside columns: %d %s", w.Code, w.Body.String())
	}
	w = e.do("PATCH", "/me/preferences", `{"table_layouts":{"<script>x":{"columns":["a"],"widths":{"<img>":100}}}}`,
		map[string]string{"If-Match": g.Header().Get("ETag"), "Content-Type": "application/merge-patch+json"}, false)
	if w.Code != 422 || strings.Contains(w.Body.String(), "script") || strings.Contains(w.Body.String(), "img") {
		t.Fatalf("invalid key echoed: %d %s", w.Code, w.Body.String())
	}
}
