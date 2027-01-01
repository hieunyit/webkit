package webkit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

func t2Addr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// EXTERNAL-7 4.3: after SIGTERM the app answers /readyz with 503 but keeps serving for server.shutdown_delay (endpoints
// and the ingress learn about it meanwhile); a request that outlives the HTTP budget is cut instead of keeping what it
// holds; a DB connection that never comes back does not hold Close.
func TestT_2_ShutdownDrainsThenCuts(t *testing.T) {
	cfg := loadT2Config(t, "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\nserver:\n  shutdown_delay: 1s\n")
	cfg.HTTP.Addr = t2Addr(t)
	a := New(cfg)
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.pool = extPool(t) // readyz checks the applied core migrations even on a fresh database
	var logs bytes.Buffer
	a.SetLogger(newLogger(&logs, cfg))
	drain := newPluginDrain(t, a)
	held := drain.hold(t)
	defer held.Release()
	worker := workerShutdownTimeout
	workerShutdownTimeout = 300 * time.Millisecond
	t.Cleanup(func() { workerShutdownTimeout = worker })
	h1, p1 := httpShutdownTimeout, poolCloseTimeout
	httpShutdownTimeout, poolCloseTimeout = 500*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { httpShutdownTimeout, poolCloseTimeout = h1, p1 })

	cut := make(chan struct{})
	a.Mount("/readyz", a.readyz())
	a.Mount("/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "pong") }))
	a.Mount("/stream", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
		close(cut)
	}))
	ctx, sigterm := context.WithCancel(context.Background())
	defer sigterm()
	served := make(chan error, 1)
	go func() { served <- a.Serve(ctx) }()

	get := func(path string) (int, error) {
		c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}} // a new connection, like a load balancer
		resp, err := c.Get("http://" + cfg.HTTP.Addr + path)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}
	for i := 0; ; i++ {
		if _, err := get("/ping"); err == nil {
			break
		} else if i == 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, err := get("/readyz"); err != nil || code != http.StatusOK {
		t.Fatalf("readyz before shutdown: %d %v, want 200", code, err)
	}
	stream, err := http.Get("http://" + cfg.HTTP.Addr + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Body.Close() }()

	conn, err := a.pool.Acquire(context.Background()) // a query that never returns its connection
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	start := time.Now()
	sigterm()
	time.Sleep(200 * time.Millisecond)
	if code, err := get("/readyz"); err != nil || code != http.StatusServiceUnavailable {
		t.Errorf("readyz during the delay: %d %v, want 503", code, err)
	}
	if code, err := get("/ping"); err != nil || code != http.StatusOK {
		t.Errorf("request during the delay: %d %v, want 200", code, err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("Serve did not return")
	}
	if d := time.Since(start); d < time.Second {
		t.Errorf("stopped after %v, want at least the 1s delay", d)
	}
	select {
	case <-cut:
	case <-time.After(2 * time.Second):
		t.Error("the stream that outlived the budget still runs after Serve returned")
	}
	closed := make(chan struct{})
	go func() { a.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("Close waits forever for a connection in use")
	}
	conn.Release()
	drain.check(t, held, logs.String())
}

const pluginDrainWarning = "shutdown: plugin pool close continuing after timeout"

type pluginDrain struct {
	builder    *pluginiso.Builder
	idle, busy *pgxpool.Pool
}

func newPluginDrain(t *testing.T, a *App) pluginDrain {
	t.Helper()
	b := pluginiso.New(pluginiso.Config{MainURL: testdb.URL(t)})
	a.pluginDeps = b
	for _, id := range []string{"idle", "busy"} {
		if _, err := b.BuildTrusted(t.Context(), id, &module.PluginManifest{}, 1, module.Deps{}, func() module.Capabilities { return module.Capabilities{} }); err != nil {
			t.Fatal(err)
		}
	}
	return pluginDrain{b, b.Pool("idle"), b.Pool("busy")}
}

func (d pluginDrain) hold(t *testing.T) *pgxpool.Conn {
	t.Helper()
	c, err := d.busy.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (d pluginDrain) check(t *testing.T, held *pgxpool.Conn, logs string) {
	t.Helper()
	if strings.Count(logs, pluginDrainWarning) != 1 || strings.Contains(logs, testdb.URL(t)) {
		t.Error("expected one plugin drain warning without a DSN")
	}
	if len(d.builder.IDs()) != 0 || d.builder.Stats("busy") != nil {
		t.Fatal("draining pools still registered")
	}
	if d.idle.Stat().TotalConns() != 0 {
		t.Error("idle pool blocked by busy pool")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.builder.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("pending drain lost after timeout: %v", err)
	}
	held.Release()
	wait, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	if err := d.builder.Close(wait); err != nil || d.busy.Stat().TotalConns() != 0 {
		t.Fatalf("late release did not finish drain: %v", err)
	}
}

func TestPluginPoolDirectClose(t *testing.T) {
	old := poolCloseTimeout
	poolCloseTimeout = 500 * time.Millisecond
	t.Cleanup(func() { poolCloseTimeout = old })
	for _, busy := range []bool{false, true} {
		name := "idle"
		if busy {
			name = "busy"
		}
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.App.DeployEnv = "prod"
			a := New(cfg)
			var logs bytes.Buffer
			a.SetLogger(newLogger(&logs, cfg))
			d := newPluginDrain(t, a)
			a.pool = t2Pool(t)
			var held *pgxpool.Conn
			if busy {
				held = d.hold(t)
				defer held.Release()
				core, err := a.pool.Acquire(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer core.Release()
			}
			done := make(chan struct{})
			go func() { a.Close(); a.Close(); close(done) }()
			select {
			case <-done:
			case <-time.After(poolCloseTimeout + 350*time.Millisecond):
				t.Fatal("Close exceeded shared pool budget")
			}
			if busy {
				d.check(t, held, logs.String())
			} else if strings.Contains(logs.String(), pluginDrainWarning) || d.idle.Stat().TotalConns() != 0 || d.busy.Stat().TotalConns() != 0 {
				t.Error("idle pools should close without warnings")
			}
		})
	}
}

// Observe the context passed to the pool closer when the last module has
// exhausted the worker budget. Serve leaves the drain to App.Close, which
// gives it the pool step's budget, once.
type drainObserver struct {
	plugins.SharedDeps
	calls int
	err   error
	left  time.Duration // time left on the context; 0 without a deadline
}

func (d *drainObserver) Close(ctx context.Context) error {
	d.calls++
	d.err = ctx.Err()
	if deadline, ok := ctx.Deadline(); ok {
		d.left = time.Until(deadline)
	}
	return d.err
}

type slowCloser struct{ module.Base }

func (slowCloser) Name() string                    { return "slowcloser" }
func (slowCloser) Close(ctx context.Context) error { <-ctx.Done(); return nil }

func TestPluginPoolExpiredWorkers(t *testing.T) {
	oldWorker, oldPool := workerShutdownTimeout, poolCloseTimeout
	workerShutdownTimeout, poolCloseTimeout = 100*time.Millisecond, 2*time.Second
	t.Cleanup(func() { workerShutdownTimeout, poolCloseTimeout = oldWorker, oldPool })
	cfg := &config.Config{}
	cfg.HTTP.Addr = "127.0.0.1:0"
	a := New(cfg).Use(slowCloser{})
	if err := a.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	observer := &drainObserver{}
	a.pluginDeps = observer
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.Serve(ctx); err != nil {
		t.Fatal(err)
	}
	if observer.calls != 0 {
		t.Fatalf("Serve drained the plugin pools with %v of worker budget left", observer.left)
	}
	a.Close()
	if observer.calls != 1 || observer.err != nil {
		t.Fatalf("plugin closes=%d, context error=%v, want one drain with a live context", observer.calls, observer.err)
	}
	if observer.left <= workerShutdownTimeout || observer.left > poolCloseTimeout {
		t.Fatalf("plugin pool wait=%v, want its own budget of at most %v", observer.left, poolCloseTimeout)
	}
}
