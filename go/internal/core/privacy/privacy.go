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
	"strconv"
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

// PoolMaxConns is the per-replica cap for the optional privacy login.
const PoolMaxConns = 1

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
	bits := 48
	if addr.Is4() {
		bits = 24
	}
	p, err := addr.Prefix(bits)
	if err != nil {
		return ""
	}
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
	// COR-01: credentials and other personal data removed from the copy.
	PasswordsInvalidated      int64 `json:"passwords_invalidated"`
	MFAFactorsDeleted         int64 `json:"mfa_factors_deleted"`
	RecoveryCodesDeleted      int64 `json:"recovery_codes_deleted"`
	KnownDevicesDeleted       int64 `json:"known_devices_deleted"`
	OneTimeLinksDeleted       int64 `json:"one_time_links_deleted"`
	TokensDeleted             int64 `json:"tokens_deleted"`
	MachineCredentialsDeleted int64 `json:"machine_credentials_deleted"`
	TxProofsDeleted           int64 `json:"tx_proofs_deleted"`
	IdentitiesScrubbed        int64 `json:"identities_scrubbed"`
	ImportRowsDeleted         int64 `json:"import_rows_deleted"`
	ImportsDeleted            int64 `json:"imports_deleted"`
	ExportsDeleted            int64 `json:"exports_deleted"`
	JobsDeleted               int64 `json:"jobs_deleted"`
	EventsDeleted             int64 `json:"events_deleted"`
	NotificationsDeleted      int64 `json:"notifications_deleted"`
	CachesCleared             int64 `json:"caches_cleared"`
	AuditPluginPendingDeleted int64 `json:"audit_plugin_pending_deleted"`
	AuditQuarantineDeleted    int64 `json:"audit_quarantine_deleted"`
	AuditQuarantineSkipped    int64 `json:"audit_quarantine_skipped,omitempty"` // rows left: the login may not delete them
	ModuleAnonymizersRun      int64 `json:"module_anonymizers_run"`
	PluginAnonymizersRun      int64 `json:"plugin_anonymizers_run"`
	// State is the anonymize_copy.state marker left in core.system_settings: CopyStateComplete, or CopyStatePartial
	// when a plugin provider failed after the core commit (re-run until complete).
	State string `json:"state"`
}

// CopyAnonymizer is a module.AnonymizeProvider that AnonymizeCopyWith runs for every user of the copy (COR-01).
type CopyAnonymizer struct {
	Module   string
	Provider module.AnonymizeProvider
	// Plugin marks a plugin's provider: its tables belong to the plugin's own role, so it runs after the core commit
	// in one transaction on Tx, the plugin's own pool. A plugin with a nil Tx (no pool) is reported as failed.
	Plugin bool
	Tx     module.TxRunner
}

// AnonymizeCopyOptions are the hooks of AnonymizeCopyWith.
type AnonymizeCopyOptions struct {
	Anonymizers []CopyAnonymizer
	// AllowQuarantineLeft accepts a login that may not delete core.audit_plugin_quarantine (webkit_app): its rows,
	// which hold actor names and emails, are then left and counted. Without it such a run fails before committing.
	AllowQuarantineLeft bool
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

// privacyRole is the least-privileged role allowed to scrub core.audit_pii (SELECT on audit, UPDATE of the PII columns
// only; migration 202612010009_db_roles.sql).
const privacyRole = "webkit_privacy"

// withPIITx runs fn in one transaction that holds only the privileges of webkit_privacy (B2.1). It always drops to the
// role with SET LOCAL ROLE, on the managed privacy pool (WEBKIT_DB_PRIVACY_URL) and on the app-pool fallback alike: the
// privacy login is never trusted to be webkit_privacy, and the app role is never used to update audit_pii (spec 7.3: the
// app only has INSERT, SELECT on audit tables). The fallback exists for single-login deployments (compose, tests) whose
// login is a member of webkit_privacy. A login that is not a member fails closed here with a clear error instead of
// scrubbing with wider privileges.
func (s *Service) withPIITx(ctx context.Context, fn func(q *store.Queries) error) error {
	pool := s.PrivacyDB
	if pool == nil {
		pool = s.DB
	}
	if pool == nil {
		return errors.New("privacy: no database pool for audit_pii scrubbing")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+privacyRole); err != nil {
			return fmt.Errorf("privacy: audit_pii scrubbing refused: the login of WEBKIT_DB_PRIVACY_URL (or the app login when it is unset) must be %s or a member of it: %w", privacyRole, err)
		}
		return fn(store.New(tx))
	})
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

// AnonymizeAuditPII scrubs core.audit_pii for userID (IP -> /24 or /48, clears UA/name/email) without touching
// core.audit_events (PRIV-04). The scrub is all-or-nothing (one transaction as webkit_privacy, B2.1/B2.3): a failing row
// rolls back the whole batch and the error is returned so the job retries; the request is completed only after the
// scrub committed, and a failure to complete it is returned too (the retry finds nothing left to scrub and completes).
func (s *Service) AnonymizeAuditPII(ctx context.Context, userID uuid.UUID) (int64, error) {
	now := s.now()
	var updated int64
	err := s.withPIITx(ctx, func(q *store.Queries) error {
		list, err := q.ListUnanonymizedAuditPII(ctx, userID)
		if err != nil {
			return err
		}
		for _, t := range list {
			n, err := q.AnonymizeAuditPIIRow(ctx, store.AnonymizeAuditPIIRowParams{
				AuditEventID: t.AuditEventID, OccurredAt: t.OccurredAt, Ip: TruncateIP(t.Ip), Now: now,
			})
			if err != nil {
				return err
			}
			updated += n
		}
		return nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "privacy: audit_pii anonymization failed", "user_id", userID, "err", err)
		return 0, fmt.Errorf("privacy: anonymize audit_pii: %w", err)
	}
	if err := store.New(s.DB).CompleteAnonymizationRequests(ctx, store.CompleteAnonymizationRequestsParams{UserID: userID, Now: now}); err != nil {
		slog.ErrorContext(ctx, "privacy: completing anonymization request failed", "user_id", userID, "err", err)
		return updated, fmt.Errorf("privacy: complete anonymization request: %w", err)
	}
	return updated, nil
}

// Values of the anonymize_copy.state marker (core.system_settings).
const (
	CopyStatePartial  = "partial"
	CopyStateComplete = "complete"
)

// AnonymizeCopy anonymizes a non-production database copy for staging migration testing (PRIV-06) without module
// hooks; see AnonymizeCopyWith.
func AnonymizeCopy(ctx context.Context, pool *pgxpool.Pool) (*AnonymizeCopyStats, error) {
	return AnonymizeCopyWith(ctx, pool, AnonymizeCopyOptions{})
}

// AnonymizeCopyWith anonymizes a non-production database copy for staging (PRIV-06, COR-01): personal data is
// replaced and every credential of the copy is made unusable (passwords, second factors, one-time links, API, SCIM
// and machine tokens, transaction proofs), so nobody can sign in to the copy with an original secret. Users keep their
// status (COR-Q1): a staging admin is created afterwards with create-admin. Every core step and the AnonymizeProvider
// of every non-plugin module run in one transaction: a failure rolls everything back and is reported (B2.3). Plugin
// providers then run on their own pools, one transaction per plugin; a failing plugin is named in the returned error
// while the core changes stay committed. The anonymize_copy.state marker in core.system_settings says which:
// 'partial' commits with the core step and turns 'complete' only once every plugin provider succeeded, so a copy
// left partial is visible; running it again is harmless and is how a partial copy is finished.
func AnonymizeCopyWith(ctx context.Context, pool *pgxpool.Pool, opts AnonymizeCopyOptions) (*AnonymizeCopyStats, error) {
	var (
		stats *AnonymizeCopyStats
		users []uuid.UUID
	)
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		stats, users, err = anonymizeCopyTx(ctx, tx, opts)
		return err
	})
	if err != nil {
		return &AnonymizeCopyStats{}, fmt.Errorf("privacy: anonymize copy (rolled back): %w", err)
	}
	stats.State = CopyStatePartial
	if err := anonymizeCopyPlugins(ctx, users, opts.Anonymizers, stats); err != nil {
		return stats, err
	}
	if err := store.New(pool).SetAnonymizeCopyState(ctx, store.SetAnonymizeCopyStateParams{State: CopyStateComplete, Now: time.Now().UTC()}); err != nil {
		return stats, fmt.Errorf("privacy: anonymize copy: core and plugin data done, recording the complete state failed (re-run): %w", err)
	}
	stats.State = CopyStateComplete
	return stats, nil
}

// anonymizeCopyTx is the core part of AnonymizeCopyWith, inside tx. It returns the users the plugin providers must
// still scrub.
func anonymizeCopyTx(ctx context.Context, tx pgx.Tx, opts AnonymizeCopyOptions) (*AnonymizeCopyStats, []uuid.UUID, error) {
	stats := &AnonymizeCopyStats{}
	now := time.Now().UTC()
	q := store.New(tx)
	if err := q.SetAnonymizeCopyState(ctx, store.SetAnonymizeCopyStateParams{State: CopyStatePartial, Now: now}); err != nil {
		return nil, nil, fmt.Errorf("state marker: %w", err)
	}
	n, err := q.AnonymizeAllUsers(ctx, now)
	if err != nil {
		return nil, nil, fmt.Errorf("users: %w", err)
	}
	stats.UsersAnonymized = n
	list, err := q.ListAllUnanonymizedAuditPII(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list audit_pii: %w", err)
	}
	for _, it := range list {
		n, err := q.ScrubAuditPIIRow(ctx, store.ScrubAuditPIIRowParams{
			AuditEventID: it.AuditEventID, OccurredAt: it.OccurredAt, Ip: TruncateIP(it.Ip), Now: now,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("audit_pii: %w", err)
		}
		stats.AuditPIIAnonymized += n
	}
	if stats.SessionsCleared, err = q.DeleteAllSessions(ctx); err != nil {
		return nil, nil, fmt.Errorf("sessions: %w", err)
	}
	if err := q.ClearAllLoginEventPII(ctx); err != nil {
		return nil, nil, fmt.Errorf("login events: %w", err)
	}
	if err := q.DestroyAllPrivacyKeys(ctx, now); err != nil {
		return nil, nil, fmt.Errorf("privacy keys: %w", err)
	}
	if stats.PasswordsInvalidated, err = q.InvalidateAllPasswords(ctx); err != nil {
		return nil, nil, fmt.Errorf("passwords: %w", err)
	}
	sec, err := q.DeleteAllAuthSecrets(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("auth secrets: %w", err)
	}
	stats.MFAFactorsDeleted, stats.RecoveryCodesDeleted = sec.MfaFactors, sec.RecoveryCodes
	stats.KnownDevicesDeleted, stats.OneTimeLinksDeleted = sec.KnownDevices, sec.OneTimeLinks
	ms, err := q.DeleteAllMachineSecrets(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("tokens: %w", err)
	}
	stats.TokensDeleted, stats.MachineCredentialsDeleted, stats.TxProofsDeleted = ms.Tokens, ms.MachineCredentials, ms.TxProofs
	if stats.IdentitiesScrubbed, err = q.ScrubAllIdentities(ctx); err != nil {
		return nil, nil, fmt.Errorf("identities: %w", err)
	}
	dio, err := q.DeleteAllDataIO(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("imports/exports: %w", err)
	}
	stats.ImportRowsDeleted, stats.ImportsDeleted, stats.ExportsDeleted = dio.ImportRows, dio.Imports, dio.Exports
	qp, err := q.DeleteAllQueuedPII(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("queues: %w", err)
	}
	stats.JobsDeleted, stats.EventsDeleted, stats.NotificationsDeleted = qp.Jobs, qp.Events, qp.Notifications
	stats.CachesCleared, stats.AuditPluginPendingDeleted = qp.Caches, qp.AuditPluginPending
	ok, err := q.CanDeleteAuditQuarantine(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("audit quarantine: %w", err)
	}
	if ok {
		stats.AuditQuarantineDeleted, err = q.DeleteAllAuditQuarantine(ctx)
	} else {
		stats.AuditQuarantineSkipped, err = q.CountAuditQuarantine(ctx)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("audit quarantine: %w", err)
	}
	if stats.AuditQuarantineSkipped > 0 && !opts.AllowQuarantineLeft {
		return nil, nil, fmt.Errorf("audit quarantine: this login may not delete core.audit_plugin_quarantine (%d rows with actor PII): run as the database owner or accept them with --allow-quarantine-left", stats.AuditQuarantineSkipped)
	}
	users, err := q.ListAllUserIDs(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list users: %w", err)
	}
	for _, ca := range opts.Anonymizers {
		if ca.Plugin {
			continue
		}
		for _, id := range users {
			if err := ca.Provider.AnonymizeUser(ctx, tx, id); err != nil {
				return nil, nil, fmt.Errorf("anonymize %s.%s: %w", ca.Module, ca.Provider.Kind(), err)
			}
		}
		stats.ModuleAnonymizersRun++
	}
	return stats, users, nil
}

// anonymizeCopyPlugins runs the plugin providers for users, one transaction per provider on the plugin's own pool. Every
// plugin is attempted; the error names each one that failed (its own changes are rolled back).
func anonymizeCopyPlugins(ctx context.Context, users []uuid.UUID, anonymizers []CopyAnonymizer, stats *AnonymizeCopyStats) error {
	var errs []error
	for _, ca := range anonymizers {
		if !ca.Plugin {
			continue
		}
		if ca.Tx == nil {
			errs = append(errs, fmt.Errorf("plugin %s (%s): no database pool", ca.Module, ca.Provider.Kind()))
			continue
		}
		err := ca.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			for _, id := range users {
				if err := ca.Provider.AnonymizeUser(ctx, tx, id); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("plugin %s (%s): %w", ca.Module, ca.Provider.Kind(), err))
			continue
		}
		stats.PluginAnonymizersRun++
	}
	if len(errs) > 0 {
		return fmt.Errorf("privacy: anonymize copy: core data committed, plugin anonymizers failed: %w", errors.Join(errs...))
	}
	return nil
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
			// Fail closed (B2.2): when the notice state cannot be read the request is refused with 503 unavailable,
			// never let through unchecked.
			q := store.New(s.DB)
			latest, err := s.latestNotice(r.Context(), q)
			if err != nil {
				noticeCheckFailed(w, r, err)
				return
			}
			if latest == 0 { // no notice published: nothing to acknowledge
				next.ServeHTTP(w, r)
				return
			}
			ack, err := q.HasAcknowledged(r.Context(), store.HasAcknowledgedParams{UserID: a.ID, NoticeVersion: latest})
			if err != nil {
				noticeCheckFailed(w, r, err)
				return
			}
			if !ack {
				httpx.Fail(w, r, apierr.New("privacy_notice_required").With("notice_version", latest))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// noticeCheckFailed refuses a request whose privacy notice state could not be read (503 unavailable + Retry-After).
func noticeCheckFailed(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "privacy: notice check failed", "err", err)
	httpx.Fail(w, r, apierr.Unavailable(1).WithDetail("The privacy notice status could not be checked").WithCause(err))
}

// Module is the core privacy component.
type Module struct {
	module.Base
	svc  *Service
	pool *pgxpool.Pool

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

// CopyAnonymizers returns the AnonymizeProvider of every module for AnonymizeCopyWith (COR-01): plugin providers carry
// the TxRunner of the plugin's own pool (nil while it has none).
func (m *Module) CopyAnonymizers() []CopyAnonymizer {
	out := make([]CopyAnonymizer, 0, len(m.anonymize))
	for _, na := range m.anonymize {
		ca := CopyAnonymizer{Module: na.module, Provider: na.p}
		if m.pluginTx != nil {
			if tr, ok := m.pluginTx(na.module); ok {
				ca.Plugin, ca.Tx = true, tr
			}
		}
		out = append(out, ca)
	}
	return out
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
	root := config.RootOf(d.Config)
	if root != nil {
		m.svc.NoticeEnabled = root.Privacy.Notice || !root.Loaded() // privacy.notice (PRIV-01)
	} else if d.Config != nil {
		m.svc.NoticeEnabled = d.Config.Bool("notice", true)
	}

	// PRIV-04: audit_pii scrubbing uses the separate webkit_privacy login when configured.
	dsn := os.Getenv("WEBKIT_DB_PRIVACY_URL")
	opts := db.Options{MaxConns: PoolMaxConns}
	if root != nil {
		dsn = root.DB.PrivacyURL
		if root.IsProduction() && dsn != "" {
			if err := config.RequireVerifiedPostgresTLS(dsn); err != nil {
				return fmt.Errorf("privacy: WEBKIT_DB_PRIVACY_URL: %w", err)
			}
		}
		opts.StatementTimeout = root.DB.StatementTimeout
		opts.MaxConnLifetime = root.DB.MaxConnLifetime
		opts.MaxConnIdleTime = root.DB.MaxConnIdleTime
		opts.HealthCheckPeriod = root.DB.HealthCheckPeriod
		mode, err := db.ParseQueryExecMode(root.DB.QueryExecMode)
		if err != nil {
			return fmt.Errorf("privacy: db.query_exec_mode: %w", err)
		}
		opts.QueryExecMode = mode
	}
	if dsn == "" || m.pool != nil {
		return nil
	}
	cfg, err := db.PoolConfig(dsn, opts)
	if err != nil {
		return errors.New("privacy: invalid WEBKIT_DB_PRIVACY_URL")
	}
	cfg.MinConns, cfg.MinIdleConns = 0, 0
	timeout := opts.StatementTimeout
	if timeout <= 0 {
		timeout = db.DefaultStatementTimeout
	}
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(max(1, timeout.Milliseconds()), 10)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("privacy: open pool: %w", err)
	}
	m.pool, m.svc.PrivacyDB = pool, pool
	return nil
}

// Close releases the module-owned pool within the caller's shutdown budget.
func (m *Module) Close(ctx context.Context) error {
	pool := m.pool
	if pool == nil {
		return nil
	}
	m.pool = nil
	done := make(chan struct{})
	go func() {
		pool.Close()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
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
			list = append(list, map[string]any{"id": x.ID, "name": x.Name, "target": x.Target, "query": json.RawMessage(x.Query), "is_shared": x.IsShared, "created_at": x.CreatedAt})
		}
		bundle["saved_filters"] = list
	}

	if len(m.personal) > 0 {
		bundle["modules"] = m.modulePersonalData(ctx, a.ID)
	}

	// Fail closed (CQ-03): personal data never leaves without its audit entry.
	if m.svc.Audit == nil || m.svc.Tx == nil {
		httpx.Fail(w, r, apierr.Internal(errors.New("privacy: no audit writer for the personal data export")))
		return
	}
	if err := m.svc.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		return m.svc.Audit.InTx(ctx, tx, module.AuditEntry{
			Action:     "privacy.personal_data.export",
			TargetType: "user",
			TargetID:   a.ID,
		})
	}); err != nil {
		httpx.Fail(w, r, apierr.Internal(fmt.Errorf("privacy: audit personal data export: %w", err)))
		return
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
		// Drop credentials and MFA factors (EXT M7), destroy the user's archive encryption key (AUD-07 / PRIV-04),
		// sessions, identities and login PII. All in this tx: any failure aborts the whole anonymization (B2.3), so
		// a 200 always means every step committed.
		if err := q.DeleteUserAuthSecrets(r.Context(), store.DeleteUserAuthSecretsParams{UserID: targetID, Now: now}); err != nil {
			return fmt.Errorf("delete auth secrets: %w", err)
		}
		// The response describes the committed anonymized account, after all authentication factors are removed.
		out.IsMFAEnrolled = false
		if err := q.DestroyUserPrivacyKey(r.Context(), store.DestroyUserPrivacyKeyParams{UserID: targetID, Now: now}); err != nil {
			return fmt.Errorf("destroy privacy key: %w", err)
		}
		if err := q.DeleteUserSessions(r.Context(), targetID); err != nil {
			return fmt.Errorf("delete sessions: %w", err)
		}
		if err := q.DeleteUserIdentities(r.Context(), targetID); err != nil {
			return fmt.Errorf("delete identities: %w", err)
		}
		if err := q.ClearUserLoginEventPII(r.Context(), targetID); err != nil {
			return fmt.Errorf("clear login event PII: %w", err)
		}
		reqID, err := uuid.NewV7()
		if err != nil {
			reqID = uuid.New()
		}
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
		if err := q.InsertAnonymizationRequest(r.Context(), store.InsertAnonymizationRequestParams{ID: reqID, UserID: targetID, Reason: body.Reason, RequestedBy: &a.ID, CreatedAt: now}); err != nil {
			return fmt.Errorf("record anonymization request: %w", err)
		}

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
		m.auditAnonymizeFailure(r.Context(), targetID, body.Reason, err)
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, out.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}

// auditAnonymizeFailure records a failed anonymization (Result failure) in its own transaction, since the anonymize
// transaction rolled back with its audit entry (B2.3). Refusals the caller can fix (4xx problems: not found, If-Match,
// wrong state) are not failures of the operation and are not recorded.
func (m *Module) auditAnonymizeFailure(ctx context.Context, targetID uuid.UUID, reason string, cause error) {
	var pe *apierr.Error
	if errors.As(cause, &pe) && pe.Status < 500 {
		return
	}
	slog.ErrorContext(ctx, "privacy: anonymize user failed", "user_id", targetID, "err", cause)
	if m.svc.Audit == nil || m.svc.Tx == nil {
		return
	}
	// The request context may be the reason the tx failed (cancelled client): still record the failure.
	actx := context.WithoutCancel(ctx)
	if err := m.svc.Tx.WithTx(actx, func(tx pgx.Tx) error {
		return m.svc.Audit.InTx(actx, tx, module.AuditEntry{
			Action:     "privacy.anonymize",
			TargetType: "user",
			TargetID:   targetID,
			Reason:     reason,
			Result:     "failure",
		})
	}); err != nil {
		slog.ErrorContext(ctx, "privacy: audit of failed anonymization failed", "user_id", targetID, "err", err)
	}
}
