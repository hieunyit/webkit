package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// Job names of the storage component.
const (
	JobReconcile = "storage.reconcile"
	JobOrphanGC  = "storage.orphan_gc"
)

// Config is storage.* of webkit.yaml (read by the app, see Options in go/webkit).
type Config struct {
	Backend        string // db (default) | s3
	S3             S3Config
	Ceilings       Limits
	ClamAVAddr     string        // storage.scan.clamav_addr; "" = no scanner
	ScanTimeout    time.Duration // storage.scan.timeout (60s)
	DownloadKey    []byte
	PendingTTL     time.Duration // storage.pending_ttl (1h)
	OrphanLimit    int           // storage.orphan_gc.limit per collector and run (500)
	OrphanTimeout  time.Duration // storage.orphan_gc.timeout per collector (2m)
	OrphanSchedule string        // storage.orphan_gc.schedule (*/15 * * * *)
}

// Module is the core storage component ("storage", core schema).
type Module struct {
	module.Base
	cfg        Config
	svc        *Service
	mu         sync.RWMutex
	collectors []namedCollector
	// Active reports whether a module may run now (the plugin gate); nil = always.
	Active func(mod string) bool
}

type namedCollector struct {
	module string
	c      module.OrphanCollector
}

// New returns the storage component. A bad S3 configuration is reported by Init.
func New(cfg Config) *Module {
	if cfg.Ceilings.QuotaBytes <= 0 {
		cfg.Ceilings.QuotaBytes = 10 << 30
	}
	if cfg.Ceilings.MaxObjectBytes <= 0 {
		cfg.Ceilings.MaxObjectBytes = 100 << 20
	}
	if cfg.Ceilings.MaxObjects <= 0 {
		cfg.Ceilings.MaxObjects = 100000
	}
	if cfg.OrphanLimit <= 0 {
		cfg.OrphanLimit = 500
	}
	if cfg.OrphanTimeout <= 0 {
		cfg.OrphanTimeout = 2 * time.Minute
	}
	if cfg.OrphanSchedule == "" {
		cfg.OrphanSchedule = "*/15 * * * *"
	}
	m := &Module{cfg: cfg, svc: &Service{Ceilings: cfg.Ceilings, DownloadKey: cfg.DownloadKey, PendingTTL: cfg.PendingTTL}}
	if cfg.ClamAVAddr != "" {
		m.svc.Scanner = ClamAV{Addr: cfg.ClamAVAddr, Timeout: cfg.ScanTimeout}
	}
	return m
}

func (*Module) Name() string { return "storage" }
func (*Module) IsCore()      {}

// Service returns the store (For gives each module its namespace).
func (m *Module) Service() *Service { return m.svc }

// ModuleLimits is the namespace limits of a core component or plain module: the core ceilings.
func (m *Module) ModuleLimits() (Limits, bool) { return m.cfg.Ceilings, true }

// Provide captures the core pool and audit service (audit is provided earlier in the core order).
func (m *Module) Provide(d *module.Deps) error {
	m.svc.DB, m.svc.Audit = d.DB, d.Audit
	return nil
}

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action(AuditDelete, "Xoá file lưu trữ", "Delete stored file").WithFields("namespace", "key", "size"),
		module.Action(AuditSeal, "Niêm phong khoá lưu trữ", "Seal storage key").WithFields("namespace", "key"),
	}
}

// SetRegistry collects every module's OrphanCollectors.
func (m *Module) SetRegistry(r module.Registry) error {
	seen := map[string]bool{}
	var out []namedCollector
	for _, e := range r.Extensions {
		for _, c := range e.OrphanCollectors {
			if c.Name == "" || c.Collect == nil {
				return fmt.Errorf("storage: %s registers an orphan collector without name or Collect", e.Module)
			}
			if seen[c.Name] {
				return fmt.Errorf("storage: orphan collector %q registered twice", c.Name)
			}
			seen[c.Name] = true
			out = append(out, namedCollector{module: e.Module, c: c})
		}
	}
	m.mu.Lock()
	m.collectors = out
	m.mu.Unlock()
	return nil
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.Log = d.Log
	if m.svc.DB == nil {
		m.svc.DB = d.DB
	}
	if m.svc.Audit == nil {
		m.svc.Audit = d.Audit
	}
	switch m.cfg.Backend {
	case "", "db":
		if d.DB != nil {
			m.svc.Blobs = PGBlobStore{DB: d.DB}
		}
	case "s3":
		s3, err := NewS3Store(m.cfg.S3)
		if err != nil {
			return err
		}
		m.svc.Blobs = s3
	default:
		return fmt.Errorf("storage.backend %q: want db or s3", m.cfg.Backend)
	}
	if len(m.svc.DownloadKey) == 0 {
		return errors.New("storage: no download signing key")
	}
	return nil
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{Name: JobReconcile, Schedule: "*/5 * * * *", Handle: func(ctx context.Context, _ module.Job) error {
			_, err := m.svc.Reconcile(ctx, 500)
			return err
		}},
		{Name: JobOrphanGC, Schedule: m.cfg.OrphanSchedule, Handle: func(ctx context.Context, _ module.Job) error {
			m.RunOrphanCollectors(ctx)
			return nil
		}},
	}
}

// RunOrphanCollectors runs every registered collector once (skipping modules the gate says are not active), each
// with the configured deadline and limit, isolated from the others' errors and panics. It returns the number of
// orphans removed per collector.
func (m *Module) RunOrphanCollectors(ctx context.Context) map[string]int {
	m.mu.RLock()
	cs := append([]namedCollector(nil), m.collectors...)
	m.mu.RUnlock()
	out := map[string]int{}
	for _, nc := range cs {
		if m.Active != nil && !m.Active(nc.module) {
			continue
		}
		n, err := m.runCollector(ctx, nc)
		out[nc.c.Name] = n
		if err != nil {
			metrics.OrphanErrors.WithLabelValues(nc.c.Name).Inc()
			m.log().Warn("orphan collector failed", "collector", nc.c.Name, "err", err)
		}
	}
	return out
}

func (m *Module) log() *slog.Logger {
	if m.svc.Log != nil {
		return m.svc.Log
	}
	return slog.Default()
}

func (m *Module) runCollector(ctx context.Context, nc namedCollector) (n int, err error) {
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			m.log().Error("orphan collector panicked", "collector", nc.c.Name, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", v)
		}
		metrics.OrphanDuration.WithLabelValues(nc.c.Name).Observe(time.Since(start).Seconds())
		if n > 0 {
			metrics.OrphanCollected.WithLabelValues(nc.c.Name).Add(float64(n))
		}
	}()
	age := nc.c.MinAge
	if age <= 0 {
		age = time.Hour
	}
	cctx, cancel := context.WithTimeout(ctx, m.cfg.OrphanTimeout)
	defer cancel()
	n, err = nc.c.Collect(cctx, m.svc.now().Add(-age), m.cfg.OrphanLimit)
	n = min(max(n, 0), m.cfg.OrphanLimit)
	return n, err
}

func (m *Module) Routes(r module.Router) {
	// The token is the capability (HMAC-signed, short-lived, pinned to one object version): no session, so a
	// download works from <a href>, <img> or a new tab without CSRF or cookies.
	r.GET(FilesPath+"/{token}", m.handleDownload, module.Public(), module.Streaming(),
		module.Summary("Download a stored file through a presigned token"))
}

// inlineTypes are the content types a presigned URL may serve inline (never HTML, SVG or anything scriptable).
var inlineTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "application/pdf": true}

func (m *Module) handleDownload(w http.ResponseWriter, r *http.Request) {
	// COR-13: the URL is the credential; a PDF or image opened from it must not send it on as Referer (error answers
	// included, so it is set before the token is checked).
	w.Header().Set("Referrer-Policy", "no-referrer")
	tok, ok := m.svc.verify(chi.URLParam(r, "token"))
	if !ok {
		apierr.Write(w, r, apierr.NotFound())
		return
	}
	row, err := scanObj(m.svc.DB.QueryRow(r.Context(), `SELECT `+objCols+` FROM core.storage_objects WHERE id = $1 AND state = 'committed'`, tok.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		apierr.Write(w, r, apierr.NotFound())
		return
	}
	if err != nil {
		apierr.Write(w, r, apierr.Internal(err))
		return
	}
	if m.Active != nil && !m.Active(row.Namespace) { // plugin disabled, tripped or not approved: its files go with it
		apierr.Write(w, r, apierr.NotFound())
		return
	}
	rc, err := m.svc.open(r.Context(), row)
	if err != nil {
		if errors.Is(err, module.ErrNotFound) {
			apierr.Write(w, r, apierr.NotFound())
			return
		}
		apierr.Write(w, r, apierr.Internal(err))
		return
	}
	defer func() { _ = rc.Close() }()
	metrics.StorageOps.WithLabelValues(row.Namespace, "download", "ok").Inc()
	ct := row.ContentType
	if mt, _, perr := mime.ParseMediaType(ct); perr != nil || strings.ContainsAny(ct, "\r\n") {
		ct = "application/octet-stream"
	} else if !inlineTypes[mt] && !strings.HasPrefix(mt, "text/plain") && mt != "application/octet-stream" {
		ct = mt // drop parameters of anything else
	}
	disp := "attachment"
	if tok.Inline && inlineTypes[strings.SplitN(ct, ";", 2)[0]] {
		disp = "inline"
	}
	name := row.Filename
	if name == "" {
		name = lastSegment(row.Key)
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Length", strconv.FormatInt(row.Size, 10))
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	h.Set("ETag", `"`+row.SHA256+`"`)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, rc)
}

func lastSegment(key string) string {
	if i := strings.LastIndex(key, "/"); i >= 0 {
		return key[i+1:]
	}
	return key
}
