// Package privacy implements PRIV-01..06: versioned privacy notices + acknowledgement,
// personal data export (/me/personal-data), irreversible user & audit_pii anonymization,
// and staging copy anonymizer.
package privacy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/privacy/store"
	"github.com/hieunyit/webkit/go/internal/core/settings"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
)

const JobAnonymizeAuditPII = "privacy.anonymize_audit_pii"

// JobAnonymizePlugin runs a plugin's AnonymizeProvider on the plugin's own pool (P2): a plugin's rows belong to its
// own login role, so they cannot be scrubbed in the core transaction. The anonymize request enqueues this job in its
// transaction (outbox); the job retries until the plugin's pool is reachable, whatever the plugin state (disabled,
// tripped, failed): a data obligation is never gated. Providers must be idempotent.
const JobAnonymizePlugin = "privacy.anonymize_plugin"

func init() {
}

// TruncateIP masks IPv4 addresses to /24 and IPv6 addresses to /48 (PRIV-04).
func TruncateIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if pfx, err := netip.ParsePrefix(raw); err == nil {
		raw = pfx.Addr().String()
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if addr.Is4() {
		p, _ := addr.Prefix(24)
		return p.Masked().String()
	}
	p, _ := addr.Prefix(48)
	return p.Masked().String()
}

type Notice struct {
	Version        int        `json:"version"`
	Content        string     `json:"content"`
	PublishedAt    time.Time  `json:"published_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
}

type UserSummary struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	Status       string     `json:"status"`
	Locale       string     `json:"locale"`
	Version      int64      `json:"version"`
	AnonymizedAt *time.Time `json:"anonymized_at,omitempty"`
	// spec User fields
	IsMFAEnrolled bool      `json:"is_mfa_enrolled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type AnonymizeCopyStats struct {
	UsersAnonymized    int64 `json:"users_anonymized"`
	AuditPIIAnonymized int64 `json:"audit_pii_anonymized"`
	SessionsCleared    int64 `json:"sessions_cleared"`
}

type Service struct {
	DB            *pgxpool.Pool
	PrivacyDB     *pgxpool.Pool // optional separate connection using role webkit_privacy (AUD-05, PRIV-04)
	Tx            module.TxRunner
	Audit         module.Audit
	Jobs          module.Jobs
	Settings      module.Settings
	Clock         module.Clock
	NoticeEnabled bool
	ElevatedCheck func(ctx context.Context) bool

	noticeVer, noticeExp atomic.Int64 // cached latest notice version and its expiry (unix nanos)
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) piiDB() *pgxpool.Pool {
	if s.PrivacyDB != nil {
		return s.PrivacyDB
	}
	return s.DB
}

func (s *Service) isElevated(ctx context.Context) bool {
	if s.ElevatedCheck != nil {
		return s.ElevatedCheck(ctx)
	}
	a, ok := module.ActorFrom(ctx)
	if !ok || a.SessionID == uuid.Nil || s.DB == nil {
		return false
	}
	return settings.ElevatedSession(ctx, s.DB, a.ID, s.now())
}

// AnonymizeAuditPII scrubs core.audit_pii for userID (IP -> /24 or /48, clears UA/name/email) without touching core.audit_events (PRIV-04).
func (s *Service) AnonymizeAuditPII(ctx context.Context, userID uuid.UUID) (int64, error) {
	q := store.New(s.piiDB())
	list, err := q.ListUnanonymizedAuditPII(ctx, userID)
	if err != nil {
		return 0, err
	}
	now := s.now()
	var updated int64
	for _, t := range list {
		n, err := q.AnonymizeAuditPIIRow(ctx, store.AnonymizeAuditPIIRowParams{
			AuditEventID: t.AuditEventID, OccurredAt: t.OccurredAt, Ip: TruncateIP(t.Ip), Now: now,
		})
		if err != nil {
			return updated, err
		}
		updated += n
	}
	_ = store.New(s.DB).CompleteAnonymizationRequests(ctx, store.CompleteAnonymizationRequestsParams{UserID: userID, Now: now})
	return updated, nil
}

// AnonymizeCopy anonymizes a non-production database copy for staging migration testing (PRIV-06).
func AnonymizeCopy(ctx context.Context, pool *pgxpool.Pool) (*AnonymizeCopyStats, error) {
	stats := &AnonymizeCopyStats{}
	now := time.Now().UTC()
	q := store.New(pool)

	n, err := q.AnonymizeAllUsers(ctx, now)
	if err != nil {
		return stats, err
	}
	stats.UsersAnonymized = n

	// Best effort from here on: a failing step must not abort the remaining scrubbing.
	if list, err := q.ListAllUnanonymizedAuditPII(ctx); err == nil {
		for _, it := range list {
			n, err := q.ScrubAuditPIIRow(ctx, store.ScrubAuditPIIRowParams{
				AuditEventID: it.AuditEventID, OccurredAt: it.OccurredAt, Ip: TruncateIP(it.Ip), Now: now,
			})
			if err == nil {
				stats.AuditPIIAnonymized += n
			}
		}
	}
	if n, err := q.DeleteAllSessions(ctx); err == nil {
		stats.SessionsCleared = n
	}
	_ = q.ClearAllLoginEventPII(ctx)
	_ = q.DestroyAllPrivacyKeys(ctx, now)
	return stats, nil
}

// ResetNoticeCache drops the cached latest notice version (called after publishing; tests).
func (s *Service) ResetNoticeCache() { s.noticeExp.Store(0) }

// latestNotice returns the newest notice version, cached for 10 s so the gate costs no query per request while no
// notice exists (SQL budget per request, spec 9.2); a newly published notice is enforced within that window.
func (s *Service) latestNotice(ctx context.Context, q *store.Queries) (int32, error) {
	now := time.Now().UnixNano()
	if exp := s.noticeExp.Load(); now < exp {
		return int32(s.noticeVer.Load()), nil
	}
	v, err := q.GetLatestNoticeVersion(ctx)
	if err != nil {
		return 0, err
	}
	s.noticeVer.Store(int64(v))
	s.noticeExp.Store(now + int64(10*time.Second))
	return v, nil
}

// RequireNoticeMiddleware blocks authenticated users who have not acknowledged the latest privacy notice (PRIV-01).
func (s *Service) RequireNoticeMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !s.NoticeEnabled || s.DB == nil {
				next.ServeHTTP(w, r)
				return
			}
			a, ok := module.ActorFrom(r.Context())
			if !ok || a.SubjectType != "user" {
				next.ServeHTTP(w, r)
				return
			}
			// Allow privacy-notice and auth endpoints through.
			p := r.URL.Path
			if strings.HasSuffix(p, "/privacy-notice") || strings.Contains(p, "/privacy-notice:acknowledge") || strings.Contains(p, "/auth/") {
				next.ServeHTTP(w, r)
				return
			}
			q := store.New(s.DB)
			latest, err := s.latestNotice(r.Context(), q)
			if err != nil || latest == 0 {
				next.ServeHTTP(w, r)
				return
			}
			ack, _ := q.HasAcknowledged(r.Context(), store.HasAcknowledgedParams{UserID: a.ID, NoticeVersion: latest})
			if !ack {
				httpx.Fail(w, r, apierr.New("privacy_notice_required").With("notice_version", latest))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Module is the core privacy component.
type Module struct {
	module.Base
	svc *Service

	personal  []namedPersonal  // module.PersonalDataProvider of every module (L1)
	anonymize []namedAnonymize // module.AnonymizeProvider of every module (L1)

	// pluginTx returns the TxRunner of a plugin's own pool (nil while it has none) and whether module is a plugin.
	pluginTx func(module string) (module.TxRunner, bool)
}

// SetPluginTx installs the plugin pool lookup (P2, pluginiso): the anonymizers of plugins then run as
// JobAnonymizePlugin jobs on the plugin pool instead of inside the core transaction.
func (m *Module) SetPluginTx(f func(module string) (module.TxRunner, bool)) { m.pluginTx = f }

func (m *Module) isPlugin(mod string) bool {
	if m.pluginTx == nil {
		return false
	}
	_, ok := m.pluginTx(mod)
	return ok
}

// ModulePersonalData runs every module's PersonalDataProvider for userID (bundle.modules of the DSAR export). Plugin
// providers run whatever the plugin state: their own Deps (plugin pool) stay open while gated (P2).
func (m *Module) ModulePersonalData(ctx context.Context, userID uuid.UUID) map[string]map[string]any {
	return m.modulePersonalData(ctx, userID)
}

// anonymizePlugin is the JobAnonymizePlugin handler.
func (m *Module) anonymizePlugin(ctx context.Context, j module.Job) error {
	var p struct {
		UserID uuid.UUID `json:"user_id"`
		Module string    `json:"module"`
		Kind   string    `json:"kind"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	if m.pluginTx == nil {
		return errors.New("privacy: plugin anonymize without a plugin pool lookup")
	}
	tr, _ := m.pluginTx(p.Module)
	if tr == nil {
		return fmt.Errorf("privacy: plugin %s has no database pool yet (retried)", p.Module)
	}
	for _, na := range m.anonymize {
		if na.module == p.Module && na.p.Kind() == p.Kind {
			return tr.WithTx(ctx, func(tx pgx.Tx) error { return na.p.AnonymizeUser(ctx, tx, p.UserID) })
		}
	}
	return nil // provider no longer in this build (plugin removed): nothing left to scrub here
}

type namedPersonal struct {
	module string
	p      module.PersonalDataProvider
}

type namedAnonymize struct {
	module string
	p      module.AnonymizeProvider
}

// SetRegistry collects the modules' PersonalData / Anonymize extensions (module.RegistryAware).
func (m *Module) SetRegistry(reg module.Registry) error {
	m.personal, m.anonymize = nil, nil
	for _, ne := range reg.Extensions {
		for _, p := range ne.PersonalData {
			m.personal = append(m.personal, namedPersonal{ne.Module, p})
		}
		for _, p := range ne.Anonymize {
			m.anonymize = append(m.anonymize, namedAnonymize{ne.Module, p})
		}
	}
	return nil
}

// modulePersonalData runs every PersonalDataProvider for userID: bundle.modules.<module>.<kind>. A failing provider
// is reported as {"error": "unavailable"} under its key (the export stays best effort like the core sections).
func (m *Module) modulePersonalData(ctx context.Context, userID uuid.UUID) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, np := range m.personal {
		sec := out[np.module]
		if sec == nil {
			sec = map[string]any{}
			out[np.module] = sec
		}
		v, err := np.p.ExportPersonalData(ctx, userID)
		if err != nil {
			slog.WarnContext(ctx, "personal data provider failed", "module", np.module, "kind", np.p.Kind(), "err", err)
			v = map[string]any{"error": "unavailable"}
		}
		sec[np.p.Kind()] = v
	}
	return out
}

func New() *Module {
	return &Module{svc: &Service{NoticeEnabled: true}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "privacy" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		{Code: "privacy.notice.publish", Label: module.I18n{"vi": "Phát hành thông báo dữ liệu cá nhân", "en": "Publish privacy notice"}},
		{Code: "privacy.notice.acknowledge", Label: module.I18n{"vi": "Xác nhận thông báo dữ liệu cá nhân", "en": "Acknowledge privacy notice"}},
		{Code: "privacy.personal_data.export", Label: module.I18n{"vi": "Xuất dữ liệu cá nhân", "en": "Export personal data"}},
		{Code: "privacy.anonymize", Label: module.I18n{"vi": "Ẩn danh hoá người dùng", "en": "Anonymize user"}},
	}
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{Name: JobAnonymizePlugin, Handle: m.anonymizePlugin, Obligation: true},
		{
			Name: JobAnonymizeAuditPII,
			Handle: func(ctx context.Context, j module.Job) error {
				var p struct {
					UserID uuid.UUID `json:"user_id"`
				}
				if err := json.Unmarshal(j.Payload, &p); err != nil {
					return err
				}
				_, err := m.svc.AnonymizeAuditPII(ctx, p.UserID)
				return err
			},
		},
	}
}

func (m *Module) Init(ctx context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Audit = d.Audit
	m.svc.Jobs = d.Jobs
	m.svc.Settings = d.Settings
	m.svc.Clock = d.Clock
	// PRIV-04: audit_pii scrubbing runs as role webkit_privacy (UPDATE on audit_pii only) through its own login.
	if u := os.Getenv("WEBKIT_DB_PRIVACY_URL"); u != "" {
		pool, err := pgxpool.New(ctx, u)
		if err != nil {
			return fmt.Errorf("privacy: WEBKIT_DB_PRIVACY_URL: %w", err)
		}
		m.svc.PrivacyDB = pool
	}
	if root := config.RootOf(d.Config); root != nil {
		m.svc.NoticeEnabled = root.Privacy.Notice || !root.Loaded() // privacy.notice (PRIV-01)
	} else if d.Config != nil {
		m.svc.NoticeEnabled = d.Config.Bool("notice", true)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	p := module.Public() // actor checked in handlers
	r.GET("/privacy-notice", m.handleGetNotice, p)
	on := func() bool { return m.svc.NoticeEnabled } // privacy.notice=false turns the notice flow off (PRIV-01)
	r.PUT("/privacy-notice", httpx.Gate(on, m.handlePutNotice), module.Require("system:manage"))
	r.POST("/me/privacy-notice:acknowledge", httpx.Gate(on, m.handleAckNotice), module.Authenticated())
	r.GET("/me/personal-data", m.handlePersonalData, module.Authenticated())
	r.POST("/users/{user_id}:anonymize", m.handleAnonymizeUser, module.Require("user:manage"))
}

func (m *Module) handleGetNotice(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	q := store.New(m.svc.DB)
	row, err := q.GetLatestNotice(r.Context())
	if err != nil {
		httpx.Fail(w, r, db.NotFound(err))
		return
	}
	n := Notice{Version: int(row.Version), Content: row.Content, PublishedAt: row.PublishedAt}
	if ackAt, err := q.GetAcknowledgedAt(r.Context(), store.GetAcknowledgedAtParams{UserID: a.ID, NoticeVersion: row.Version}); err == nil {
		n.AcknowledgedAt = &ackAt
	}
	w.Header().Set("Cache-Control", "no-store")
	etag.Set(w, int64(row.Version)) // If-Match of PUT /privacy-notice
	httpx.JSON(w, http.StatusOK, n)
}

func (m *Module) handlePutNotice(w http.ResponseWriter, r *http.Request) {
	if !m.svc.isElevated(r.Context()) {
		httpx.Fail(w, r, apierr.New("reauthentication_required"))
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	body.Content = strings.TrimSpace(body.Content)
	if body.Content == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/content", "required", "content is required")))
		return
	}
	a, _ := module.ActorFrom(r.Context())
	now := m.svc.now()
	var n Notice
	err := m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		// O1 C: If-Match is the version of the notice being replaced (ETag of GET /privacy-notice), compared under a
		// lock so two admins publishing at once do not both win; the very first publish has nothing to match.
		if _, err := tx.Exec(r.Context(), "INSERT INTO core.locks (name) VALUES ('privacy.notices') ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name"); err != nil {
			return err
		}
		var cur int64
		if latest, err := store.New(tx).GetLatestNotice(r.Context()); err == nil {
			cur = int64(latest.Version)
		} else if !db.IsNoRows(err) {
			return err
		}
		if cur > 0 || strings.TrimSpace(r.Header.Get("If-Match")) != "" {
			if err := etag.CheckIfMatch(r, cur); err != nil {
				return err
			}
		}
		row, err := store.New(tx).PublishNotice(r.Context(), store.PublishNoticeParams{Content: body.Content, PublishedBy: &a.ID, PublishedAt: now})
		if err != nil {
			return err
		}
		n = Notice{Version: int(row.Version), Content: row.Content, PublishedAt: row.PublishedAt}
		if m.svc.Audit != nil {
			return m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action:     "privacy.notice.publish",
				TargetType: "privacy_notice",
				Changes:    map[string]any{"version": n.Version},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.svc.ResetNoticeCache() // enforce the new version at once on this pod
	w.Header().Set("Cache-Control", "no-store")
	etag.Set(w, int64(n.Version))
	httpx.JSON(w, http.StatusOK, n)
}

func (m *Module) handleAckNotice(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body struct {
		Version int `json:"version"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if body.Version <= 0 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/version", "out_of_range", "version must be > 0")))
		return
	}
	exists, err := store.New(m.svc.DB).NoticeExists(r.Context(), int32(body.Version))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !exists {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	now := m.svc.now()
	var ackAt time.Time
	err = m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		var err error
		ackAt, err = store.New(tx).AcknowledgeNotice(r.Context(), store.AcknowledgeNoticeParams{UserID: a.ID, NoticeVersion: int32(body.Version), AcknowledgedAt: now})
		if err != nil {
			return err
		}
		if m.svc.Audit != nil {
			return m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action:     "privacy.notice.acknowledge",
				TargetType: "privacy_notice",
				Changes:    map[string]any{"version": body.Version},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"version": body.Version, "acknowledged_at": ackAt})
}

func (m *Module) handlePersonalData(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	bundle := map[string]any{
		"exported_at": m.svc.now(),
		"user_id":     a.ID,
	}

	q := store.New(m.svc.DB)

	// Profile
	if u, err := q.GetPersonalProfile(ctx, a.ID); err == nil {
		bundle["profile"] = map[string]any{
			"id": u.ID, "email": u.Email, "name": u.Name, "status": u.Status,
			"locale": u.Locale, "created_at": u.CreatedAt, "updated_at": u.UpdatedAt, "last_login_at": u.LastLoginAt,
		}
	}

	// Each section below is best effort: a failing query leaves its key out of the bundle.
	if rows, err := q.ListPersonalIdentities(ctx, a.ID); err == nil {
		list := make([]map[string]any, 0, len(rows))
		for _, i := range rows {
			list = append(list, map[string]any{"id": i.ID, "provider_id": i.ProviderID, "issuer": i.Issuer, "subject": i.Subject,
				"email_at_link": i.EmailAtLink, "linked_at": i.LinkedAt, "last_login_at": i.LastLoginAt})
		}
		bundle["identities"] = list
	}
	if rows, err := q.ListPersonalSessions(ctx, a.ID); err == nil {
		list := make([]map[string]any, 0, len(rows))
		for _, x := range rows {
			list = append(list, map[string]any{"state": x.State, "created_at": x.CreatedAt, "last_seen_at": x.LastSeenAt,
				"expires_at": x.ExpiresAt, "ip": x.Ip, "user_agent": x.UserAgent, "auth_method": x.AuthMethod})
		}
		bundle["sessions"] = list
	}
	if rows, err := q.ListPersonalLoginEvents(ctx, a.ID); err == nil {
		list := make([]map[string]any, 0, len(rows))
		for _, x := range rows {
			list = append(list, map[string]any{"at": x.At, "ip": x.Ip, "user_agent": x.UserAgent, "method": x.Method})
		}
		bundle["login_history"] = list
	}
	if rows, err := q.ListPersonalAcknowledgements(ctx, a.ID); err == nil {
		list := make([]map[string]any, 0, len(rows))
		for _, x := range rows {
			list = append(list, map[string]any{"notice_version": x.NoticeVersion, "acknowledged_at": x.AcknowledgedAt})
		}
		bundle["privacy_acknowledgements"] = list
	}
	if rows, err := q.ListPersonalSavedFilters(ctx, a.ID); err == nil {
		list := make([]map[string]any, 0, len(rows))
		for _, x := range rows {
			var qm any
			_ = json.Unmarshal(x.Query, &qm)
			list = append(list, map[string]any{"id": x.ID, "name": x.Name, "target": x.Target, "query": qm, "is_shared": x.IsShared, "created_at": x.CreatedAt})
		}
		bundle["saved_filters"] = list
	}

	if len(m.personal) > 0 {
		bundle["modules"] = m.modulePersonalData(ctx, a.ID)
	}

	if m.svc.Audit != nil && m.svc.Tx != nil {
		_ = m.svc.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			return m.svc.Audit.InTx(ctx, tx, module.AuditEntry{
				Action:     "privacy.personal_data.export",
				TargetType: "user",
				TargetID:   a.ID,
			})
		})
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="personal-data-%s.json"`, a.ID.String()))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(bundle)
}

func (m *Module) handleAnonymizeUser(w http.ResponseWriter, r *http.Request) {
	if !m.svc.isElevated(r.Context()) {
		httpx.Fail(w, r, apierr.New("reauthentication_required"))
		return
	}
	targetID, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if body.Reason == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/reason", "required", "A reason is required")))
		return
	}

	a, _ := module.ActorFrom(r.Context())
	now := m.svc.now()
	anonEmail := fmt.Sprintf("anonymized-%s@anonymized.invalid", targetID.String())
	anonName := "Anonymized User"
	var out UserSummary

	err = m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockUserForAnonymize(r.Context(), targetID)
		if err != nil {
			return db.NotFound(err)
		}
		status, anonAt, curVer := cur.Status, cur.AnonymizedAt, cur.Version
		if err := etag.CheckIfMatch(r, curVer); err != nil {
			return err
		}
		if status != "disabled" || anonAt != nil {
			return apierr.New("invalid_state_transition").WithDetail("Only a disabled, not yet anonymized user can be anonymized")
		}
		u, err := q.AnonymizeUser(r.Context(), store.AnonymizeUserParams{ID: targetID, Name: anonName, Email: anonEmail, Now: now})
		if err != nil {
			return err
		}
		out = UserSummary{ID: u.ID, Email: u.Email, Name: u.Name, Status: u.Status, Locale: u.Locale, Version: u.Version, AnonymizedAt: u.AnonymizedAt,
			IsMFAEnrolled: u.IsMfaEnrolled, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
		// Destroy the user's archive encryption key (AUD-07 / PRIV-04), drop credentials and scrub login PII.
		// Failures here are tolerated: the user row is already anonymized and the audit job retries the rest.
		// EXT M7: credentials and MFA factors go in the same tx; failure here aborts the anonymization.
		if err := q.DeleteUserAuthSecrets(r.Context(), store.DeleteUserAuthSecretsParams{UserID: targetID, Now: now}); err != nil {
			return err
		}
		// The response describes the committed anonymized account, after all authentication factors are removed.
		out.IsMFAEnrolled = false
		_ = q.DestroyUserPrivacyKey(r.Context(), store.DestroyUserPrivacyKeyParams{UserID: targetID, Now: now})
		_ = q.DeleteUserSessions(r.Context(), targetID)
		_ = q.DeleteUserIdentities(r.Context(), targetID)
		_ = q.ClearUserLoginEventPII(r.Context(), targetID)
		reqID, _ := uuid.NewV7()
		for _, na := range m.anonymize { // L1: module rows about the user, same tx (an error aborts everything)
			if m.isPlugin(na.module) { // P2: the plugin's rows are scrubbed on its own pool, via the outbox
				if m.svc.Jobs == nil {
					return errors.New("privacy: plugin anonymizers need the job queue")
				}
				if err := m.svc.Jobs.Enqueue(r.Context(), tx, module.EnqueueRequest{Name: JobAnonymizePlugin,
					Payload: map[string]any{"user_id": targetID, "module": na.module, "kind": na.p.Kind()}}); err != nil {
					return err
				}
				continue
			}
			if err := na.p.AnonymizeUser(r.Context(), tx, targetID); err != nil {
				return fmt.Errorf("anonymize %s.%s: %w", na.module, na.p.Kind(), err)
			}
		}
		_ = q.InsertAnonymizationRequest(r.Context(), store.InsertAnonymizationRequestParams{ID: reqID, UserID: targetID, Reason: body.Reason, RequestedBy: &a.ID, CreatedAt: now})

		if m.svc.Audit != nil {
			if err := m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action:     "privacy.anonymize",
				TargetType: "user",
				TargetID:   targetID,
				Reason:     body.Reason,
			}); err != nil {
				return err
			}
		}
		if m.svc.Jobs != nil {
			return m.svc.Jobs.Enqueue(r.Context(), tx, module.EnqueueRequest{
				Name:    JobAnonymizeAuditPII,
				Payload: map[string]any{"user_id": targetID},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, out.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}
