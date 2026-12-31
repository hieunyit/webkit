package module

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Extensions are optional hooks; leave fields nil/empty when unused.
type Extensions struct {
	Search        []SearchProvider
	Ownership     []OwnershipProvider
	Scope         []ScopeProvider
	ImportKinds   []ImportKind
	ExportKinds   []ExportKind
	Notifications []NotificationType
	SavedFilters  []SavedFilterTarget
	// PersonalData contributes the module's rows about a user to GET /me/personal-data (DSAR export, L1).
	PersonalData []PersonalDataProvider
	// Anonymize scrubs the module's rows about a user inside POST /users/{id}:anonymize (L1).
	Anonymize []AnonymizeProvider
	// OrphanCollectors clean up after interrupted multi-step writes on the storage.orphan_gc schedule (R3). A
	// plugin's collector names must start with "<id>.".
	OrphanCollectors []OrphanCollector
	// Datasets are the module's reporting datasets (R2, dataset.go): GET /datasets, POST /datasets/{id}:query and
	// Deps.Datasets. A plugin lists every id in capabilities.datasets.
	Datasets []DatasetProvider
	// MCPTools are explicit, permission-bound tool contributions. Each provider must validate its input and enforce
	// domain-specific scope rules; the MCP core rechecks the declared permission at listing and invocation time.
	MCPTools []MCPToolProvider
}

// MCPToolProvider contributes narrowly scoped tools to the core MCP gateway.
type MCPToolProvider interface{ MCPTools() []MCPTool }

// MCPTool is a named module capability. ReadOnly must be true until Webkit's reviewed write-tool confirmation
// contract is implemented. InputSchema must be a strict object schema and Validate rejects invalid/unknown fields.
type MCPTool struct {
	Name        string
	Description string
	Permission  string
	ReadOnly    bool
	InputSchema json.RawMessage
	Validate    func(json.RawMessage) error
	Call        func(context.Context, json.RawMessage) (any, error)
}

// SearchProvider feeds GET /search (SRCH-01). Implementation must itself restrict to what the actor may see.
type SearchProvider interface {
	Kind() string // "resource"
	Label() I18n
	Search(ctx context.Context, q string, limit int) ([]SearchHit, error)
}

// SearchQuery is the full GET /search request handed to a ScopedSearchProvider.
type SearchQuery struct {
	Q     string
	Limit int
	// Scope, when non-nil, restricts hits to objects in that scope and its descendants (spec scope=<module>.<type>:<id>).
	Scope *ScopeRef
}

// ScopedSearchProvider is an optional extension of SearchProvider. When GET /search carries scope=, the core calls
// SearchIn on providers that implement it and skips the others (their hits cannot be proven to lie in the scope).
// The provider must still apply the actor's own permission filter on top of the requested scope.
type ScopedSearchProvider interface {
	SearchProvider
	SearchIn(ctx context.Context, q SearchQuery) ([]SearchHit, error)
}

type SearchHit struct {
	ID       uuid.UUID
	Title    string
	Subtitle string
	Link     string // SPA path
	Score    float64
}

// OwnershipProvider supports transfer before disabling a user (IAM-04).
type OwnershipProvider interface {
	Kind() string
	CountOwned(ctx context.Context, userID uuid.UUID) (int, error)
	Transfer(ctx context.Context, tx pgx.Tx, from, to uuid.UUID) (int, error)
}

// ScopeProvider exposes scope objects (e.g. customers) for scoped role bindings (RBAC-01/06).
type ScopeProvider interface {
	Kind() string // "customer"
	Label() I18n
	Get(ctx context.Context, id uuid.UUID) (*ScopeInfo, error)
	List(ctx context.Context, q string, limit int) ([]ScopeInfo, error)
	// Condition returns a SQL predicate on column (ltree path or id) restricting rows to the given scope IDs, with args starting at $argStart.
	Condition(column string, ids []uuid.UUID, argStart int) (sql string, args []any)
}

// GroupScope is an optional extension of ScopeProvider for a kind whose scope ids are core group ids: the scope is
// the group. GroupScope must return true. When such a group is deleted, the core revokes the machine credentials
// (machine_tx runners) of this kind on it in the same transaction, refuses to authenticate or renew a credential whose
// group no longer exists, and refuses to enroll a runner on a missing group.
type GroupScope interface {
	GroupScope() bool
}

// ScopeBatchGetter is an optional extension of ScopeProvider: load many scope objects in one query. The framework
// uses it wherever it would otherwise call Get once per id (e.g. naming the scopes of a page of role bindings).
// Missing ids are simply absent from the map.
type ScopeBatchGetter interface {
	BatchGet(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*ScopeInfo, error)
}

// GetScopes loads ids through p.BatchGet when the provider implements ScopeBatchGetter, else one Get per id
// (ErrNotFound / nil results are skipped; other errors abort).
func GetScopes(ctx context.Context, p ScopeProvider, ids []uuid.UUID) (map[uuid.UUID]*ScopeInfo, error) {
	if len(ids) == 0 {
		return map[uuid.UUID]*ScopeInfo{}, nil
	}
	if b, ok := p.(ScopeBatchGetter); ok {
		m, err := b.BatchGet(ctx, ids)
		if m == nil && err == nil {
			m = map[uuid.UUID]*ScopeInfo{}
		}
		return m, err
	}
	out := make(map[uuid.UUID]*ScopeInfo, len(ids))
	for _, id := range ids {
		if _, done := out[id]; done {
			continue
		}
		info, err := p.Get(ctx, id)
		if errors.Is(err, ErrNotFound) || (err == nil && info == nil) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = info
	}
	return out, nil
}

type ScopeInfo struct {
	ID       uuid.UUID
	Name     string
	ParentID *uuid.UUID
	Path     string // ltree path, if the module stores one
}

// ImportKind / ExportKind plug into /imports and /exports (CSV-01/02).
type ImportKind interface {
	Code() string
	Permission() string
	Columns() []ColumnDef
	// ValidateRow returns field errors keyed by column; nil = ok.
	ValidateRow(ctx context.Context, row map[string]string) (map[string]string, error)
	CommitRow(ctx context.Context, tx pgx.Tx, row map[string]string) error
}

// Import modes accepted by POST /imports (form field mode).
const (
	ImportCreateOnly = "create_only" // insert new rows only (default)
	ImportUpsert     = "upsert"      // insert or update by the kind's natural key
)

// ImportRequest is what the user asked for when creating the import; it is handed to ImportKindV2 on every row.
type ImportRequest struct {
	Mode   string         // ImportCreateOnly | ImportUpsert
	Scope  *ScopeRef      // the import's scope (form field scope), nil = system-wide
	Params map[string]any // the import's params JSON object (form field params)
}

// ImportRowPlan is the validation verdict of one row for ImportKindV2.
type ImportRowPlan struct {
	Errors map[string]string // field errors keyed by column; non-empty = row rejected
	Action string            // "create" (default) | "update" | "unchanged" (preview counters; unchanged rows are not committed)
}

// ImportKindV2 is an optional extension of ImportKind (L1, review X2): it receives mode, scope and params, and
// reports per-row create/update/unchanged for the preview. When a kind implements it, dataio calls ValidateRowV2 /
// CommitRowV2 instead of ValidateRow / CommitRow, and rejects modes not listed in Modes (legacy kinds keep the old
// behaviour: every mode accepted, rows handled by ValidateRow / CommitRow).
type ImportKindV2 interface {
	ImportKind
	Modes() []string // supported modes, e.g. {ImportCreateOnly, ImportUpsert}
	ValidateRowV2(ctx context.Context, req ImportRequest, row map[string]string) (ImportRowPlan, error)
	CommitRowV2(ctx context.Context, tx pgx.Tx, req ImportRequest, row map[string]string) error
}

// PersonalDataProvider exports what a module stores about a user for a data-subject access request (DSAR,
// GET /me/personal-data). The result is JSON-encoded under bundle.modules.<module>.<Kind()>. Return only the
// user's own data, never other people's PII.
type PersonalDataProvider interface {
	Kind() string // section name, e.g. "resources"
	ExportPersonalData(ctx context.Context, userID uuid.UUID) (any, error)
}

// AnonymizeProvider scrubs a module's rows about a user when an admin anonymizes them (POST /users/{id}:anonymize).
// It runs inside the anonymization transaction: an error aborts the whole anonymization. It must be idempotent.
// A plugin's provider runs instead in a job on the plugin's own pool and transaction, committed with the
// anonymization and retried until it succeeds, whatever the plugin state (P2): tx is then the plugin's.
type AnonymizeProvider interface {
	Kind() string
	AnonymizeUser(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error
}

type ExportKind interface {
	Code() string
	Permission() string
	Columns() []ColumnDef
	// Write streams rows as CSV records through emit.
	Write(ctx context.Context, params map[string]any, emit func(record []string) error) error
}

type ColumnDef struct {
	Key      string
	Label    I18n
	Required bool
}

type NotificationType struct {
	Code            string
	Label           I18n
	DefaultChannels []string // "in_app", "email"
}

type SavedFilterTarget struct {
	Code       string // "resources"
	Label      I18n
	Permission string
}
