package module

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrPermissionDenied         = errors.New("permission denied")
	ErrReauthenticationRequired = errors.New("reauthentication required")
	ErrNotFound                 = errors.New("not found")
)

// PermissionError carries the missing permission; Authz.Check returns it (errors.Is ErrPermissionDenied).
type PermissionError struct{ Permission string }

func (e *PermissionError) Error() string   { return "permission denied: " + e.Permission }
func (e *PermissionError) Is(t error) bool { return t == ErrPermissionDenied }

// ScopeRef identifies a permission scope (e.g. Module "inventory", Kind "customer", ID).
type ScopeRef struct {
	Module string
	Kind   string
	ID     uuid.UUID
}

// Deps are the core services handed to Module.Init. Only interfaces; core packages implement them.
type Deps struct {
	DB       *pgxpool.Pool
	Tx       TxRunner
	Authz    Authz
	Audit    Audit
	Users    UserReader
	Jobs     Jobs
	Events   Events
	Notify   Notifier
	Settings Settings
	Config   ConfigSection // the module's own `modules.<name>` section of webkit.yaml
	Log      *slog.Logger  // already labeled with the module name
	Clock    Clock
	// Pages signs/verifies the module's opaque page tokens with the app page-token key (WEBKIT_KEYS_PAGE_TOKEN),
	// namespaced by module name. Use it with pagination.ParseList / pagination.ListPage (L1).
	Pages PageCodec
	// Services resolves services other modules publish via ServiceExporter (module-to-module sync calls).
	// Look services up with module.GetService / module.MustService from handlers, jobs or Runners: they are
	// resolved only after every module's Init returned (L1).
	Services Services

	// HTTP is the outbound client of a plugin: egress allowlisted by capabilities.egress (private, link-local and
	// metadata addresses blocked at dial time). nil for core components and plain modules (P2, plugin-contract §4).
	// The transport cannot be replaced; StdClient gives a *http.Client to a library that needs one (T4).
	HTTP HTTPClient
	// Secrets returns a plugin's declared WEBKIT_PLUGIN_<ID>_* environment secrets; nil for non-plugins.
	Secrets SecretReader
	// Integrations returns the clients of the integration profiles in capabilities.integrations (A4, integration.go):
	// egress limited to the approved policy, credential injected by the transport. nil for non-plugins.
	Integrations Integrations
	// Go runs fn in a goroutine bound to the app lifetime with panic recovery and the module label; ctx is cancelled
	// at shutdown. Plugins must use it instead of bare `go` statements. Always set by the framework.
	Go PluginGoFunc
	// Storage is the module's object store (R3, go/module/storage.go): namespace = module or plugin id, quota from
	// capabilities.storage for a plugin (the core ceilings for core components and plain modules). nil only when
	// the app has no storage component (unit tests that build Deps by hand).
	Storage Storage
	// Datasets queries the reporting datasets of every active module for the actor in ctx (R2, dataset.go). A
	// plugin only reaches the ids in capabilities.datasets_read. nil only when the app has no reporting component.
	Datasets DatasetRegistry
	// Directory reads users, groups and memberships through the core_api directory functions on the plugin's own
	// pool, as the plugin role (PR-10, directory.go); a trusted plugin gets the same interface answered from core.* with the
	// same statements, limits and errors (plan v2 A3). Zero (fields nil) for core components and plain modules.
	// A call without the approved capability is a *PermissionError, never an empty result. Deps.Users is unchanged.
	Directory Directory
	// Capabilities answers which capabilities the plugin is approved for now (Has / Require, plan v2 A1): check
	// Require(module.CapUsersDirectory) before a sync that treats an empty directory as "everyone was deleted". The
	// zero value (core components, plain modules) holds nothing.
	Capabilities CapabilitySet
	// Human authorizes an elevated human write in the same plugin-owned transaction (PR-CH05).
	// It is nil unless the host, plugin manifest and capability approval all enable human_tx.
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	Human Human
	// Machines verifies host-authenticated credentials on isolated MachineOnly routes.
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	Machines Machines
	// CoreStats reads core_api.stats_audit_range / stats_logins_range with the SDK's default range (PR-10). nil outside
	// isolated plugins (the functions refuse a core role; a trusted plugin uses Deps.Datasets).
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	CoreStats CoreStats
	// Workspace is the plugin's private scratch directory with a quota, a TTL and cleanup (plan v2 A5, workspace.go).
	// nil for core components and plain modules (use os.MkdirTemp or Storage there). Plugins may still use
	// os.MkdirTemp; the Workspace is recommended for new plugins.
	Workspace Workspace
}

// PageCodec signs opaque keyset page tokens: a token carries the sort-key values (as text) of the last row of a page
// plus a checksum of the active filter; a tampered token or one replayed under another filter is rejected (400).
type PageCodec interface {
	// EncodeCursor signs the sort-key values of the last row of a page (nil = SQL NULL).
	EncodeCursor(filterHash string, keys []*string) string
	// DecodeCursor verifies tok (n = expected number of keys); an empty token returns nil, nil.
	DecodeCursor(tok, filterHash string, n int) ([]*string, error)
}

type Clock interface{ Now() time.Time }

type ClockFunc func() time.Time

func (f ClockFunc) Now() time.Time { return f() }

type ConfigSection interface {
	Decode(into any) error // strict decode of the section
	String(key, def string) string
	Bool(key string, def bool) bool
	Int(key string, def int) int
}

// TxRunner runs fn in one transaction (commit on nil, rollback on error).
type TxRunner interface {
	WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// HumanIntent is the exact permission check attached to one protected write. Scope nil means a global permission.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type HumanIntent struct {
	Permission      string
	Scope           *ScopeRef
	RequireElevated bool
}

// HumanRef identifies the user and session that Human.RequireInTx authorized.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type HumanRef struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
}

type pluginRequestKey struct{}

// WithPluginRequest marks a request while the host dispatches a registered plugin route. Core adapters use it to
// bind transaction authorization to the plugin whose route is executing.
func WithPluginRequest(ctx context.Context, pluginID string) context.Context {
	return context.WithValue(ctx, pluginRequestKey{}, pluginID)
}

func PluginRequestFrom(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(pluginRequestKey{}).(string)
	return id, ok && id != ""
}

// Human revalidates a cookie-authenticated user and effective permission under locks held by tx until commit.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type Human interface {
	// RequireInTx must be the final authorization gate in the write callback, after domain and audit writes and
	// immediately before the callback returns to commit. Its SQL locks the current permission and session rows until
	// the transaction commits, so a revocation cannot slip between the check and commit. tx must use READ COMMITTED
	// isolation (other levels return an error before anything is written); a refusal is ErrPermissionDenied.
	RequireInTx(ctx context.Context, tx pgx.Tx, intent HumanIntent) (HumanRef, error)
}

// HumanFunc adapts a function to Human.
//
// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
type HumanFunc func(context.Context, pgx.Tx, HumanIntent) (HumanRef, error)

func (f HumanFunc) RequireInTx(ctx context.Context, tx pgx.Tx, intent HumanIntent) (HumanRef, error) {
	return f(ctx, tx, intent)
}

// Actor is the authenticated caller, put in the request context by the auth middleware (A2).
type Actor struct {
	SubjectType string // "user" | "service_account" | "machine" (a runner on its MachineOnly route; ID is the runner id)
	ID          uuid.UUID
	SessionID   uuid.UUID
	Super       bool
	IP          string
	RequestID   string
}

type ctxKey struct{}

func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, ctxKey{}, a)
}
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(ctxKey{}).(Actor)
	return a, ok
}

// Authz decides permissions for the Actor in ctx. scope nil = system-wide.
type Authz interface {
	// Check returns nil, or *PermissionError (errors.Is ErrPermissionDenied).
	Check(ctx context.Context, perm string, scope *ScopeRef) error
	// ScopeFilter returns the scope IDs the actor holds perm on (inherited included); All=true when system-wide.
	ScopeFilter(ctx context.Context, perm, scopeKind string) (ScopeSet, error)
}

type ScopeSet struct {
	All bool
	IDs []uuid.UUID
}

type AuditEntry struct {
	Action     string // declared in AuditActions
	TargetType string
	TargetID   uuid.UUID
	Changes    map[string]any // before/after or fields; PII fields go through audit_pii
	Reason     string
	Scope      *ScopeRef // optional; falls back to the scope put in ctx by the audit package (AUD-06)
	BatchID    uuid.UUID // optional; falls back to the batch id in ctx (CSV-04)
	Result     string    // optional: success (default) | failure | denied (AUD-02)
	// Fields is the allowlist of Changes keys this entry may record (AUD-04/SEC-11). When set it overrides the
	// allowlist declared with the action (AuditAction.Fields). Keys outside it are dropped; inside {"before": {...},
	// "after": {...}} the allowlist applies to the keys of before/after. The denylist (password, token, secret, ...)
	// still applies to every level. nil: use the action's allowlist, or the safe default (see AuditAction.Fields).
	Fields []string
	// Actor/IP/RequestID are taken from ctx (Actor) by the implementation.
}

// Audit writes in the caller's transaction; every write operation MUST call it in the same tx.
type Audit interface {
	InTx(ctx context.Context, tx pgx.Tx, e AuditEntry) error
}

type User struct {
	ID      uuid.UUID
	Email   string
	Name    string
	Status  string // active | disabled | ...
	Locale  string
	Version int64
}

type UserReader interface {
	Get(ctx context.Context, id uuid.UUID) (*User, error) // ErrNotFound if missing
	GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*User, error)
}

type Job struct {
	ID      uuid.UUID
	Name    string
	Payload json.RawMessage
	Attempt int
}

type EnqueueRequest struct {
	Name    string
	Payload any
	RunAt   time.Time // zero = now
	Key     string    // optional dedupe key
}

type Jobs interface {
	// Enqueue stages a durable job in the caller's PostgreSQL transaction (or its own transaction if tx is nil).
	// The pgx transaction is intentional: it gives business writes atomic enqueue semantics. A future Redis Streams or
	// Kafka execution transport must sit behind the transactional outbox/dispatcher; replacing this producer directly
	// would lose atomicity or require a distributed transaction and change module behavior.
	Enqueue(ctx context.Context, tx pgx.Tx, r EnqueueRequest) error
}

type Event struct {
	ID         uuid.UUID
	Type       string // "<module>.<resource>.<verb>"
	Source     string
	OccurredAt time.Time
	Data       json.RawMessage
}

type Events interface {
	// Publish writes to the event outbox in tx; delivery is at-least-once to Subscriptions.
	Publish(ctx context.Context, tx pgx.Tx, eventType string, data any) error
}

type Notification struct {
	UserID uuid.UUID
	Type   string // declared by a NotificationType extension or core type
	Title  I18n
	Body   I18n
	Link   string
	Data   map[string]any
}

type Notifier interface {
	Send(ctx context.Context, tx pgx.Tx, n Notification) error
}

type Settings interface {
	// Get returns the effective JSON value (DB override else SettingDef default).
	Get(ctx context.Context, key string) (json.RawMessage, error)
	GetInto(ctx context.Context, key string, into any) error
}
