package webkit

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

var pprofPaths = []string{"/debug/pprof/", "/debug/pprof/goroutine?debug=1", "/debug/pprof/heap?gc=1", "/debug/pprof/allocs",
	"/debug/pprof/cmdline", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1"}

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
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/debug/pprof/nosuch", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("unknown profile: %d", w.Code)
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

// Nothing in the server may put pprof on the default mux (a consumer serving it would publish the profiles).
func TestPRF01_DefaultServeMuxHasNoPprof(t *testing.T) {
	for _, p := range pprofPaths {
		if _, pattern := http.DefaultServeMux.Handler(httptest.NewRequest(http.MethodGet, p, nil)); pattern != "" {
			t.Errorf("%s is served by http.DefaultServeMux (%q)", p, pattern)
		}
	}
}
