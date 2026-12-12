package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platlog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
)

// TestN2_OPS02_AccessLogCarriesActorAndModule: auth.Middleware runs inside AccessLog with a derived context, yet the
// access log line carries user_id/subject_type (from auth) and module (from the router) through the ctx holder.
func TestN2_OPS02_AccessLogCarriesActorAndModule(t *testing.T) {
	f := newFixture(t)
	uid := f.user(t, "n2log@x.vn", "active")
	raw, _, err := f.s.IssueToken(f.ctx, f.pool, IssueTokenParams{OwnerType: OwnerUser, OwnerID: uid, Name: "ci", ExpiresAt: f.s.now().Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middleware.SetLogModule(r.Context(), "inventory") // what the webkit router does per route
		w.WriteHeader(204)
	})
	h := middleware.Chain(middleware.RequestID, middleware.AccessLog(platlog.New(&buf, "info")))(f.s.Middleware(inner))
	r := httptest.NewRequest("GET", "/api/v1/things", nil)
	r.Header.Set("Authorization", "Bearer "+raw)
	if c := serve(h, r); c != 204 {
		t.Fatalf("status %d", c)
	}
	var line map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["msg"] == "http request" {
			line = m
		}
	}
	if line == nil {
		t.Fatalf("no access log line in %q", buf.String())
	}
	if line["user_id"] != uid.String() || line["subject_type"] != "user" || line["module"] != "inventory" {
		t.Fatalf("access log fields: %v", line)
	}
	if s, _ := line["request_id"].(string); s == "" {
		t.Fatalf("request_id missing: %v", line)
	}

	// anonymous: no user_id, module still logged
	buf.Reset()
	if c := serve(h, httptest.NewRequest("GET", "/api/v1/things", nil)); c != 204 {
		t.Fatalf("anon status %d", c)
	}
	var anon map[string]any
	_ = json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &anon)
	if _, has := anon["user_id"]; has || anon["module"] != "inventory" {
		t.Fatalf("anon line: %v", anon)
	}
}
