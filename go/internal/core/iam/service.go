package iam

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// maxBatchInvite bounds POST /users:batchInvite (spec 5.3).
const maxBatchInvite = 200

type ownershipEntry struct {
	Module   string
	Provider module.OwnershipProvider
}

type scopeEntry struct {
	Module   string
	Provider module.ScopeProvider
}

// EffectivePermProvider is optionally implemented by Deps.Authz (go/internal/core/rbac.Service).
type EffectivePermProvider interface {
	EffectivePermissionsForSubject(ctx context.Context, subjectType string, subjectID uuid.UUID, scope *module.ScopeRef) ([]rbac.EffectiveGrant, error)
	HasAnyScopePermission(ctx context.Context, perm string) (bool, error)
}

// VisibleEffectivePermProvider is optionally implemented by Deps.Authz (rbac.Service, M4): the effective permissions
// the caller may see plus hidden_count for the others (RBAC-06/SEC-09).
type VisibleEffectivePermProvider interface {
	VisibleEffectivePermissions(ctx context.Context, subjectType string, subjectID uuid.UUID, scope *module.ScopeRef) ([]rbac.EffectiveGrant, int64, error)
}

// Service implements module.UserReader and IAM operations for users, groups and service accounts.
type Service struct {
	DB         *pgxpool.Pool
	Tx         module.TxRunner
	Authz      module.Authz
	Audit      module.Audit
	Events     module.Events
	Jobs       module.Jobs
	Notify     module.Notifier
	Settings   module.Settings
	Log        *slog.Logger
	Clock      module.Clock
	AuthOps    AuthOps
	PageKey    []byte
	Features   func(string) bool
	BreakGlass []string
	// SATokenMaxDays is policies.sa_token_max_days for the fallback AuthOps (0 -> 365).
	SATokenMaxDays int
	// UnusedTokenDays is policies.unused_token_days (IAM-11 unused-token list; 0 = off, default 90).
	UnusedTokenDays int

	// PluginTx returns the TxRunner of a plugin's own pool (nil while it has none) and whether module is a plugin
	// (P5, the same lookup as privacy.Module.SetPluginTx). A plugin's OwnershipProvider then runs as
	// JobTransferPlugin on its own pool instead of inside the core transaction (its tables belong to its role).
	PluginTx func(module string) (module.TxRunner, bool)

	mu         sync.RWMutex
	ownerships []ownershipEntry
	scopes     map[string]scopeEntry
}

// JobTransferPlugin transfers the objects a plugin's OwnershipProvider holds for a disabled user (IAM-04) on the
// plugin's own pool (P5). :disable enqueues it in its transaction (outbox), so the transfer is never lost; the job
// retries until the plugin's pool is reachable, whatever the plugin state (a data obligation is never gated).
// Providers must be idempotent (moving "rows owned by from" twice moves nothing the second time).
const JobTransferPlugin = "iam.transfer_plugin_ownership"

func (s *Service) pluginRunner(mod string) (module.TxRunner, bool) {
	if s.PluginTx == nil {
		return nil, false
	}
	return s.PluginTx(mod)
}

// countOwned calls CountOwned with panic recovery (a plugin whose Init failed has no usable state).
func (s *Service) countOwned(ctx context.Context, oe ownershipEntry, id uuid.UUID) (n int, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("ownership provider %s.%s panicked: %v", oe.Module, oe.Provider.Kind(), v)
		}
	}()
	return oe.Provider.CountOwned(ctx, id)
}

// transferPlugin is the JobTransferPlugin handler.
func (s *Service) transferPlugin(ctx context.Context, j module.Job) (err error) {
	defer func() {
		if v := recover(); v != nil { // a plugin not usable yet (failed Init): retried like a missing pool
			err = fmt.Errorf("iam: plugin ownership transfer panicked (retried): %v", v)
		}
	}()
	var p struct {
		Module string    `json:"module"`
		Kind   string    `json:"kind"`
		From   uuid.UUID `json:"from_user_id"`
		To     uuid.UUID `json:"to_user_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	tr, isPlugin := s.pluginRunner(p.Module)
	if !isPlugin {
		return nil // no longer a plugin in this build: nothing to move here
	}
	if tr == nil {
		return fmt.Errorf("iam: plugin %s has no database pool yet (retried)", p.Module)
	}
	for _, oe := range s.getOwnershipProviders() {
		if oe.Module == p.Module && oe.Provider.Kind() == p.Kind {
			return tr.WithTx(ctx, func(tx pgx.Tx) error {
				_, err := oe.Provider.Transfer(ctx, tx, p.From, p.To)
				return err
			})
		}
	}
	return nil // provider no longer in this build (plugin removed)
}

func NewService(db *pgxpool.Pool, tx module.TxRunner, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		DB:    db,
		Tx:    tx,
		Log:   log,
		Clock: module.ClockFunc(time.Now),
		// IAM-11 default; Init applies policies.unused_token_days from webkit.yaml
		UnusedTokenDays: DefaultUnusedTokenDays,
		PageKey:         []byte("webkit-iam-page-key"),
		scopes:          map[string]scopeEntry{},
	}
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now()
	}
	return time.Now()
}

func (s *Service) auth() AuthOps {
	if s.AuthOps != nil {
		return s.AuthOps
	}
	return &defaultAuthOps{db: s.DB, now: s.now, tokenPrefix: "wkt", saMaxDays: s.SATokenMaxDays}
}

func (s *Service) serviceAccountsEnabled() bool {
	if s.Features != nil {
		return s.Features("service_accounts")
	}
	return true
}

func (s *Service) setRegistry(r module.Registry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownerships = nil
	s.scopes = map[string]scopeEntry{}
	for _, ne := range r.Extensions {
		for _, op := range ne.Ownership {
			s.ownerships = append(s.ownerships, ownershipEntry{Module: ne.Module, Provider: op})
		}
		for _, sp := range ne.Scope {
			s.scopes[ne.Module+"."+sp.Kind()] = scopeEntry{Module: ne.Module, Provider: sp}
		}
	}
}

// RegisterOwnershipProvider allows registering an OwnershipProvider directly (useful in tests).
func (s *Service) RegisterOwnershipProvider(mod string, p module.OwnershipProvider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownerships = append(s.ownerships, ownershipEntry{Module: mod, Provider: p})
}

func (s *Service) getOwnershipProviders() []ownershipEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ownershipEntry, len(s.ownerships))
	copy(out, s.ownerships)
	return out
}

func (s *Service) withTx(ctx context.Context, fn func(pgx.Tx) error) error {
	if s.Tx != nil {
		return s.Tx.WithTx(ctx, fn)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) auditInTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	if s.Audit == nil {
		return nil
	}
	return s.Audit.InTx(ctx, tx, e)
}

// ---- module.UserReader ----

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*module.User, error) {
	r, err := store.New(s.DB).GetUserRef(ctx, id)
	if err != nil {
		if db.IsNoRows(err) {
			return nil, module.ErrNotFound
		}
		return nil, err
	}
	return &module.User{ID: r.ID, Email: r.Email, Name: r.Name, Status: r.Status, Locale: r.Locale, Version: r.Version}, nil
}

func (s *Service) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*module.User, error) {
	out := make(map[uuid.UUID]*module.User, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := store.New(s.DB).GetUsersRef(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = &module.User{ID: r.ID, Email: r.Email, Name: r.Name, Status: r.Status, Locale: r.Locale, Version: r.Version}
	}
	return out, nil
}

// IsServiceAccountActive is wired to auth.Service.ServiceAccountActive (IAM-08).
func (s *Service) IsServiceAccountActive(ctx context.Context, id uuid.UUID) (bool, error) {
	st, err := store.New(s.DB).GetServiceAccountStatus(ctx, id)
	if err != nil {
		if db.IsNoRows(err) {
			return false, nil
		}
		return false, err
	}
	return st == "active", nil
}

// checkSuperAdminTargetOthers is checkSuperAdminTarget for actions a user may also take on itself (revoke own
// sessions or API tokens, send itself a reset link): only acting on ANOTHER super admin needs a super admin (EXT3).
func (s *Service) checkSuperAdminTargetOthers(ctx context.Context, tx pgx.Tx, targetUserID uuid.UUID) error {
	if actor, ok := module.ActorFrom(ctx); ok && actor.SubjectType == "user" && actor.ID == targetUserID {
		return nil
	}
	return s.checkSuperAdminTarget(ctx, tx, targetUserID)
}

// checkSuperAdminTarget guards state changes on a super admin (EXT M3, EXT2 R2-S1, IAM-09, EXT4 #1): reset MFA, lock,
// unlock, disable, scheduled disable, revoke invitation. Only another active super admin may act on one: checked on the locked super admin rows
// (not the possibly stale actor flag), so the caller is itself a remaining super admin and the last one is never hit.
// Background work without an actor (scheduled disable) only gets the last-super-admin check.
func (s *Service) checkSuperAdminTarget(ctx context.Context, tx pgx.Tx, targetUserID uuid.UUID) error {
	actor, ok := module.ActorFrom(ctx)
	if !ok || actor.ID == uuid.Nil {
		return s.checkNotLastSuperAdmin(ctx, tx, targetUserID)
	}
	q := store.New(tx)
	uids, err := q.ListActiveSuperAdminsForUpdate(ctx)
	if err != nil {
		return err
	}
	callerSuper := false
	for _, uid := range uids {
		callerSuper = callerSuper || (actor.SubjectType == "user" && uid == actor.ID)
	}
	// EXT4 #1: the target is a super admin in ANY status (a locked/invited one is unlocked or re-invited back into
	// full power) and also through a super_admin group; the caller side stays "active super admin".
	targetSuper, err := q.IsSuperAdminAnyStatus(ctx, store.IsSuperAdminAnyStatusParams{UserID: targetUserID, Now: s.now()})
	if err != nil {
		return err
	}
	if !targetSuper {
		return nil
	}
	if actor.SubjectType == "user" && actor.ID == targetUserID {
		return apierr.New("self_action_forbidden")
	}
	if !callerSuper {
		return apierr.RoleRequired("super_admin")
	}
	return s.checkNotLastSuperAdmin(ctx, tx, targetUserID)
}

// checkNotLastSuperAdmin locks active super admins in tx and ensures at least 1 other active super admin remains (IAM-09).
func (s *Service) checkNotLastSuperAdmin(ctx context.Context, tx pgx.Tx, targetUserID uuid.UUID) error {
	uids, err := store.New(tx).ListActiveSuperAdminsForUpdate(ctx)
	if err != nil {
		return err
	}
	isTargetSuper := false
	others := 0
	for _, uid := range uids {
		if uid == targetUserID {
			isTargetSuper = true
		} else {
			others++
		}
	}
	if isTargetSuper && others == 0 {
		return apierr.New("last_super_admin")
	}
	if isTargetSuper && others < 2 {
		s.Log.Warn("active super admin count below 2", "remaining", others)
	}
	return nil
}

// ---- Background Jobs (IAM-03 scheduled disable, IAM-11 inactive lock) ----

func (s *Service) runScheduledDisable(ctx context.Context) error {
	ids, err := store.New(s.DB).ListScheduledDisable(ctx, s.now())
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.disableUserTx(ctx, id, "scheduled_disable", nil, nil); err != nil {
			s.Log.Warn("scheduled disable skipped", "user_id", id, "err", err)
		}
	}
	return nil
}

func (s *Service) isBreakGlass(email string) bool {
	for _, e := range s.BreakGlass {
		if strings.EqualFold(strings.TrimSpace(e), email) {
			return true
		}
	}
	return false
}

// inactiveWarnDays is the warning window of the inactivity lock (IAM-11, COR-04): a user is warned when idle for
// policies.inactive_lock_days minus this, and locked no earlier than this many days after the warning.
const inactiveWarnDays = 7

// minInactiveLockDays is the smallest non-zero policies.inactive_lock_days (COR-Q2): a shorter policy leaves no idle
// day before the warning. 0 turns the lock off.
const minInactiveLockDays = inactiveWarnDays + 1

func (s *Service) runInactiveLock(ctx context.Context) error {
	days := 90
	if s.Settings != nil {
		var v int
		if err := s.Settings.GetInto(ctx, "policies.inactive_lock_days", &v); err == nil {
			days = v
		}
	}
	if days <= 0 {
		return nil
	}
	if days < minInactiveLockDays { // a value stored before COR-Q2 validation: never lock without the full warning window
		s.Log.Warn("policies.inactive_lock_days below the minimum; using the minimum", "days", days, "minimum", minInactiveLockDays)
		days = minInactiveLockDays
	}
	now := s.now()
	cutoff := now.AddDate(0, 0, -days)
	warnCutoff := now.AddDate(0, 0, -(days - inactiveWarnDays))
	warnedBefore := now.AddDate(0, 0, -inactiveWarnDays)

	q := store.New(s.DB)
	// 1. Warn users inactiveWarnDays before the lock (COR-04): the notification and the inactive_warned_at mark commit
	// together. A failed send rolls the mark back and is logged; the next run tries again. Users already past the lock
	// cutoff without a warning are warned now and locked a full window later.
	warn, err := q.ListInactiveWarnCandidates(ctx, warnCutoff)
	if err != nil {
		s.Log.Warn("inactive warning: listing candidates failed", "err", err)
	}
	for _, w := range warn {
		id := w.ID
		err := s.withTx(ctx, func(tx pgx.Tx) error {
			n, err := store.New(tx).MarkInactiveWarned(ctx, store.MarkInactiveWarnedParams{ID: id, WarnedAt: &now})
			if err != nil || n == 0 { // n == 0: no longer active
				return err
			}
			if s.Notify == nil { // no notifier wired (tests, minimal apps): the mark alone opens the window
				return nil
			}
			return s.Notify.Send(ctx, tx, module.Notification{
				UserID: id,
				Type:   "core.inactive_warning",
				Title:  module.I18n{"vi": "Tài khoản sắp bị khoá do không hoạt động", "en": "Account will be locked due to inactivity"},
				Body:   module.I18n{"vi": "Vui lòng đăng nhập trong vòng 7 ngày để giữ tài khoản hoạt động.", "en": "Please sign in within 7 days to keep your account active."},
			})
		})
		if err != nil {
			s.Log.Warn("inactive warning not sent; retried on the next run", "user_id", id, "err", err)
		}
	}

	// 2. Lock inactive users (exempt break-glass and last super admin per IAM-11).
	// Only users warned for this idle period at least inactiveWarnDays ago (COR-04).
	cands, err := q.ListInactiveLockCandidates(ctx, store.ListInactiveLockCandidatesParams{Cutoff: cutoff, WarnedBefore: warnedBefore})
	if err != nil {
		return err
	}

	for _, c := range cands {
		if s.isBreakGlass(c.Email) {
			s.Log.Warn("break-glass account inactive beyond policy; exempt from lock", "user_id", c.ID)
			continue
		}
		err := s.withTx(ctx, func(tx pgx.Tx) error {
			if err := s.checkNotLastSuperAdmin(ctx, tx, c.ID); err != nil {
				s.Log.Warn("last super admin inactive beyond policy; exempt from lock", "user_id", c.ID)
				return nil
			}
			if err := store.New(tx).LockInactiveUser(ctx, store.LockInactiveUserParams{ID: c.ID, LockedAt: &now}); err != nil {
				return err
			}
			if _, err := s.auth().RevokeUserSessions(ctx, tx, c.ID); err != nil {
				return err
			}
			if err := s.auth().VoidOneTimeTokens(ctx, tx, c.ID); err != nil {
				return err
			}
			return s.auditInTx(ctx, tx, module.AuditEntry{
				Action:     "user.locked",
				TargetType: "user",
				TargetID:   c.ID,
				Reason:     "inactive_lock",
			})
		})
		if err != nil {
			s.Log.Error("inactive lock failed", "user_id", c.ID, "err", err)
		}
	}
	return nil
}

// ---- Shared HTTP / Pagination / JSON Helpers ----

func requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := module.ActorFrom(r.Context()); !ok {
			httpx.Fail(w, r, apierr.Unauthenticated())
			return
		}
		h(w, r)
	}
}

func newID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.New()
	}
	return id
}

// ifMatchTx locks the row (table in {users, service_accounts, groups, roles}) and enforces If-Match against its
// version: 428 if_match_required when the header is missing, 412 etag_mismatch when stale (spec 5.1).
func (s *Service) ifMatchTx(r *http.Request, tx pgx.Tx, table string, id uuid.UUID) error {
	if strings.TrimSpace(r.Header.Get("If-Match")) == "" {
		return apierr.IfMatchRequired()
	}
	q := store.New(tx)
	var ver int64
	var err error
	switch table {
	case "users":
		ver, err = q.LockRowVersionUser(r.Context(), id)
	case "groups":
		ver, err = q.LockRowVersionGroup(r.Context(), id)
	case "service_accounts":
		ver, err = q.LockRowVersionServiceAccount(r.Context(), id)
	default:
		return fmt.Errorf("ifMatchTx: unsupported table %q", table)
	}
	if err != nil {
		return db.NotFound(err)
	}
	return etag.CheckIfMatch(r, ver)
}

func decodeJSON(r *http.Request, v any) error { return httpx.DecodeMergePatch(r, v) }

func decodeOptionalJSON(r *http.Request, v any) error { return httpx.DecodeOptional(r, v) }

func filterHash(parts ...string) string { return pagination.FilterHash(parts...) }

// optionalTime distinguishes absent field vs explicit null vs RFC3339 timestamp in PATCH.
type optionalTime struct {
	Set   bool
	Value *time.Time
}

func (o *optionalTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(b, &t); err != nil {
		return err
	}
	o.Value = &t
	return nil
}

func itoa(n int) string { return strconv.Itoa(n) }
