package moduletest

// PR-10: in-memory fakes of the Deps.Directory / Deps.CoreStats SDK for plugin unit tests (no database): a Directory
// with the matching, ordering, limits and errors of the core_api directory functions, and CoreStats.
//
//	dir := moduletest.NewDirectory()
//	an := dir.AddUser("Nguyễn Văn An")
//	deps := module.Deps{Directory: dir.Directory()}
//	dir.Deny("users_directory") // Search / Page now return a *module.PermissionError
//
// The real implementation is the plugin's own database role (docs/en/guides/core-api/directory.md); the fake follows
// the same contract, except that it never touches SQL.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"github.com/hieunyit/webkit/go/module"
)

// FoldName is the key core.name_fold computes: Unicode NFD, combining marks U+0300-U+036F removed, Đ/đ -> d, lower
// case, every run of blanks, tabs and line breaks one space, outer blanks trimmed (D3: names and queries alike).
func FoldName(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case r >= 0x300 && r <= 0x36f:
			continue
		case r == 'Đ' || r == 'đ':
			r = 'd'
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Trim(foldSpaces.ReplaceAllString(b.String(), " "), " ")
}

var (
	foldSpaces = regexp.MustCompile(`[ \t\n\r\f\v]+`)
	uuidRe     = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Directory is an in-memory module.Directory. Every view is granted until Deny; it is safe for concurrent use.
type Directory struct {
	mu      sync.Mutex
	users   map[uuid.UUID]module.DirectoryUser
	groups  map[uuid.UUID]module.DirectoryGroup
	members map[[2]uuid.UUID]bool // {group, user}
	denied  map[string]bool
	fail    error
	calls   int
	clock   func() time.Time
	gate    func(capability string) bool // approval set (SetCapabilities); nil = every view granted
}

// NewDirectory returns an empty directory.
func NewDirectory() *Directory {
	return &Directory{users: map[uuid.UUID]module.DirectoryUser{}, groups: map[uuid.UUID]module.DirectoryGroup{},
		members: map[[2]uuid.UUID]bool{}, denied: map[string]bool{}, clock: time.Now}
}

// Directory returns the readers to put in module.Deps.Directory.
func (d *Directory) Directory() module.Directory {
	return module.Directory{Users: fakeUsers{d}, Groups: fakeGroups{d}, Memberships: fakeMembers{d}}
}

// Capabilities returns the set to put in module.Deps.Capabilities: it holds every directory view that is not denied
// (Deny / Allow change the answer at once).
func (d *Directory) Capabilities() module.CapabilitySet {
	return module.NewCapabilitySet(func(c string) bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		view, ok := strings.CutPrefix(c, "core_read:")
		return ok && !d.isDenied(view)
	})
}

// SetClock sets the time AddUser stamps on created_at (default time.Now).
func (d *Directory) SetClock(now func() time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clock = now
}

// SetCapabilities makes the directory follow an approval set: a view whose "core_read:<view>" capability has(...)
// reports false is refused with a *module.PermissionError, as for a plugin without the approved capability. Deny still
// applies on top. moduletest.New wires its Capabilities this way.
func (d *Directory) SetCapabilities(has func(capability string) bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gate = has
}

// isDenied reports whether the view is refused (callers hold d.mu).
func (d *Directory) isDenied(view string) bool {
	return d.denied[view] || (d.gate != nil && !d.gate("core_read:"+view))
}

// AddUser adds an active user with a new id.
func (d *Directory) AddUser(name string) module.DirectoryUser {
	u := module.DirectoryUser{ID: uuid.New(), Name: name, Status: "active", CreatedAt: d.clock().UTC()}
	d.PutUser(u)
	return u
}

// PutUser adds or replaces a user.
func (d *Directory) PutUser(u module.DirectoryUser) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.users[u.ID] = u
}

// AddGroup adds a group with a new id (source "local").
func (d *Directory) AddGroup(name string) module.DirectoryGroup {
	g := module.DirectoryGroup{ID: uuid.New(), Name: name, Source: "local"}
	d.PutGroup(g)
	return g
}

// PutGroup adds or replaces a group.
func (d *Directory) PutGroup(g module.DirectoryGroup) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.groups[g.ID] = g
}

// AddMember adds a (non-expired) membership.
func (d *Directory) AddMember(groupID, userID uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.members[[2]uuid.UUID{groupID, userID}] = true
}

// RemoveMember removes a membership (as if it expired).
func (d *Directory) RemoveMember(groupID, userID uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.members, [2]uuid.UUID{groupID, userID})
}

// Deny removes core_read views (users_directory, users_public, groups_public, group_members_public): the calls that
// need them return a *module.PermissionError, as for a plugin without the approved capability.
func (d *Directory) Deny(views ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, v := range views {
		d.denied[v] = true
	}
}

// FailWith makes every later call return err (nil: back to normal), e.g. module.ErrUnavailable.
func (d *Directory) FailWith(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fail = err
}

// Calls is the number of calls answered so far (one per query the real implementation would run): assert batch
// loading instead of N+1.
func (d *Directory) Calls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

// begin counts the call and returns the error it must fail with (ctx, injected failure, missing view).
func (d *Directory) begin(ctx context.Context, views ...string) error {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("directory: %w: %w", module.ErrUnavailable, err)
		}
		return fmt.Errorf("directory: %w", err)
	}
	d.calls++
	if d.fail != nil {
		return d.fail
	}
	for _, v := range views {
		if !d.isDenied(v) {
			return nil
		}
	}
	return &module.PermissionError{Permission: "core_read:" + views[0]}
}

func invalid(msg string) error {
	return fmt.Errorf("directory: %s: %w", msg, module.ErrInvalidArgument)
}

func searchKey(q string) (string, error) {
	f := FoldName(q)
	if f == "" || len([]rune(f)) > 100 {
		return "", invalid("search text must have 1 to 100 characters")
	}
	return f, nil
}

func distinct(ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if id != uuid.Nil && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) > module.DirectoryMaxBatch {
		return nil, invalid(fmt.Sprintf("%d ids, at most %d per call", len(out), module.DirectoryMaxBatch))
	}
	return out, nil
}

// cursors: base64url("<kind>|<id>|<name>"), opaque like the real ones.
func cursor(kind string, id uuid.UUID, name string) module.Cursor {
	return module.Cursor(base64.RawURLEncoding.EncodeToString([]byte(kind + "|" + id.String() + "|" + name)))
}

func uncursor(c module.Cursor, kind string) (uuid.UUID, string, error) {
	if c == "" {
		return uuid.Nil, "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(string(c))
	parts := strings.SplitN(string(b), "|", 3)
	if err != nil || len(parts) != 3 || parts[0] != kind {
		return uuid.Nil, "", invalid("malformed cursor")
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return uuid.Nil, "", invalid("malformed cursor")
	}
	return id, parts[2], nil
}

type keyed struct {
	key string
	id  uuid.UUID
}

func less(a, b keyed) int {
	if c := strings.Compare(a.key, b.key); c != 0 {
		return c
	}
	return bytes.Compare(a.id[:], b.id[:])
}

// keysetPage sorts items by (folded name, id), keeps those after the cursor and cuts the page.
func keysetPage[T any](items []T, kind string, p module.PageRequest, key func(T) (uuid.UUID, string)) (module.Page[T], error) {
	afterID, afterName, err := uncursor(p.After, kind)
	if err != nil {
		return module.Page[T]{}, err
	}
	k := func(x T) keyed { id, n := key(x); return keyed{FoldName(n), id} }
	slices.SortFunc(items, func(a, b T) int { return less(k(a), k(b)) })
	n := module.ClampLimit(p.Limit, module.DirectoryMaxLimit)
	out := []T{}
	more := false // look-ahead (plan v2 B2): Next only when a row follows the page
	for _, x := range items {
		if afterID != uuid.Nil && less(k(x), keyed{FoldName(afterName), afterID}) <= 0 {
			continue
		}
		if len(out) == n {
			more = true
			break
		}
		out = append(out, x)
	}
	pg := module.Page[T]{Items: out}
	if more {
		id, name := key(out[n-1])
		pg.Next = cursor(kind, id, name)
	}
	return pg, nil
}

// ---- users ----

type fakeUsers struct{ d *Directory }

func (f fakeUsers) user(u module.DirectoryUser) module.DirectoryUser {
	if f.d.isDenied("users_directory") {
		u.CreatedAt = time.Time{} // read through users_public
	}
	return u
}

func (f fakeUsers) Get(ctx context.Context, id uuid.UUID) (module.DirectoryUser, error) {
	m, err := f.GetMany(ctx, []uuid.UUID{id})
	if err != nil {
		return module.DirectoryUser{}, err
	}
	u, ok := m[id]
	if !ok {
		return module.DirectoryUser{}, module.ErrNotFound
	}
	return u, nil
}

func (f fakeUsers) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]module.DirectoryUser, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if f.d.isDenied("users_directory") && f.d.isDenied("users_public") {
		f.d.calls++
		return nil, &module.PermissionError{Permission: "core_read:users_public"}
	}
	if err := f.d.begin(ctx, "users_directory", "users_public"); err != nil {
		return nil, err
	}
	ids, err := distinct(ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]module.DirectoryUser{}
	for _, id := range ids {
		if u, ok := f.d.users[id]; ok {
			out[id] = f.user(u)
		}
	}
	return out, nil
}

func (f fakeUsers) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "users_directory"); err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	if uuidRe.MatchString(strings.TrimSpace(q)) {
		var items []module.DirectoryUser
		if u, ok := f.d.users[uuid.MustParse(strings.TrimSpace(q))]; ok && p.After == "" {
			items = append(items, u)
		}
		return keysetPage(items, "u", module.PageRequest{Limit: p.Limit}, userKey)
	}
	t, err := searchKey(q)
	if err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	var items []module.DirectoryUser
	for _, u := range f.d.users {
		fn := FoldName(u.Name)
		// the name starts with the query, or one of its words does (B1; consecutive words for a multi-word query)
		if strings.HasPrefix(fn, t) || strings.Contains(fn, " "+t) {
			items = append(items, u)
		}
	}
	return keysetPage(items, "u", p, userKey)
}

func userKey(u module.DirectoryUser) (uuid.UUID, string) { return u.ID, u.Name }

func (f fakeUsers) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "users_directory"); err != nil {
		return module.Page[module.DirectoryUser]{}, err
	}
	items := make([]module.DirectoryUser, 0, len(f.d.users))
	for _, u := range f.d.users {
		items = append(items, u)
	}
	return keysetPage(items, "u", p, userKey)
}

// ---- groups ----

type fakeGroups struct{ d *Directory }

func groupKey(g module.DirectoryGroup) (uuid.UUID, string) { return g.ID, g.Name }

func (f fakeGroups) Get(ctx context.Context, id uuid.UUID) (module.DirectoryGroup, error) {
	m, err := f.GetMany(ctx, []uuid.UUID{id})
	if err != nil {
		return module.DirectoryGroup{}, err
	}
	g, ok := m[id]
	if !ok {
		return module.DirectoryGroup{}, module.ErrNotFound
	}
	return g, nil
}

func (f fakeGroups) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]module.DirectoryGroup, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "groups_public"); err != nil {
		return nil, err
	}
	ids, err := distinct(ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]module.DirectoryGroup{}
	for _, id := range ids {
		if g, ok := f.d.groups[id]; ok {
			out[id] = g
		}
	}
	return out, nil
}

func (f fakeGroups) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "groups_public"); err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	if uuidRe.MatchString(strings.TrimSpace(q)) {
		var items []module.DirectoryGroup
		if g, ok := f.d.groups[uuid.MustParse(strings.TrimSpace(q))]; ok && p.After == "" {
			items = append(items, g)
		}
		return keysetPage(items, "g", module.PageRequest{Limit: p.Limit}, groupKey)
	}
	t, err := searchKey(q)
	if err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	var items []module.DirectoryGroup
	for _, g := range f.d.groups {
		fn := FoldName(g.Name)
		if strings.HasPrefix(fn, t) || strings.Contains(fn, " "+t) {
			items = append(items, g)
		}
	}
	return keysetPage(items, "g", p, groupKey)
}

func (f fakeGroups) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "groups_public"); err != nil {
		return module.Page[module.DirectoryGroup]{}, err
	}
	items := make([]module.DirectoryGroup, 0, len(f.d.groups))
	for _, g := range f.d.groups {
		items = append(items, g)
	}
	return keysetPage(items, "g", p, groupKey)
}

// ---- memberships ----

type fakeMembers struct{ d *Directory }

func (f fakeMembers) page(ctx context.Context, kind string, p module.PageRequest, match func([2]uuid.UUID) bool,
	key func(module.GroupMembership) uuid.UUID) (module.Page[module.GroupMembership], error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "group_members_public"); err != nil {
		return module.Page[module.GroupMembership]{}, err
	}
	after, _, err := uncursor(p.After, kind)
	if err != nil {
		return module.Page[module.GroupMembership]{}, err
	}
	var all []module.GroupMembership
	for k := range f.d.members {
		m := module.GroupMembership{GroupID: k[0], UserID: k[1]}
		if id := key(m); match(k) && (after == uuid.Nil || bytes.Compare(id[:], after[:]) > 0) {
			all = append(all, m)
		}
	}
	slices.SortFunc(all, func(a, b module.GroupMembership) int { x, y := key(a), key(b); return bytes.Compare(x[:], y[:]) })
	n := module.ClampLimit(p.Limit, module.DirectoryMaxMembershipLimit)
	pg := module.Page[module.GroupMembership]{Items: all[:min(n, len(all))]}
	if len(all) > n {
		pg.Next = cursor(kind, key(pg.Items[n-1]), "")
	}
	return pg, nil
}

func (f fakeMembers) MembersPage(ctx context.Context, groupID uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return f.page(ctx, "m", p, func(k [2]uuid.UUID) bool { return k[0] == groupID },
		func(m module.GroupMembership) uuid.UUID { return m.UserID })
}

func (f fakeMembers) UserGroupsPage(ctx context.Context, userID uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return f.page(ctx, "n", p, func(k [2]uuid.UUID) bool { return k[1] == userID },
		func(m module.GroupMembership) uuid.UUID { return m.GroupID })
}

func (f fakeMembers) HasMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if err := f.d.begin(ctx, "group_members_public"); err != nil {
		return false, err
	}
	return f.d.members[[2]uuid.UUID{groupID, userID}], nil
}

// ---- statistics ----

// CoreStats is an in-memory module.CoreStats: it returns the buckets of Audit / Logins whose day is in the resolved
// range (module.StatsRange.Resolve at Now), ordered as given. Err, when set, is returned by every call.
type CoreStats struct {
	Audit  []module.AuditDayCount
	Logins []module.LoginDayCount
	Now    func() time.Time // default time.Now
	Err    error
}

func (s *CoreStats) resolve(r module.StatsRange) (time.Time, time.Time, error) {
	if s.Err != nil {
		return time.Time{}, time.Time{}, s.Err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return r.Resolve(now())
}

// AuditRange implements module.CoreStats.
func (s *CoreStats) AuditRange(_ context.Context, r module.StatsRange) ([]module.AuditDayCount, error) {
	from, to, err := s.resolve(r)
	if err != nil {
		return nil, err
	}
	out := []module.AuditDayCount{}
	for _, b := range s.Audit {
		if !b.Day.Before(from) && b.Day.Before(to) && b.N >= 5 {
			out = append(out, b)
		}
	}
	return out, nil
}

// LoginsRange implements module.CoreStats.
func (s *CoreStats) LoginsRange(_ context.Context, r module.StatsRange) ([]module.LoginDayCount, error) {
	from, to, err := s.resolve(r)
	if err != nil {
		return nil, err
	}
	out := []module.LoginDayCount{}
	for _, b := range s.Logins {
		if !b.Day.Before(from) && b.Day.Before(to) {
			out = append(out, b)
		}
	}
	return out, nil
}
