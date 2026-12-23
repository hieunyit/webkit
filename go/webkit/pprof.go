package webkit

// Profiling on the internal ops listener (PRF-01, docs/adr/ADR-pprof-ops.md). The handlers are built on runtime/pprof
// on purpose: importing net/http/pprof, even without using it, registers its routes on http.DefaultServeMux.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"strings"
	"time"
)

const maxProfileSeconds = 300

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
	a.log.Warn("pprof enabled on the ops listener: profiles expose process memory, switch it off after diagnosing")
	ops.HandleFunc("GET /debug/pprof/{$}", pprofIndex)
	ops.HandleFunc("GET /debug/pprof/{name}", pprofNamed)
	ops.HandleFunc("GET /debug/pprof/cmdline", pprofCmdline)
	ops.HandleFunc("GET /debug/pprof/profile", pprofCPU)
	ops.HandleFunc("GET /debug/pprof/trace", pprofTrace)
}

func pprofHeaders(w http.ResponseWriter, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
}

func pprofIndex(w http.ResponseWriter, _ *http.Request) {
	pprofHeaders(w, "text/plain; charset=utf-8")
	_, _ = fmt.Fprintln(w, "profile?seconds=30\ntrace?seconds=1\ncmdline")
	for _, p := range pprof.Profiles() {
		_, _ = fmt.Fprintf(w, "%s (%d)\n", p.Name(), p.Count())
	}
}

// pprofNamed serves a runtime profile (goroutine, heap, allocs, block, mutex, threadcreate). ?debug=1|2 gives text,
// ?gc=1 runs a GC first (heap).
func pprofNamed(w http.ResponseWriter, r *http.Request) {
	p := pprof.Lookup(r.PathValue("name"))
	if p == nil {
		http.NotFound(w, r)
		return
	}
	if r.PathValue("name") == "heap" && r.URL.Query().Get("gc") == "1" {
		runtime.GC()
	}
	debug, _ := strconv.Atoi(r.URL.Query().Get("debug"))
	if debug != 0 {
		pprofHeaders(w, "text/plain; charset=utf-8")
	} else {
		pprofHeaders(w, "application/octet-stream")
	}
	_ = p.WriteTo(w, debug)
}

func pprofCmdline(w http.ResponseWriter, _ *http.Request) {
	pprofHeaders(w, "text/plain; charset=utf-8")
	_, _ = fmt.Fprint(w, strings.Join(os.Args, "\x00"))
}

func pprofCPU(w http.ResponseWriter, r *http.Request) {
	pprofHeaders(w, "application/octet-stream")
	if err := pprof.StartCPUProfile(w); err != nil { // one at a time per process
		http.Error(w, "CPU profile already running", http.StatusConflict)
		return
	}
	defer pprof.StopCPUProfile()
	pprofWait(r.Context(), r, 30)
}

func pprofTrace(w http.ResponseWriter, r *http.Request) {
	pprofHeaders(w, "application/octet-stream")
	if err := trace.Start(w); err != nil {
		http.Error(w, "trace already running", http.StatusConflict)
		return
	}
	defer trace.Stop()
	pprofWait(r.Context(), r, 1)
}

// pprofWait waits ?seconds (default def, at most maxProfileSeconds) or until the client goes away.
func pprofWait(ctx context.Context, r *http.Request, def int) {
	n, err := strconv.Atoi(r.URL.Query().Get("seconds"))
	if err != nil || n <= 0 {
		n = def
	}
	select {
	case <-time.After(time.Duration(min(n, maxProfileSeconds)) * time.Second):
	case <-ctx.Done():
	}
}
