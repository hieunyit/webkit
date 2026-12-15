// Package system implements /meta, /client-errors (with PII/secret redaction), /api/docs,
// and root probes /healthz, /readyz, /metrics.
package system

import (
	"context"
	"fmt"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"log/slog"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/api/coreapi"
	"github.com/hieunyit/webkit/go/internal/core/settings"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type BuildInfo struct {
	AppName       string
	BrandLogo     string
	BrandPrimary  string
	Version       string
	Commit        string
	BuildTime     string
	DeployEnv     string
	Locales       []string
	DefaultLocale string
	Features      map[string]bool
}

// MetaResponse is the spec Meta (api/core.openapi.yaml), generated model.
type MetaResponse = coreapi.Meta

var (
	reBearer = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`)
	reEmail  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reSecret = regexp.MustCompile(`(?i)((?:password|secret|token|api_key|authorization)\s*[:=]\s*)[^\s,&"']+`)
)

// RedactClientError removes bearer tokens, secrets, and email addresses before server logging (spec 8.10).
func RedactClientError(s string) string {
	s = reBearer.ReplaceAllString(s, "${1}[REDACTED]")
	s = reSecret.ReplaceAllString(s, "${1}[REDACTED]")
	s = reEmail.ReplaceAllString(s, "[REDACTED_EMAIL]")
	return s
}

type Module struct {
	module.Base
	DB    *pgxpool.Pool
	Log   *slog.Logger
	Build BuildInfo

	startedAt    time.Time
	clientErrors atomic.Int64
	mu           sync.RWMutex
	modules      []coreapi.MetaModule
	importKinds  []coreapi.MetaKind
	exportKinds  []coreapi.MetaKind
	importMods   []string // module of importKinds[i] (plugin gate)
	exportMods   []string
	settings     module.Settings
	authz        module.Authz
	openapi      []byte // merged core+module OpenAPI (JSON), built by SetRegistry; see docs.go

	// Plugins: GET /meta lists enabled_plugins and hides the import/export kinds of plugins not enabled (P1).
	Plugins interface {
		plugingate.Gate
		EnabledIDs() []string
	}
}

// SetPluginGate implements plugingate.Aware.
func (m *Module) SetPluginGate(g plugingate.Gate) {
	if p, ok := g.(interface {
		plugingate.Gate
		EnabledIDs() []string
	}); ok {
		m.Plugins = p
	}
}

func New(info ...BuildInfo) *Module {
	b := BuildInfo{
		AppName:       "webkit",
		Version:       "1.0.0",
		Commit:        "dev",
		BuildTime:     "",
		DeployEnv:     "development",
		Locales:       []string{"vi", "en"},
		DefaultLocale: "vi",
		Features:      map[string]bool{"inbox": true, "csv_import": true, "saved_filters": true},
	}
	if len(info) > 0 {
		in := info[0]
		if in.AppName != "" {
			b.AppName = in.AppName
		}
		if in.BrandLogo != "" {
			b.BrandLogo = in.BrandLogo
		}
		if in.BrandPrimary != "" {
			b.BrandPrimary = in.BrandPrimary
		}
		if in.Version != "" {
			b.Version = in.Version
		}
		if in.Commit != "" {
			b.Commit = in.Commit
		}
		if in.BuildTime != "" {
			b.BuildTime = in.BuildTime
		}
		if in.DeployEnv != "" {
			b.DeployEnv = in.DeployEnv
		}
		if len(in.Locales) > 0 {
			b.Locales = in.Locales
		}
		if in.DefaultLocale != "" {
			b.DefaultLocale = in.DefaultLocale
		}
		if in.Features != nil {
			b.Features = in.Features
		}
	}
	return &Module{Build: b, startedAt: time.Now().UTC()}
}

func Component() module.Module { return New() }

func (m *Module) Name() string { return "system" }
func (m *Module) IsCore()      {}

func (m *Module) SetRegistry(r module.Registry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.modules = make([]coreapi.MetaModule, 0, len(r.Modules))
	for _, mod := range r.Modules {
		v := m.Build.Version // modules ship with the framework unless they declare their own version
		if vm, ok := mod.(interface{ Version() string }); ok && vm.Version() != "" {
			v = vm.Version()
		} else if p, ok := mod.(module.Plugin); ok { // plugins report their manifest version
			if man, err := module.ParseManifest(p.Manifest()); err == nil {
				v = man.Version
			}
		}
		m.modules = append(m.modules, coreapi.MetaModule{Name: mod.Name(), Version: v})
	}
	spec, err := MergeModuleSpecs(r.Modules)
	if err != nil {
		return err // X5: conflicting module OpenAPI fails startup
	}
	m.openapi = spec
	m.importKinds, m.exportKinds, m.importMods, m.exportMods = nil, nil, nil, nil
	for _, ext := range r.Extensions {
		for _, ik := range ext.ImportKinds {
			m.importKinds = append(m.importKinds, metaKind(ik.Code(), ik.Permission(), ik))
			m.importMods = append(m.importMods, ext.Module)
		}
		for _, ek := range ext.ExportKinds {
			m.exportKinds = append(m.exportKinds, metaKind(ek.Code(), ek.Permission(), ek))
			m.exportMods = append(m.exportMods, ext.Module)
		}
	}
	return nil
}

// metaKind builds a Meta kind entry; the label comes from an optional Label() module.I18n, else the code.
func metaKind(code, perm string, k any) coreapi.MetaKind {
	label := coreapi.I18n{Vi: code, En: code}
	if lk, ok := k.(interface{ Label() module.I18n }); ok {
		label = toI18n(lk.Label(), code)
	}
	return coreapi.MetaKind{Kind: code, Label: label, Permission: perm}
}

func toI18n(m map[string]string, fallback string) coreapi.I18n {
	out := coreapi.I18n{Vi: m["vi"], En: m["en"]}
	if out.Vi == "" {
		out.Vi = firstNonEmpty(m["en"], fallback)
	}
	if out.En == "" {
		out.En = firstNonEmpty(m["vi"], fallback)
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.DB = d.DB
	m.Log = d.Log
	m.settings, m.authz = d.Settings, d.Authz
	// GET /meta features come from webkit.yaml (spec 8.1) so the UI can hide what the server switched off.
	if root := config.RootOf(d.Config); root.Loaded() {
		f := map[string]bool{}
		for k, v := range root.Features {
			f[k] = v
		}
		f["privacy_notice"] = root.Privacy.Notice
		m.Build.Features = f
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	p := module.Public() // actor checked in handlers
	r.GET("/meta", m.handleMeta, p)
	r.POST("/client-errors", m.handleClientError, p)
}

func (m *Module) handleMeta(w http.ResponseWriter, r *http.Request) {
	if _, ok := module.ActorFrom(r.Context()); !ok {
		httpx.Fail(w, r, apierr.Unauthenticated())
		return
	}
	m.mu.RLock()
	mods := append([]coreapi.MetaModule{}, m.modules...)
	iks := m.activeKinds(m.importKinds, m.importMods)
	eks := m.activeKinds(m.exportKinds, m.exportMods)
	m.mu.RUnlock()
	enabled := []string{}
	if m.Plugins != nil {
		enabled = m.Plugins.EnabledIDs()
	}
	locales := make([]coreapi.MetaLocales, 0, len(m.Build.Locales))
	for _, l := range m.Build.Locales {
		locales = append(locales, coreapi.MetaLocales(l))
	}
	features := m.Build.Features
	if features == nil {
		features = map[string]bool{}
	}
	built := m.startedAt
	if t, err := time.Parse(time.RFC3339, m.Build.BuildTime); err == nil {
		built = t.UTC()
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, MetaResponse{
		Version:        m.Build.Version,
		Commit:         m.Build.Commit,
		BuiltAt:        built,
		DeployEnv:      m.Build.DeployEnv,
		Brand:          m.brand(r.Context()),
		Locales:        locales,
		Features:       features,
		Modules:        mods,
		ImportKinds:    iks,
		ExportKinds:    eks,
		EnabledPlugins: enabled,
		Banners:        m.banners(r.Context()),
	})
}

func (m *Module) brand(ctx context.Context) *coreapi.Brand {
	var sb struct {
		Name    string `json:"name"`
		Logo    string `json:"logo"`
		Primary string `json:"primary"`
	}
	if m.settings != nil && m.settings.GetInto(ctx, "core.brand", &sb) == nil {
		name := strings.TrimSpace(sb.Name)
		logo := strings.TrimSpace(sb.Logo)
		primary := strings.TrimSpace(sb.Primary)
		return &coreapi.Brand{Name: &name, Logo: &logo, Primary: &primary}
	}
	name := strings.TrimSpace(m.Build.AppName)
	logo := strings.TrimSpace(m.Build.BrandLogo)
	primary := strings.TrimSpace(m.Build.BrandPrimary)
	if name == "" && logo == "" && primary == "" {
		return nil
	}
	b := &coreapi.Brand{}
	if name != "" {
		b.Name = &name
	}
	if logo != "" {
		b.Logo = &logo
	}
	if primary != "" {
		b.Primary = &primary
	}
	return b
}

// activeKinds drops the kinds of plugins that are not enabled (caller holds m.mu).
func (m *Module) activeKinds(kinds []coreapi.MetaKind, mods []string) []coreapi.MetaKind {
	out := make([]coreapi.MetaKind, 0, len(kinds))
	for i, k := range kinds {
		if i < len(mods) && m.Plugins != nil && !m.Plugins.Active(mods[i]) {
			continue
		}
		out = append(out, k)
	}
	return out
}

// banners derives the global banners (spec 5, 8.4) from the core.maintenance and core.banner settings and, for callers
// holding system:manage only, the relaxed security defaults. nil when there is nothing to show.
func (m *Module) banners(ctx context.Context) *coreapi.MetaBanners {
	if m.settings == nil {
		return nil
	}
	var b coreapi.MetaBanners
	var mt struct {
		Enabled bool              `json:"enabled"`
		Message map[string]string `json:"message"`
	}
	if err := m.settings.GetInto(ctx, "core.maintenance", &mt); err == nil && mt.Enabled {
		t := true
		b.IsMaintenance = &t
		if msg := toI18n(mt.Message, ""); msg.Vi != "" {
			b.MaintenanceMessage = &msg
		}
	}
	var nt struct {
		Enabled bool              `json:"enabled"`
		Level   string            `json:"level"`
		Message map[string]string `json:"message"`
	}
	if err := m.settings.GetInto(ctx, "core.banner", &nt); err == nil && nt.Enabled {
		if msg := toI18n(nt.Message, ""); msg.Vi != "" {
			b.Notice = &struct {
				Level   coreapi.MetaBannersNoticeLevel `json:"level"`
				Message coreapi.I18n                   `json:"message"`
			}{Level: coreapi.MetaBannersNoticeLevel(firstNonEmpty(nt.Level, "info")), Message: msg}
		}
	}
	if m.authz != nil && m.authz.Check(ctx, "system:manage", nil) == nil {
		if sw, ok := m.settings.(interface {
			SecurityWarnings(context.Context) []settings.SecurityWarning
		}); ok {
			if ws := sw.SecurityWarnings(ctx); len(ws) > 0 {
				t := true
				b.IsRelaxedSecurity = &t
				msg := toI18n(ws[0].Message, "")
				b.RelaxedSecurityMessage = &msg
			}
		}
	}
	if b.IsMaintenance == nil && b.Notice == nil && b.IsRelaxedSecurity == nil {
		return nil
	}
	return &b
}

func (m *Module) handleClientError(w http.ResponseWriter, r *http.Request) {
	metrics.ClientErrors.Inc()
	a, ok := module.ActorFrom(r.Context())
	if !ok {
		httpx.Fail(w, r, apierr.Unauthenticated())
		return
	}
	var body struct {
		Message    string `json:"message"`
		Stack      string `json:"stack"`
		URLPath    string `json:"url_path"`
		AppVersion string `json:"app_version"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	body.Message = strings.TrimSpace(body.Message)
	if body.Message == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/message", "required", "message is required")))
		return
	}
	msg := RedactClientError(truncate(body.Message, 2000))
	stack := RedactClientError(truncate(body.Stack, 8000))
	m.clientErrors.Add(1)
	if m.Log != nil {
		m.Log.Error("client_error",
			"user_id", a.ID.String(),
			"url_path", truncate(body.URLPath, 500),
			"app_version", truncate(body.AppVersion, 64),
			"message", msg,
			"stack", stack,
			"request_id", apierr.RequestID(r.Context()),
		)
	}
	httpx.NoContent(w)
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit]
}

// Healthz returns the /healthz liveness handler (mounted outside /api/v1 via app.Mount).
func (m *Module) Healthz() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// Readyz returns the /readyz readiness handler checking DB connectivity and core migrations.
func (m *Module) Readyz() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.DB == nil {
			httpx.Fail(w, r, apierr.New("unavailable").WithDetail("db not connected"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := m.DB.Ping(ctx); err != nil {
			httpx.Fail(w, r, apierr.New("unavailable").WithDetail("db ping failed"))
			return
		}
		ver, err := migrationVersion(ctx, m.DB)
		if err != nil || ver == 0 {
			httpx.Fail(w, r, apierr.New("unavailable").WithDetail("migrations not applied"))
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"status": "ready", "migration_version": ver})
	})
}

// Metrics returns a Prometheus text exposition handler for /metrics (mounted outside /api/v1).
func (m *Module) Metrics() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		uptime := time.Since(m.startedAt).Seconds()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "# HELP webkit_up Application up indicator.\n# TYPE webkit_up gauge\nwebkit_up 1\n")
		_, _ = fmt.Fprintf(w, "# HELP webkit_uptime_seconds Application uptime in seconds.\n# TYPE webkit_uptime_seconds gauge\nwebkit_uptime_seconds %.3f\n", uptime)
		_, _ = fmt.Fprintf(w, "# HELP webkit_client_errors_total Client errors reported.\n# TYPE webkit_client_errors_total counter\nwebkit_client_errors_total %d\n", m.clientErrors.Load())
		_, _ = fmt.Fprintf(w, "# HELP go_goroutines Number of goroutines.\n# TYPE go_goroutines gauge\ngo_goroutines %d\n", runtime.NumGoroutine())
		_, _ = fmt.Fprintf(w, "# HELP go_memstats_alloc_bytes Allocated heap bytes.\n# TYPE go_memstats_alloc_bytes gauge\ngo_memstats_alloc_bytes %d\n", ms.Alloc)
	})
}
