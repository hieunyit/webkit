package webkit

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime/trace"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/platform/config"
)

func pprofMux(enabled bool, opsAddr string) (*http.ServeMux, *bytes.Buffer) {
	var logs bytes.Buffer
	a := &App{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(&logs, nil))}
	a.cfg.Observability.Pprof = enabled
	mux := http.NewServeMux()
	a.mountPprof(mux, opsAddr)
	return mux, &logs
}

var pprofPaths = []string{"/debug/pprof/", "/debug/pprof/goroutine?debug=1", "/debug/pprof/heap", "/debug/pprof/allocs",
	"/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1"}

func TestPRF01_PprofOnSeparateOpsListener(t *testing.T) {
	mux, logs := pprofMux(true, ":9090")
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, p := range pprofPaths {
		res, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || len(body) == 0 {
			t.Errorf("%s: status %d, %d bytes, %v", p, res.StatusCode, len(body), err)
		}
	}
	for _, p := range []string{"/debug/pprof/nosuch", "/debug/pprof/cmdline"} { // no os.Args over HTTP
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, w.Code)
		}
	}
	if !strings.Contains(logs.String(), "pprof enabled") {
		t.Errorf("enabling pprof is not logged: %s", logs)
	}
}

func TestPRF01_PprofOffOrSharedPortIsNotMounted(t *testing.T) {
	for _, c := range []struct {
		name    string
		enabled bool
		opsAddr string
		warns   bool
	}{{"off", false, ":9090", false}, {"shared dash", true, "-", true}, {"shared empty", true, "", true}} {
		mux, logs := pprofMux(c.enabled, c.opsAddr)
		for _, p := range pprofPaths {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
			if w.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d, want 404", c.name, p, w.Code)
			}
		}
		if got := strings.Contains(logs.String(), "pprof_ignored_no_ops_listener"); got != c.warns {
			t.Errorf("%s: warned=%v, want %v", c.name, got, c.warns)
		}
	}
}

// While one pprof request runs, every other one is refused; the slot is free again afterwards.
func TestPRF01_PprofOneRequestAtATime(t *testing.T) {
	mux, _ := pprofMux(true, ":9090")
	get := func(ctx context.Context, p string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, p, nil))
		return w.Code
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		get(ctx, "/debug/pprof/trace?seconds=30")
	}()
	defer cancel()
	for deadline := time.Now().Add(10 * time.Second); !trace.IsEnabled(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("trace did not start")
		}
	}
	for _, p := range pprofPaths {
		if code := get(context.Background(), p); code != http.StatusTooManyRequests {
			t.Errorf("%s while busy: %d, want 429", p, code)
		}
	}
	cancel()
	<-done
	if code := get(context.Background(), "/debug/pprof/"); code != http.StatusOK {
		t.Errorf("after the trace ended: %d", code)
	}
}

func TestPRF01_PprofDurationIsCapped(t *testing.T) {
	for q, want := range map[string]int{"": 1, "?seconds=0": 1, "?seconds=x": 1, "?seconds=5": 5, "?seconds=100000": maxTraceSeconds} {
		if got := pprofSeconds(httptest.NewRequest(http.MethodGet, "/debug/pprof/trace"+q, nil), 1, maxTraceSeconds); got != want {
			t.Errorf("%q: %d, want %d", q, got, want)
		}
	}
}

// Nothing in the server may put pprof on the default mux (a consumer serving it would publish the profiles).
func TestPRF01_DefaultServeMuxHasNoPprof(t *testing.T) {
	for _, p := range pprofPaths {
		if _, pattern := http.DefaultServeMux.Handler(httptest.NewRequest(http.MethodGet, p, nil)); pattern != "" {
			t.Errorf("%s is served by http.DefaultServeMux (%q)", p, pattern)
		}
	}
}
