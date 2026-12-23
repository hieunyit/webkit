package webkit

// Profiling on the internal ops listener (PRF-01, docs/adr/ADR-pprof-ops.md). The handlers are built on runtime/pprof
// on purpose: importing net/http/pprof, even without using it, registers its routes on http.DefaultServeMux. There is no
// cmdline endpoint (os.Args), and one request runs at a time so that profiling cannot pile up on a struggling pod.

import (
	"context"
	"fmt"
	"net/http"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"time"
)

const (
	maxProfileSeconds = 300
	maxTraceSeconds   = 30 // a trace grows with every scheduling event
)

// mountPprof adds /debug/pprof/ to the ops mux when observability.pprof is on. It refuses to when the ops endpoints share
// the main port (production does not start like that, see config.Validate).
func (a *App) mountPprof(ops *http.ServeMux, opsAddr string) {
	if !a.cfg.Observability.Pprof {
		return
	}
	if opsAddr == "" || opsAddr == "-" {
		a.log.Warn("pprof_ignored_no_ops_listener: observability.pprof needs a separate server.ops_addr")
		return
	}
	a.log.Warn("pprof enabled on the ops listener: profiles show stacks, allocation sizes and argument values, switch it off after diagnosing")
	slot := make(chan struct{}, 1)
	handle := func(pattern string, h http.HandlerFunc) {
		ops.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			select {
			case slot <- struct{}{}:
				defer func() { <-slot }()
				h(w, r)
			default:
				http.Error(w, "another pprof request is running", http.StatusTooManyRequests)
			}
		})
	}
	handle("GET /debug/pprof/{$}", pprofIndex)
	handle("GET /debug/pprof/{name}", pprofNamed)
	handle("GET /debug/pprof/profile", pprofCPU)
	handle("GET /debug/pprof/trace", pprofTrace)
}

func pprofHeaders(w http.ResponseWriter, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
}

func pprofIndex(w http.ResponseWriter, _ *http.Request) {
	pprofHeaders(w, "text/plain; charset=utf-8")
	_, _ = fmt.Fprintln(w, "profile?seconds=30\ntrace?seconds=1")
	for _, p := range pprof.Profiles() {
		_, _ = fmt.Fprintf(w, "%s (%d)\n", p.Name(), p.Count())
	}
}

// pprofNamed serves a runtime profile (goroutine, heap, allocs, block, mutex, threadcreate). ?debug=1|2 gives text.
// There is no ?gc=1: a caller must not be able to force garbage collections.
func pprofNamed(w http.ResponseWriter, r *http.Request) {
	p := pprof.Lookup(r.PathValue("name"))
	if p == nil {
		http.NotFound(w, r)
		return
	}
	debug, _ := strconv.Atoi(r.URL.Query().Get("debug"))
	if debug != 0 {
		pprofHeaders(w, "text/plain; charset=utf-8")
	} else {
		pprofHeaders(w, "application/octet-stream")
	}
	_ = p.WriteTo(w, debug)
}

func pprofCPU(w http.ResponseWriter, r *http.Request) {
	pprofHeaders(w, "application/octet-stream")
	if err := pprof.StartCPUProfile(w); err != nil { // one at a time per process
		http.Error(w, "CPU profile already running", http.StatusConflict)
		return
	}
	defer pprof.StopCPUProfile()
	pprofWait(r.Context(), r, 30, maxProfileSeconds)
}

func pprofTrace(w http.ResponseWriter, r *http.Request) {
	pprofHeaders(w, "application/octet-stream")
	if err := trace.Start(w); err != nil {
		http.Error(w, "trace already running", http.StatusConflict)
		return
	}
	defer trace.Stop()
	pprofWait(r.Context(), r, 1, maxTraceSeconds)
}

// pprofSeconds reads ?seconds: def when absent or invalid, at most limit.
func pprofSeconds(r *http.Request, def, limit int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("seconds"))
	if err != nil || n <= 0 {
		n = def
	}
	return min(n, limit)
}

// pprofWait waits pprofSeconds or until the client goes away.
func pprofWait(ctx context.Context, r *http.Request, def, limit int) {
	select {
	case <-time.After(time.Duration(pprofSeconds(r, def, limit)) * time.Second):
	case <-ctx.Done():
	}
}
