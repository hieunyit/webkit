package webkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/internal/core/iam"
	"github.com/hieunyit/webkit/go/internal/core/jobs"
	mcpcore "github.com/hieunyit/webkit/go/internal/core/mcp"
	"github.com/hieunyit/webkit/go/internal/core/me"
	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/core/reporting"
	"github.com/hieunyit/webkit/go/internal/core/reports"
	"github.com/hieunyit/webkit/go/internal/core/search"
	"github.com/hieunyit/webkit/go/internal/core/settings"
	"github.com/hieunyit/webkit/go/internal/core/sso"
	"github.com/hieunyit/webkit/go/internal/core/storage"
	"github.com/hieunyit/webkit/go/internal/core/system"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/internal/platform/mail"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Build metadata, set by the linker: -X github.com/hieunyit/webkit/go/webkit.Version=... (see deploy/Dockerfile).
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)

// MustLoadConfig loads $WEBKIT_CONFIG (default ./webkit.yaml) with WEBKIT_* env overrides and exits on error.
func MustLoadConfig() *config.Config {
	return config.MustLoad()
}

// core holds the default core components that Run wires (spec 2: the project's main.go does not repeat this).
type core struct {
	auth     *auth.Module
	iam      *iam.Module
	rbac     *rbac.Module
	jobs     *jobs.Module
	settings *settings.Module
	privacy  *privacy.Module
	dataio   *dataio.Module
	notify   *notify.Module
	system   *system.Module
	plugins  *plugins.Component
	storage  *storage.Module // R3: Deps.Storage of every module
	mcp      *mcpcore.Module
}

// installCore registers the 13 core components (UseCore order = Provide/SetRegistry/Init order) in front of
// the project's modules, unless the caller already registered core components itself (tests).
func (a *App) installCore() {
	if a.core != nil {
		return
	}
	for _, c := range a.comps {
		if c.core {
			return
		}
	}
	cfg := a.cfg
	c := &core{
		auth: auth.Component(cfg), iam: iam.Component(), rbac: rbac.Component(), jobs: jobs.New(),
		settings: settings.New(), privacy: privacy.New(), dataio: dataio.New(), mcp: mcpcore.New(cfg),
		system: system.New(system.BuildInfo{
			AppName: cfg.App.Name, BrandLogo: cfg.Brand.Logo, BrandPrimary: cfg.Brand.Primary,
			Version: Version, Commit: Commit, BuildTime: BuildTime,
			DeployEnv: cfg.App.DeployEnv, Locales: cfg.Locales, DefaultLocale: cfg.DefaultLocale, Features: cfg.Features,
		}),
	}
	c.mcp.SetPrivacyGate(c.privacy.Service().RequireNoticeMiddleware())
	searchComp := search.New()
	c.mcp.SetSearch(searchComp.Service().Search)     // webkit_search takes the GET /search path (scoped providers, plugin gate)
	c.mcp.SetTokenScope(c.rbac.Service().TokenScope) // scope-locked tokens connect and search at their own scope
	ssoCfg := sso.LoadConfig(cfg)
	c.iam.SetFeatureChecker(cfg.Feature).SetBreakGlassUsers(cfg.SSO.BreakGlassUsers)
	c.rbac.SetFeatureChecker(cfg.Feature)
	c.auth.SSOMode = func() string {
		if !ssoCfg.Enabled() {
			return "off"
		}
		return ssoCfg.Mode
	}
	c.settings.Service().RuntimeWarnings = a.relaxedWarnings
	c.storage = storage.New(storageConfig(cfg))
	// A plugin's orphan collector runs, and its presigned downloads are served, only while the plugin is enabled. A
	// plugin no longer compiled in (state missing) keeps its objects but does not serve them.
	c.storage.Active = func(mod string) bool {
		return a.plugins == nil || a.plugins.Active(mod) && a.plugins.State(mod) != plugingate.Missing
	}
	c.plugins = plugins.NewComponent(a.pm(), c.settings.Service())
	a.Mount("/mcp", c.mcp.Handler())
	if a.hasPlugins() {
		a.pluginDeps = a.newPluginIso() // P2: isolated login role + pool per plugin (plugin-contract §8)
	}
	c.notify = notify.New()
	c.notify.Service().Opener = openEmail
	if cfg.SMTP.URL != "" { // WEBKIT_SMTP_URL is the default transport; the core.smtp setting overrides it when host is set
		sc, err := notify.SMTPFromURL(cfg.SMTP.URL, cfg.SMTP.From)
		if err != nil {
			a.log.Error("WEBKIT_SMTP_URL invalid; email delivery will fail until fixed", "error", err.Error())
		} else {
			c.notify.Service().DefaultSMTP = &sc
		}
	}
	c.auth.Mailer = &queuedMailer{app: a, baseURL: cfg.App.BaseURL, render: mail.DefaultRenderer(cfg.App.Name)}
	c.auth.Hooks = func(s *auth.Service) {
		a.usePrincipalCache(s)
		c.iam.SetAuthService(s)
		s.IsAdmin = c.rbac.Service().IsAdminUser
		c.settings.Service().ElevatedCheck = s.IsElevated
		c.privacy.Service().ElevatedCheck = s.IsElevated
		c.plugins.ElevatedCheck = s.IsElevated
	}
	a.core = c
	a.wirePluginObligations() // P2: plugin anonymizers run on the plugin pool
	mods := []module.Module{
		c.settings, c.jobs, audit.Component(), c.notify, c.mcp,
		c.rbac, c.auth, sso.Component(ssoCfg, c.auth), me.Component(c.auth), c.iam,
		c.dataio, c.storage, searchComp, reporting.Component(), reports.Component(), c.privacy, c.system, c.plugins, coreExports{pool: a.Pool},
	}
	pre := make([]component, 0, len(mods)+len(a.comps))
	for _, m := range mods {
		pre = append(pre, component{mod: m, core: true})
	}
	a.comps = append(pre, a.comps...)
}

// queuedMailer adapts auth.Mailer onto the notify.send_email job (SMTP config from settings core.smtp, SEC-26 link check).
type queuedMailer struct {
	app     *App
	baseURL string
	render  mail.Renderer
}

func (m *queuedMailer) Send(ctx context.Context, to, template string, data map[string]any) error {
	jq := m.app.Deps().Jobs
	if jq == nil {
		return errors.New("jobs not configured")
	}
	if err := mail.ValidateLinks(m.baseURL, data); err != nil {
		return err
	}
	key := strings.TrimPrefix(template, "auth.")
	switch {
	case strings.HasPrefix(key, "email_change"):
		key = "email_change"
	case key == "mfa_reset":
		key = "password_reset"
	}
	subj, body, err := m.render(key, data)
	if err != nil {
		return err
	}
	// SECREV-H2: the link/token lives only in the sealed blob (AES-GCM under a keyring key outside the DB).
	// The payload keeps routing metadata only.
	sealed, err := sealEmail(notify.SealedContent{Subject: subj, BodyText: body, Data: data})
	if err != nil {
		return err
	}
	return jq.Enqueue(ctx, nil, module.EnqueueRequest{Name: notify.JobSendEmail,
		Payload: notify.EmailMessage{To: to, Template: template, Sealed: sealed}})
}

const sealPurposeEmail = "job.send_email"

// jobSealLabel labels the HKDF sub-key used when WEBKIT_KEYS_JOB_SEAL is not set.
const jobSealLabel = "job-seal"

// emailKeyring loads the keyring that protects queued email content (SECREV H2 + G7c): WEBKIT_KEYS_JOB_SEAL when set;
// otherwise a labelled HKDF sub-key of WEBKIT_KEYS_TOTP (required by auth anyway), so a deployment upgrading without a
// new Secret key still never encrypts job payloads with the TOTP key itself. The other WEBKIT_KEYS_* are independent
// env keyrings; HKDF (not a second raw reuse) keeps this one self-contained when the operator has not minted one.
func emailKeyring() (*keys.Keyring, error) {
	if v := strings.TrimSpace(os.Getenv("WEBKIT_KEYS_JOB_SEAL")); v != "" {
		return keys.Parse(v)
	}
	root, err := keys.Parse(os.Getenv("WEBKIT_KEYS_TOTP"))
	if err != nil {
		return nil, err
	}
	return root.Derive(jobSealLabel)
}

func sealEmail(c notify.SealedContent) (string, error) {
	kr, err := emailKeyring()
	if err != nil {
		return "", fmt.Errorf("sealing email payload: %w", err)
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return kr.Seal(sealPurposeEmail, b)
}

// openEmail opens a sealed payload with the job-seal key, falling back (open only, never seal) to the pre-G7c scheme
// that sealed directly under WEBKIT_KEYS_TOTP, so emails queued before the upgrade are still delivered.
func openEmail(sealed string) ([]byte, error) {
	kr, err := emailKeyring()
	if err != nil {
		return nil, err
	}
	plain, err := kr.Open(sealPurposeEmail, sealed)
	if err == nil {
		return plain, nil
	}
	if legacy, lerr := keys.Parse(os.Getenv("WEBKIT_KEYS_TOTP")); lerr == nil {
		if p, e := legacy.Open(sealPurposeEmail, sealed); e == nil {
			return p, nil
		}
	}
	return nil, err
}

// closePrivacy also covers CLI commands and Build failures that never reach Serve.
func (a *App) closePrivacy() {
	ctx, cancel := context.WithTimeout(context.Background(), poolCloseTimeout)
	defer cancel()
	for _, c := range a.comps {
		if m, ok := c.mod.(*privacy.Module); ok {
			if err := m.Close(ctx); err != nil {
				a.log.Warn("privacy pool close failed", "err", err)
			}
		}
	}
}
