package webkit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type specMod struct {
	tm
	spec string
}

func (s specMod) OpenAPI() []byte { return []byte(s.spec) }

const n3ModSpec = `openapi: 3.1.0
info: {title: n3, version: "1"}
servers: [{url: /api/v1}]
tags: [{name: n3}]
paths:
  /n3-old:
    get:
      operationId: listN3Old
      tags: [n3]
      deprecated: true
      x-deprecated-at: 2026-12-01
      x-sunset: '2027-06-30'
      x-replaced-by: listN3New
      x-permission: n3:read
      responses: {'200': {description: ok}}
  /n3-new:
    get:
      operationId: listN3New
      tags: [n3]
      x-permission: n3:read
      responses: {'200': {description: ok}}
  /n3-csv:
    get:
      operationId: getN3Csv
      tags: [n3]
      x-permission: n3:read
      responses: {'200': {description: ok}}
  /n3-secret:
    get:
      operationId: getN3Secret
      tags: [n3]
      x-permission: n3:read
      responses: {'200': {description: ok}}
`

func n3App(t *testing.T, cfg *config.Config) *App {
	t.Helper()
	jsonOK := func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, 200, map[string]any{"items": []string{"a"}})
	}
	m := specMod{spec: n3ModSpec, tm: tm{name: "n3", perms: []string{"n3:read"}, setup: func(r module.Router) {
		r.GET("/n3-old", jsonOK, module.Require("n3:read"))
		r.GET("/n3-new", jsonOK, module.Require("n3:read"))
		r.GET("/n3-csv", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/csv")
			_, _ = w.Write([]byte("a,b\n"))
		}, module.Require("n3:read"))
		r.GET("/n3-secret", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			httpx.JSON(w, 200, map[string]string{"secret": "x"})
		}, module.Require("n3:read"))
	}}}
	a := New(cfg).Use(m).SetDeps(func(d *module.Deps) { d.Authz = allow{} })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return a
}

func n3Get(a *App, path string, ctx func(context.Context) context.Context, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	c := module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()})
	if ctx != nil {
		c = ctx(c)
	}
	r = r.WithContext(c)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}

// #7 (spec 11, 3.3, A43): a deprecated operation answers Deprecation/Sunset/Link and is counted per client.
func TestN_7_DeprecationHeadersAndMetric(t *testing.T) {
	a := n3App(t, &config.Config{})
	w := n3Get(a, "/api/v1/n3-old", nil)
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Deprecation"); got != "@1796083200" { // 2026-12-01T00:00:00Z
		t.Errorf("Deprecation %q", got)
	}
	if got := w.Header().Get("Sunset"); got != "Wed, 30 Jun 2027 00:00:00 GMT" {
		t.Errorf("Sunset %q", got)
	}
	if got := w.Header().Get("Link"); got != `</api/v1/n3-new>; rel="successor-version"` {
		t.Errorf("Link %q", got)
	}
	if w := n3Get(a, "/api/v1/n3-new", nil); w.Header().Get("Deprecation") != "" || w.Header().Get("Sunset") != "" {
		t.Error("a current operation carries no deprecation headers")
	}
	ctr := func(client string) float64 {
		var m dto.Metric
		if err := metrics.DeprecatedCalls.WithLabelValues("GET /n3-old", client).Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetCounter().GetValue()
	}
	tok := uuid.New()
	withTok := func(c context.Context) context.Context { return auth.WithToken(c, &auth.TokenInfo{ID: tok}) }
	user0, tok0 := ctr("user"), ctr("token:"+tok.String())
	n3Get(a, "/api/v1/n3-old", nil)
	n3Get(a, "/api/v1/n3-old", withTok)
	n3Get(a, "/api/v1/n3-old", withTok)
	if ctr("user")-user0 != 1 || ctr("token:"+tok.String())-tok0 != 2 {
		t.Fatalf("counter: user +%v token +%v", ctr("user")-user0, ctr("token:"+tok.String())-tok0)
	}
}

// The client label set is bounded: past the cap every new token is "token:other".
func TestN_7_ClientLabelBounded(t *testing.T) {
	var c clientLabels
	r := httptest.NewRequest("GET", "/", nil)
	for range maxDeprecatedTokenClients {
		if l := c.label(r.WithContext(auth.WithToken(r.Context(), &auth.TokenInfo{ID: uuid.New()}))); l == "token:other" {
			t.Fatal("capped too early")
		}
	}
	if l := c.label(r.WithContext(auth.WithToken(r.Context(), &auth.TokenInfo{ID: uuid.New()}))); l != "token:other" {
		t.Fatalf("over the cap: %q", l)
	}
	if l := c.label(r); l != "anonymous" {
		t.Fatalf("no actor: %q", l)
	}
	if l := c.label(r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "service_account", ID: uuid.New()}))); l != "service_account" {
		t.Fatalf("service account: %q", l)
	}
}

// #13 (A34/A62): every 200 JSON GET gets a weak ETag and honours If-None-Match with 304; CSV and no-store do not.
func TestN_13_ConditionalGET(t *testing.T) {
	a := n3App(t, &config.Config{})
	w := n3Get(a, "/api/v1/n3-new", nil)
	tag := w.Header().Get("ETag")
	if w.Code != 200 || !strings.HasPrefix(tag, `W/"`) || !strings.Contains(w.Body.String(), `"items"`) {
		t.Fatalf("first GET: %d %q %s", w.Code, tag, w.Body.String())
	}
	if w2 := n3Get(a, "/api/v1/n3-new", nil); w2.Header().Get("ETag") != tag {
		t.Fatal("same body, same ETag")
	}
	w = n3Get(a, "/api/v1/n3-new", nil, "If-None-Match", tag)
	if w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
		t.Fatalf("revalidation: %d %q", w.Code, w.Body.String())
	}
	if w = n3Get(a, "/api/v1/n3-new", nil, "If-None-Match", `W/"other", `+strings.TrimPrefix(tag, "W/")); w.Code != 304 {
		t.Fatalf("weak comparison over a list: %d", w.Code)
	}
	if w = n3Get(a, "/api/v1/n3-new", nil, "If-None-Match", `W/"other"`); w.Code != 200 || w.Body.Len() == 0 {
		t.Fatalf("stale tag: %d", w.Code)
	}
	if w = n3Get(a, "/api/v1/n3-csv", nil, "If-None-Match", "*"); w.Code != 200 || w.Header().Get("ETag") != "" {
		t.Fatalf("csv untouched: %d %q", w.Code, w.Header().Get("ETag"))
	}
	if w = n3Get(a, "/api/v1/n3-secret", nil, "If-None-Match", "*"); w.Code != 200 || w.Header().Get("ETag") != "" {
		t.Fatalf("no-store untouched: %d %q", w.Code, w.Header().Get("ETag"))
	}
}

// A handler's own version ETag wins and is compared weakly.
func TestN_13_ConditionalGETKeepsVersionETag(t *testing.T) {
	h := httpx.ConditionalGET(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"v7"`)
		httpx.JSON(w, 200, map[string]int{"version": 7})
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("If-None-Match", `W/"v7"`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 304 || w.Header().Get("ETag") != `"v7"` {
		t.Fatalf("%d %q", w.Code, w.Header().Get("ETag"))
	}
	// errors pass straight through
	h = httpx.ConditionalGET(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{}`))
	}))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 404 || w.Header().Get("ETag") != "" || w.Body.String() != "{}" {
		t.Fatalf("error: %d %q", w.Code, w.Header().Get("ETag"))
	}
}

// #3: the relaxed-configuration warning follows the effective api.validate_requests mode.
func TestN_3_RelaxedWarning(t *testing.T) {
	for mode, want := range map[string]string{"enforce": "", "log": "request_validation_not_enforced", "off": "request_validation_off"} {
		t.Setenv("WEBKIT_API_VALIDATE_REQUESTS", mode)
		a := n3App(t, &config.Config{})
		ws := a.relaxedWarnings()
		switch {
		case want == "" && len(ws) != 0:
			t.Errorf("%s: %v", mode, ws)
		case want != "" && (len(ws) != 1 || ws[0].Code != want || ws[0].Message["en"] == ""):
			t.Errorf("%s: %v", mode, ws)
		}
	}
}
