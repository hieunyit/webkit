package module

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Directory SDK (plan v2 §5.2, PR-10): typed access to the core_api directory functions and views of
// contracts/core-api/catalog.yaml for an isolated plugin. Every call runs on the plugin's own pool as its own login
// role, so the database grants and core.plugin_may_read decide; the SDK adds nothing the role cannot do with raw SQL
// on core_api (docs/en/guides/core-api/directory.md, section "Go SDK").
//
// Capabilities (capabilities.core_read, approved):
//
//	Users.Get / GetMany        users_directory or users_public (CreatedAt is zero through users_public)
//	Users.Search / Page        users_directory
//	Groups.*                   groups_public
//	Memberships.*              group_members_public
//
// A call without the approved capability returns a *PermissionError (errors.Is ErrPermissionDenied) naming it, never an
// empty result (an empty page means the directory has no such row). Deps.Capabilities.Has / Require answer the same
// question up front. No e-mail is ever returned (users_contact stays Deps.Users with core_read users_contact), nothing is cached.

// Directory limits: the SQL limits of the core_api functions (core.core_api_limit) and the batch size of the
// documented "= ANY" read.
const (
	DirectoryDefaultLimit       = 50  // PageRequest.Limit <= 0
	DirectoryMaxLimit           = 100 // users and groups pages (users_search, users_page, groups_search, groups_page)
	DirectoryMaxMembershipLimit = 200 // group_members_page, user_groups_page
	DirectoryMaxBatch           = 500 // distinct ids of one GetMany (use LoadUsers / LoadGroups / BatchLoad for more)
	// DirectoryTimeout bounds one call when ctx has no earlier deadline (the role's statement_timeout still applies).
	DirectoryTimeout = 5 * time.Second
)

var (
	// ErrInvalidArgument: a value the directory refuses (empty search text, malformed cursor, too many ids, a range
	// outside the limits; SQLSTATE 22023). Not retryable.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrUnavailable: the database did not answer (connection, pool, statement or call timeout). Retryable. A timeout
	// also matches context.DeadlineExceeded; a cancellation by the caller is returned as context.Canceled.
	ErrUnavailable = errors.New("unavailable")
)

// Cursor is an opaque keyset position returned in Page.Next. It is only valid for the call (and query) that returned
// it; the empty cursor is the first page.
type Cursor string

// PageRequest selects one page: After is Page.Next of the previous page (empty: first page), Limit the page size
// (<= 0: DirectoryDefaultLimit, above the maximum of the call: that maximum).
type PageRequest struct {
	After Cursor
	Limit int
}

// Page is one keyset page. Next is empty on the last page and set only when at least one more row exists (the SDK
// reads one row ahead), so a following page is never empty. There is never a total count.
type Page[T any] struct {
	Items []T
	Next  Cursor
}

// HasMore reports whether Next is set.
func (p Page[T]) HasMore() bool { return p.Next != "" }

// ClampLimit returns n within 1..maxN (n <= 0: min(DirectoryDefaultLimit, maxN)).
func ClampLimit(n, maxN int) int {
	switch {
	case n <= 0:
		return min(DirectoryDefaultLimit, maxN)
	case n > maxN:
		return maxN
	}
	return n
}

// DirectoryUser is a user as core_api.users_directory shows it: never an e-mail.
type DirectoryUser struct {
	ID        uuid.UUID
	Name      string
	Status    string    // active | disabled | ...
	CreatedAt time.Time // zero when read through users_public (Get / GetMany without users_directory)
}

// DirectoryGroup is a row of core_api.groups_public.
type DirectoryGroup struct {
	ID     uuid.UUID
	Name   string
	Source string
}

// GroupMembership is a non-expired membership (core_api.group_members_public).
type GroupMembership struct {
	GroupID uuid.UUID
	UserID  uuid.UUID
}

// DirectoryUsers reads users.
type DirectoryUsers interface {
	// Get returns one user, ErrNotFound when there is none.
	Get(ctx context.Context, id uuid.UUID) (DirectoryUser, error)
	// GetMany returns the users of ids (duplicates and uuid.Nil ignored; ids without a user are absent from the map).
	// More than DirectoryMaxBatch distinct ids is ErrInvalidArgument: use LoadUsers to chunk.
	GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]DirectoryUser, error)
	// Search returns the users whose folded name (Vietnamese diacritics, case and Unicode form ignored) starts with
	// query, or whose last word does for a one-word query; a uuid finds that user. Ordered by folded name, then id.
	Search(ctx context.Context, query string, p PageRequest) (Page[DirectoryUser], error)
	// Page walks the whole directory in the same order.
	Page(ctx context.Context, p PageRequest) (Page[DirectoryUser], error)
}

// DirectoryGroups reads groups.
type DirectoryGroups interface {
	Get(ctx context.Context, id uuid.UUID) (DirectoryGroup, error)
	GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]DirectoryGroup, error)
	// Search: the folded name or any of its words starts with query; a uuid finds that group.
	Search(ctx context.Context, query string, p PageRequest) (Page[DirectoryGroup], error)
	Page(ctx context.Context, p PageRequest) (Page[DirectoryGroup], error)
}

// DirectoryMemberships reads non-expired memberships (limit up to DirectoryMaxMembershipLimit).
type DirectoryMemberships interface {
	// MembersPage lists the members of a group in user id order (names: LoadUsers on the page's user ids).
	MembersPage(ctx context.Context, groupID uuid.UUID, p PageRequest) (Page[GroupMembership], error)
	// UserGroupsPage lists the groups of a user in group id order.
	UserGroupsPage(ctx context.Context, userID uuid.UUID, p PageRequest) (Page[GroupMembership], error)
	// HasMember answers one pair (false for unknown ids). To filter many rows, page the members instead.
	HasMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error)
}

// Directory groups the readers. Isolated and trusted plugins get them (the trusted ones answered from core.* with the
// same statements); the fields are nil for core components and plain modules (they read core.* with SQL; see the
// guide): check Available before use when the code may run there.
type Directory struct {
	Users       DirectoryUsers
	Groups      DirectoryGroups
	Memberships DirectoryMemberships
}

// Available reports whether the directory is wired (a plugin).
func (d Directory) Available() bool { return d.Users != nil && d.Groups != nil && d.Memberships != nil }

// BatchLoad is the "enrichment two-step" loader (plan v2 §4.3): it drops duplicate and zero keys, splits the rest
// into chunks of at most chunk keys (<= 0: DirectoryMaxBatch) and merges what fetch returns, one call per chunk,
// never one per key. It stops at the first error or when ctx is done.
func BatchLoad[K comparable, V any](ctx context.Context, keys []K, chunk int,
	fetch func(context.Context, []K) (map[K]V, error)) (map[K]V, error) {
	if chunk <= 0 {
		chunk = DirectoryMaxBatch
	}
	var zero K
	seen := make(map[K]struct{}, len(keys))
	uniq := make([]K, 0, len(keys))
	for _, k := range keys {
		if _, dup := seen[k]; dup || k == zero {
			continue
		}
		seen[k] = struct{}{}
		uniq = append(uniq, k)
	}
	out := make(map[K]V, len(uniq))
	for i := 0; i < len(uniq); i += chunk {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		part, err := fetch(ctx, uniq[i:min(i+chunk, len(uniq))])
		if err != nil {
			return out, err
		}
		for k, v := range part {
			out[k] = v
		}
	}
	return out, nil
}

// LoadUsers reads any number of users by id in chunks of DirectoryMaxBatch (one query per chunk).
func LoadUsers(ctx context.Context, u DirectoryUsers, ids []uuid.UUID) (map[uuid.UUID]DirectoryUser, error) {
	if u == nil {
		return nil, errDirectoryUnavailable
	}
	return BatchLoad(ctx, ids, DirectoryMaxBatch, u.GetMany)
}

// LoadGroups reads any number of groups by id in chunks of DirectoryMaxBatch.
func LoadGroups(ctx context.Context, g DirectoryGroups, ids []uuid.UUID) (map[uuid.UUID]DirectoryGroup, error) {
	if g == nil {
		return nil, errDirectoryUnavailable
	}
	return BatchLoad(ctx, ids, DirectoryMaxBatch, g.GetMany)
}

// UserNames returns the display name of each id that has a user (LoadUsers).
func UserNames(ctx context.Context, u DirectoryUsers, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	users, err := LoadUsers(ctx, u, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(users))
	for id, x := range users {
		out[id] = x.Name
	}
	return out, nil
}

var errDirectoryUnavailable = fmt.Errorf("directory not available (plugins only): %w", ErrUnavailable)

// ---- system statistics without an actor (plan v2 §4.4, core_api.stats_audit_range / stats_logins_range) ----

// Statistic ranges: UTC days, [From, To).
const (
	StatsDefaultDays = 30
	StatsMaxDays     = 366
)

// StatsRange is a range of UTC days [From, To). Both zero: the last StatsDefaultDays days up to and including today.
// Only From: StatsDefaultDays days from From. Only To: StatsDefaultDays days before To. From is truncated to its UTC
// day; a To with a time of day is rounded up to the next UTC midnight (that day is included).
type StatsRange struct {
	From, To time.Time
}

// Resolve returns the UTC days [from, to) of r at now, or ErrInvalidArgument for an empty, reversed or longer than
// StatsMaxDays range.
func (r StatsRange) Resolve(now time.Time) (from, to time.Time, err error) {
	day := func(t time.Time) time.Time {
		t = t.UTC()
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	ceil := func(t time.Time) time.Time {
		d := day(t)
		if !d.Equal(t) {
			d = d.AddDate(0, 0, 1)
		}
		return d
	}
	switch {
	case r.From.IsZero() && r.To.IsZero():
		to = day(now).AddDate(0, 0, 1)
		from = to.AddDate(0, 0, -StatsDefaultDays)
	case r.To.IsZero():
		from = day(r.From)
		to = from.AddDate(0, 0, StatsDefaultDays)
	case r.From.IsZero():
		to = ceil(r.To)
		from = to.AddDate(0, 0, -StatsDefaultDays)
	default:
		from, to = day(r.From), ceil(r.To)
	}
	if !from.Before(to) || to.Sub(from) > StatsMaxDays*24*time.Hour {
		return time.Time{}, time.Time{}, fmt.Errorf("stats range [%s, %s) must hold 1 to %d days: %w",
			from.Format(time.DateOnly), to.Format(time.DateOnly), StatsMaxDays, ErrInvalidArgument)
	}
	return from, to, nil
}

// AuditDayCount is a bucket of core_api.stats_audit_range (buckets of fewer than 5 events are dropped by SQL).
type AuditDayCount struct {
	Day    time.Time // UTC midnight
	Module string
	Action string
	Result string
	N      int64
}

// LoginDayCount is a bucket of core_api.stats_logins_range (result: success | failure).
type LoginDayCount struct {
	Day    time.Time
	Result string
	N      int64
}

// CoreStats reads system-wide statistics for code without a viewer (jobs, stored computations). Numbers shown to a
// person go through Deps.Datasets with the request's actor instead (docs/en/guides/reporting.md §3). Needs the approved
// core_read stats_audit_daily / stats_logins_daily and an active plugin; nil outside isolated plugins (the
// functions refuse a core role).
//
// Experimental: may change or be removed in a MINOR release (docs/vi/guides/public-api.md, section Experimental).
type CoreStats interface {
	AuditRange(ctx context.Context, r StatsRange) ([]AuditDayCount, error)
	LoginsRange(ctx context.Context, r StatsRange) ([]LoginDayCount, error)
}
