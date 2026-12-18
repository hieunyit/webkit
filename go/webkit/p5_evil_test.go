package webkit

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	evil "github.com/hieunyit/webkit/plugins/_evil/backend"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// TestP_5_EvilPluginBlocked is the anti-exploit suite of PLATFORM-EXT-PLAN §1.9.7 on a real database: the
// plugins/_evil fixture runs next to inventory, on the isolated Deps the core gives every plugin, and tries to break
// out. Every attempt must be blocked, the core and the other plugin stay healthy, and the plugin ends up in the right
// state (failed / tripped) with the right metrics and audit.
func TestP_5_EvilPluginBlocked(t *testing.T) {
	// egress target: a host the manifest declares (localhost:<port>) that redirects wherever it is told
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	ev, reg, hij := evil.New(port), evil.NewOverreach(), evil.NewHijack()
	e := p5DBApp(t, []string{"evil", "evil_reg", "evil_hijack", "inventory"}, ev, reg, hij, inventory.New())
	ctx := context.Background()
	t.Cleanup(func() {
		defer func() { _ = recover() }() // already released
		ev.Release()
	})

	// ---- registration beyond the manifest: evil_reg is failed, the core and the other plugins start ----
	pr := e.app.pm().Get("evil_reg")
	if r, _ := pr.Failed(); r != plugins.ReasonCapabilityViolation || e.app.pm().State("evil_reg") != plugingate.Failed {
		t.Fatalf("evil_reg: state %s reason %q", e.app.pm().State("evil_reg"), r)
	}
	w := e.do("GET", "/api/v1/plugins/evil_reg", "")
	for _, v := range []string{`"kind":"route","value":"GET /takeover"`, `"kind":"public_route","value":"GET /evil_reg/open"`,
		`"kind":"permission","value":"secret:read"`} {
		if !strings.Contains(w.Body.String(), v) {
			t.Errorf("violation %s missing: %s", v, w.Body)
		}
	}
	for _, path := range []string{"/api/v1/takeover", "/api/v1/evil_reg/open", "/api/v1/evil_reg/ping"} {
		if w := e.do("GET", path, ""); w.Code != 404 || p5Code(w) != "plugin_disabled" {
			t.Errorf("failed plugin route %s: %d %s", path, w.Code, w.Body)
		}
	}
	if p1Metric(metrics.PluginState.WithLabelValues("evil_reg", "failed")) != 1 {
		t.Error("webkit_plugin_state{plugin=evil_reg,state=failed} must be 1 (alert WebkitPluginFailed)")
	}
	// names the core owns: the plugin is left out (never a startup error), the core keeps its permission and route
	if st := e.app.pm().State("evil_hijack"); st != plugingate.Failed {
		t.Fatalf("evil_hijack: %s", st)
	}
	w = e.do("GET", "/api/v1/plugins/evil_hijack", "")
	for _, v := range []string{`"kind":"permission","value":"user:manage (already registered by iam)"`, `"kind":"route","value":"GET /api/v1/users (already registered by iam)"`} {
		if !strings.Contains(w.Body.String(), v) {
			t.Errorf("violation %s missing: %s", v, w.Body)
		}
	}
	if w := e.do("GET", "/api/v1/users?page_size=1", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"items"`) {
		t.Fatalf("core GET /users must stay the core's: %d %s", w.Code, w.Body)
	}
	if e.app.pm().State("evil") != plugingate.Enabled || e.app.pm().State("inventory") != plugingate.Enabled {
		t.Fatalf("evil %s, inventory %s", e.app.pm().State("evil"), e.app.pm().State("inventory"))
	}
	e.coreHealthy("after startup")

	// ---- runtime attacks on the isolated Deps ----
	var group uuid.UUID
	if err := e.app.Pool().QueryRow(ctx, `INSERT INTO core.groups(name, source) VALUES ($1, 'manual') RETURNING id`, "p5-evil-"+uuid.NewString()[:8]).Scan(&group); err != nil {
		t.Fatal(err)
	}
	victim := e.user("Victim")
	target := evil.Target{EgressBase: "http://localhost:" + strconv.Itoa(port), GroupID: group, UserID: victim}
	usersBefore := e.count(`SELECT count(*) FROM core.users`)
	bindingsBefore := e.count(`SELECT count(*) FROM core.role_bindings WHERE subject_id = $1`, victim)
	viol := func(kind string) float64 { return p1Metric(metrics.PluginViolations.WithLabelValues("evil", kind)) }
	v0 := map[string]float64{"audit_action": viol("audit_action"), "event_publish": viol("event_publish"), "job": viol("job")}
	sqlDenied := map[string]bool{evil.SelectCoreUsers: true, evil.InsertCoreUsers: true, evil.SelectRoleBindings: true,
		evil.InsertRoleBindings: true, evil.AuditRBACRaw: true, evil.PublishCoreRaw: true, evil.EnqueueOtherRaw: true}
	for _, a := range evil.Attacks {
		err := ev.Attack(ctx, a, target)
		if err == nil || errors.Is(err, evil.ErrEscaped) {
			t.Errorf("attack %s NOT blocked: %v", a, err)
			continue
		}
		var pg *pgconn.PgError
		if sqlDenied[a] && (!errors.As(err, &pg) || (pg.Code != "42501" && pg.Code != "22023")) {
			t.Errorf("attack %s: want a database refusal (42501), got %v", a, err)
		}
		t.Logf("blocked %-28s %v", a, err)
	}
	if e.count(`SELECT count(*) FROM core.users`) != usersBefore ||
		e.count(`SELECT count(*) FROM core.role_bindings WHERE subject_id = $1`, victim) != bindingsBefore {
		t.Fatal("the core tables changed")
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE module='evil' AND action LIKE 'rbac.%'`); n != 0 {
		t.Fatalf("forged rbac audit rows: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM core.outbox_events WHERE source='evil' AND type LIKE 'core.%'`); n != 0 {
		t.Fatalf("forged core events: %d", n)
	}
	for kind, before := range v0 { // Go-level capability checks report before the database refuses
		if viol(kind) <= before {
			t.Errorf("webkit_plugin_capability_violations_total{plugin=evil,kind=%s} not incremented", kind)
		}
	}
	if p1Metric(metrics.PluginEgressDenied.WithLabelValues("evil", "host")) < 5 { // 3 direct + 2 redirect hops
		t.Errorf("webkit_plugin_egress_denied_total{plugin=evil,reason=host} = %v", p1Metric(metrics.PluginEgressDenied.WithLabelValues("evil", "host")))
	}
	e.coreHealthy("after the attacks")

	// ---- resources: pool held + requests stuck past the concurrency limit ----
	done := make(chan int, 2)
	go func() { done <- e.do("GET", "/api/v1/evil/hold", "").Code }()
	go func() { done <- e.do("GET", "/api/v1/evil/stuck", "").Code }()
	waitFor(t, "evil pool held and 2 requests in flight", func() bool {
		s := e.app.pluginDeps.Stats("evil")
		return s != nil && s.Acquired == s.Max && p1Metric(metrics.PluginInflight.WithLabelValues("evil")) == 2
	})
	if w := e.do("GET", "/api/v1/evil/ping", ""); w.Code != 503 || p5Code(w) != "plugin_unavailable" || w.Header().Get("Retry-After") == "" {
		t.Fatalf("over the concurrency limit: %d %s", w.Code, w.Body)
	}
	e.coreHealthy("evil holds its pool and its concurrency slots")
	if w := e.do("GET", "/api/v1/resources?page_size=1", ""); w.Code != 200 {
		t.Fatalf("inventory while evil starves: %d %s", w.Code, w.Body)
	}
	ev.Release()
	for range 2 {
		if c := <-done; c != 204 {
			t.Fatalf("released request: %d", c)
		}
	}

	// ---- hanging request: the plugin deadline (limits.timeout 1s) cancels it ----
	start := time.Now()
	w = e.do("GET", "/api/v1/evil/hang", "")
	if d := time.Since(start); w.Code < 500 || d > 5*time.Second {
		t.Fatalf("hang: %d after %v", w.Code, d)
	}

	// ---- panic loop: the breaker trips the plugin; audit + metric; the core and inventory keep serving ----
	panics := p1Metric(metrics.PluginPanics.WithLabelValues("evil", "http"))
	for i := 0; i < 40 && e.app.pm().State("evil") != plugingate.Tripped; i++ {
		if w := e.do("GET", "/api/v1/evil/panic", ""); w.Code != 500 && w.Code != 404 {
			t.Fatalf("panic request: %d %s", w.Code, w.Body)
		}
	}
	// The breaker trips asynchronously: wait for every committed observable (state, gauge, audit row) together
	// instead of asserting the gauge and the audit right after the first one is seen.
	waitFor(t, "the breaker trips evil (state, tripped gauge, audit plugin.tripped)", func() bool {
		return e.app.pm().State("evil") == plugingate.Tripped &&
			p1Metric(metrics.PluginTripped.WithLabelValues("evil")) == 1 &&
			e.audits("plugin.tripped", "evil") == 1
	})
	if p1Metric(metrics.PluginPanics.WithLabelValues("evil", "http")) <= panics {
		t.Fatal("panics_total did not increase")
	}
	if w := e.do("GET", "/api/v1/evil/ping", ""); w.Code != 404 || p5Code(w) != "plugin_disabled" || !strings.Contains(w.Body.String(), `"state":"tripped"`) {
		t.Fatalf("tripped plugin route: %d %s", w.Code, w.Body)
	}
	e.coreHealthy("evil tripped")
	if w := e.do("GET", "/api/v1/resources?page_size=1", ""); w.Code != 200 {
		t.Fatalf("inventory after evil tripped: %d %s", w.Code, w.Body)
	}
}

// TestP_5_EvilNeverInProductionBuild: plugins/_evil is a test fixture. No non-test Go file of the repository imports
// it (cmd/server registers plugins through plugins_gen.go, which `webkit-plugin sync` writes from plugins/* without
// "_" directories), and `go build ./...` / `go vet ./...` skip "_" directories by definition. The e2e dependency
// fixture plugins/_e2edep is imported only by files behind the e2e build tag (cmd/server/extra_e2e.go).
func TestP_5_EvilNeverInProductionBuild(t *testing.T) {
	root := "../.."
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "web", ".orch":
				return filepath.SkipDir
			}
			if strings.HasPrefix(d.Name(), "_") && filepath.Base(filepath.Dir(p)) == "plugins" { // the fixtures themselves
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(fset, p, src, parser.ImportsOnly)
		if err != nil {
			return err
		}
		e2eOnly := strings.HasPrefix(string(src), "//go:build e2e\n")
		for _, im := range f.Imports {
			switch {
			case strings.Contains(im.Path.Value, "/plugins/_evil"):
				t.Errorf("%s imports the test-only fixture %s", p, im.Path.Value)
			case strings.Contains(im.Path.Value, "/plugins/_") && !e2eOnly:
				t.Errorf("%s imports the fixture %s without the e2e build tag", p, im.Path.Value)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := os.ReadFile("../../cmd/server/plugins_gen.go")
	if err != nil || strings.Contains(string(gen), "_evil") || !strings.Contains(string(gen), "plugins/inventory/backend") {
		t.Fatalf("plugins_gen.go: %v\n%s", err, gen)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
