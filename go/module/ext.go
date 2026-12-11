package module

import (
	"context"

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
