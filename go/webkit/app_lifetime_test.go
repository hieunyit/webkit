package webkit

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/workspace"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type lifetimeModule struct {
	module.Base
	name  string
	init  func(module.Deps) error
	order *[]string
}

func (m lifetimeModule) Name() string { return m.name }
func (m lifetimeModule) Init(_ context.Context, d module.Deps) error {
	if m.init != nil {
		return m.init(d)
	}
	return nil
}
func (m lifetimeModule) Close(context.Context) error {
	*m.order = append(*m.order, m.name)
	return nil
}

func TestAppLifetime(t *testing.T) {
	for _, path := range []string{"close", "init failure", "serve"} {
		t.Run(path, func(t *testing.T) {
			r04DevApprove(t)
			t.Setenv("WEBKIT_PLUGINS_WORKSPACE_DIR", t.TempDir())
			cfg := &config.Config{}
			cfg.HTTP.Addr = "127.0.0.1:0"
			a := New(cfg)
			started, stopped := make(chan struct{}), make(chan struct{})
			var cancels, stops atomic.Int32
			a.workspaceTicker = func(time.Duration) (<-chan time.Time, func()) {
				close(started)
				return nil, func() {
					if _, err := a.workspaces.Sweep(time.Now()); err != nil {
						t.Errorf("workspace unavailable before ticker stopped: %v", err)
					}
					stops.Add(1)
				}
			}
			initErr := errors.New("init failed")
			var ws *workspace.Manager
			var order []string
			a.Use(lifetimeModule{name: "first", order: &order}, lifetimeModule{name: "second", order: &order, init: func(d module.Deps) error {
				ws = a.workspaces
				cancel := a.life.cancel
				a.life.cancel = func() { cancels.Add(1); cancel() }
				select {
				case <-started:
				case <-time.After(3 * time.Second):
					return errors.New("sweep did not start")
				}
				ready := make(chan struct{})
				d.Go("observer", func(ctx context.Context) {
					close(ready)
					<-ctx.Done()
					close(stopped)
				})
				<-ready
				if path == "init failure" {
					return initErr
				}
				return nil
			}}).UsePlugin(newP1Fake())

			done := make(chan error, 1)
			go func() {
				err := a.Build(context.Background())
				if err == nil {
					switch path {
					case "close":
						a.Close()
					case "serve":
						ctx, cancel := context.WithCancel(context.Background())
						cancel()
						err = a.Serve(ctx)
					}
				}
				done <- err
			}()
			select {
			case err := <-done:
				if path == "init failure" && !errors.Is(err, initErr) || path != "init failure" && err != nil {
					t.Fatalf("unexpected result: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("shutdown blocked")
			}
			select {
			case <-stopped:
			default:
				t.Fatal("Deps.Go did not finish before shutdown returned")
			}
			if stops.Load() != 1 {
				t.Fatal("sweep still running")
			}
			if _, err := ws.Sweep(time.Now()); !errors.Is(err, module.ErrWorkspaceClosed) {
				t.Fatalf("workspace still open: %v", err)
			}
			a.Close()
			a.Close()
			if stops.Load() != 1 || cancels.Load() != 1 {
				t.Fatalf("ticker stops=%d cancellations=%d", stops.Load(), cancels.Load())
			}
			if path == "serve" && !slices.Equal(order, []string{"second", "first"}) {
				t.Fatalf("close order: %v", order)
			}
		})
	}
}

func TestAppLifetimeBoundedWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		a, err := build(t, lifetimeModule{name: "stuck", init: func(d module.Deps) error {
			d.Go("blocked", func(context.Context) { <-release })
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		a.Close()
		a.Close()
		if elapsed := time.Since(start); elapsed != workerShutdownTimeout {
			t.Fatalf("waited %v, want one worker timeout", elapsed)
		}
	})
}

func TestAppLifetimeBuildRetry(t *testing.T) {
	r04DevApprove(t)
	t.Setenv("WEBKIT_PLUGINS_WORKSPACE_DIR", t.TempDir())
	fail := true
	a := New(&config.Config{}).Use(lifetimeModule{name: "retry", init: func(module.Deps) error {
		if fail {
			return errors.New("retry")
		}
		return nil
	}}).UsePlugin(newP1Fake())
	defer a.Close()
	if err := a.Build(t.Context()); err == nil {
		t.Fatal("expected first build to fail")
	}
	fail = false
	if err := a.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := a.life.ctx.Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.workspaces.Sweep(time.Now()); err != nil {
		t.Fatal(err)
	}
}
