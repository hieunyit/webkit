package csvlist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// list serves n items in pages honouring page_size/page_token; items include a formula-injection name and a secret.
func list(n int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" {
			http.Error(w, "inner must ask for json", 500)
			return
		}
		if r.URL.Query().Get("status") == "bad" {
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"code":"validation_failed"}`))
			return
		}
		size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
		start, _ := strconv.Atoi(r.URL.Query().Get("page_token"))
		var b strings.Builder
		b.WriteString(`{"items":[`)
		end := min(start+size, n)
		for i := start; i < end; i++ {
			if i > start {
				b.WriteString(",")
			}
			b.WriteString(`{"id":"u` + strconv.Itoa(i) + `","name":"=cmd|' /C calc'!A0","age":42,"tags":["a","b"],"password_hash":"x","note":null}`)
		}
		b.WriteString(`]`)
		if end < n {
			b.WriteString(`,"next_page_token":"` + strconv.Itoa(end) + `"`)
		}
		b.WriteString(`}`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(b.String()))
	})
}

func do(h http.Handler, accept, query string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/v1/users"+query, nil)
	r.Header.Set("Accept", accept)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// TestEXT_CSV02_AcceptTextCSV: CSV from the JSON handler, paged, escaped, secrets dropped, limited to 5000 rows.
func TestEXT_CSV02_AcceptTextCSV(t *testing.T) {
	var audited int
	mw := Middleware(Options{Routes: []Route{{Path: "/users"}}, Audit: func(_ context.Context, _ string, rows int) { audited = rows }})
	w := do(mw(list(450)), "text/csv", "?status=active")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("status %d ct %q body %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if len(lines) != 451 || audited != 450 {
		t.Fatalf("lines=%d audited=%d", len(lines), audited)
	}
	if lines[0] != "id,name,age,tags,password_hash,note" && !strings.HasPrefix(lines[0], "id,name,age,tags,note") {
		t.Fatalf("header %q", lines[0])
	}
	body := w.Body.String()
	if strings.Contains(body, "password") {
		t.Fatal("sensitive column leaked")
	}
	if !strings.Contains(lines[1], `,'=cmd|' /C calc'!A0,`) || !strings.Contains(lines[1], "42") || strings.Contains(body, "[object") {
		t.Fatalf("row %q", lines[1])
	}
	// above 5000 rows: error pointing to /exports
	w = do(mw(list(5001)), "text/csv", "")
	if w.Code != 413 || !strings.Contains(w.Body.String(), "payload_too_large") || !strings.Contains(w.Body.String(), "/exports") {
		t.Fatalf("limit: %d %s", w.Code, w.Body.String())
	}
	// endpoint errors pass through (same filter validation/authz as JSON)
	if w = do(mw(list(3)), "text/csv", "?status=bad"); w.Code != 422 {
		t.Fatalf("passthrough: %d", w.Code)
	}
	// JSON preferred or no opt-in route: untouched
	if w = do(mw(list(3)), "application/json", ""); w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("json: %q", w.Header().Get("Content-Type"))
	}
	if !wantsCSV("text/csv;q=0.9, application/json;q=0.5") || wantsCSV("application/json, text/csv;q=0.1") || wantsCSV("*/*") {
		t.Fatal("accept parsing")
	}
}
