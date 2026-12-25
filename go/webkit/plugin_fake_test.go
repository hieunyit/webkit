package webkit

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// p1Fake is the test-only plugin of P1: one contribution of every gated kind (route, job, obligation job, event
// subscription, search, export kind, saved filter, personal data, anonymize, settings) so the gate matrix and the
// isolation paths can be exercised without a real plugin.
type p1Fake struct {
	module.Base
	id       string
	manifest string
	extra    func(r module.Router) // extra routes (capability violation tests)
	initErr  error
	initPan  bool
	initHang bool

	block   chan struct{} // /slow waits on it
	jobRuns atomic.Int64
	obRuns  atomic.Int64
	evRuns  atomic.Int64
	pdCalls atomic.Int64
	anCalls atomic.Int64
	mu      sync.Mutex
	deps    module.Deps
}

const p1FakeManifest = `
id: p1fake
name: {vi: Plugin giả P1, en: P1 fake plugin}
description: {vi: Chỉ dùng trong test, en: Test only}
version: 1.2.3
webkit_compat: ">=0.0.0"
default_enabled: true
security_relevant: true
limits:
  concurrency: 2
  rate_limit: 1000
  burst: 1000
  job_workers: 2
capabilities:
  routes: [/p1fake]
  public_routes:
    - {method: GET, path: /p1fake/public, reason: health probe of the fake plugin}
  permissions: ["p1fake:*"]
  audit_actions: ["p1fake.*"]
  events_publish: ["p1fake.*"]
  events_subscribe: ["p1fake.*"]
  jobs: ["p1fake.*"]
  personal_data: true
  search: true
  csv_exports: [p1fake_items]
  saved_filters: [p1fake_items]
  settings: ["p1fake.*"]
`

func newP1Fake() *p1Fake {
	return &p1Fake{id: "p1fake", manifest: p1FakeManifest, block: make(chan struct{})}
}

func (p *p1Fake) Name() string     { return p.id }
func (p *p1Fake) Manifest() []byte { return []byte(p.manifest) }

func (p *p1Fake) Permissions() []module.Permission {
	return []module.Permission{{Code: p.id + ":read", Description: module.I18n{"vi": "Đọc", "en": "Read"}}}
}

func (p *p1Fake) AuditActions() []module.AuditAction {
	return []module.AuditAction{module.Action(p.id+".did", "Làm", "Did").WithFields("n")}
}

func (p *p1Fake) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: p.id + ".threshold", Label: module.I18n{"vi": "Ngưỡng", "en": "Threshold"},
			Schema: []byte(`{"type":"integer","minimum":0}`), Default: []byte(`5`)},
		{Key: p.id + ".api_key", Label: module.I18n{"vi": "Khoá", "en": "Key"},
			Schema: []byte(`{"type":"string","x-secret":true}`), Default: []byte(`""`)},
	}
}

func (p *p1Fake) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{Name: p.id + ".work", Handle: func(context.Context, module.Job) error { p.jobRuns.Add(1); return nil }},
		{Name: p.id + ".cleanup", Obligation: true, Handle: func(context.Context, module.Job) error { p.obRuns.Add(1); return nil }},
		{Name: p.id + ".boom", Handle: func(context.Context, module.Job) error { panic("job boom") }},
	}
}

func (p *p1Fake) Events() []module.Subscription {
	return []module.Subscription{{Name: p.id + ".on_thing", Event: p.id + ".thing",
		Handle: func(context.Context, module.Event) error { p.evRuns.Add(1); return nil }}}
}

func (p *p1Fake) Init(ctx context.Context, d module.Deps) error {
	if p.initPan {
		panic("init boom")
	}
	if p.initHang { // P7 (M6): an Init that ignores its deadline
		<-p.block
	}
	p.mu.Lock()
	p.deps = d
	p.mu.Unlock()
	return p.initErr
}

func (p *p1Fake) Routes(r module.Router) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	r.GET("/"+p.id+"/ping", ok, module.Require(p.id+":read"))
	if p.id != "p1fake" {
		return
	}
	r.GET("/p1fake/public", ok, module.Public())
	r.GET("/p1fake/panic", func(http.ResponseWriter, *http.Request) { panic("handler boom") }, module.Require("p1fake:read"))
	r.GET("/p1fake/fail", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, module.Require("p1fake:read"))
	r.GET("/p1fake/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-p.block:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusNoContent)
	}, module.Require("p1fake:read"))
	if p.extra != nil {
		p.extra(r)
	}
}

func (p *p1Fake) Extensions() module.Extensions {
	if p.id != "p1fake" {
		return module.Extensions{}
	}
	return module.Extensions{
		Search:       []module.SearchProvider{p1Search{}},
		ExportKinds:  []module.ExportKind{p1Export{}},
		SavedFilters: []module.SavedFilterTarget{{Code: "p1fake_items", Label: module.I18n{"vi": "x", "en": "x"}, Permission: "p1fake:read"}},
		PersonalData: []module.PersonalDataProvider{p1PD{p}},
		Anonymize:    []module.AnonymizeProvider{p1PD{p}},
	}
}

type p1Search struct{}

func (p1Search) Kind() string       { return "p1fake" }
func (p1Search) Label() module.I18n { return module.I18n{"vi": "Giả", "en": "Fake"} }
func (p1Search) Search(_ context.Context, q string, _ int) ([]module.SearchHit, error) {
	return []module.SearchHit{{ID: uuid.New(), Title: "fake " + q, Link: "/p1fake", Score: 1}}, nil
}

type p1Export struct{}

func (p1Export) Code() string                { return "p1fake_items" }
func (p1Export) Permission() string          { return "p1fake:read" }
func (p1Export) Columns() []module.ColumnDef { return []module.ColumnDef{{Key: "id"}} }
func (p1Export) Write(_ context.Context, _ map[string]any, emit func([]string) error) error {
	return emit([]string{"1"})
}

type p1PD struct{ p *p1Fake }

func (p1PD) Kind() string { return "items" }
func (d p1PD) ExportPersonalData(context.Context, uuid.UUID) (any, error) {
	d.p.pdCalls.Add(1)
	return []string{"fake-item"}, nil
}
func (d p1PD) AnonymizeUser(context.Context, pgx.Tx, uuid.UUID) error { d.p.anCalls.Add(1); return nil }

// p1Dep requires p1fake (dependency rules).
func newP1Dep() *p1Fake {
	m := strings.NewReplacer("id: p1fake", "id: p1dep", "p1fake", "p1dep").Replace(p1FakeManifest)
	m = strings.Replace(m, "default_enabled: true", "default_enabled: true\nrequires: [p1fake]", 1)
	m = strings.Replace(m, "security_relevant: true", "security_relevant: false", 1)
	return &p1Fake{id: "p1dep", manifest: m, block: make(chan struct{})}
}

func p1JSON(b []byte) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}
