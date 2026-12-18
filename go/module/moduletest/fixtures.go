package moduletest

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// Clock is a manual module.Clock: it only moves when you call Advance or Set.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// NewClock returns a Clock at t (zero: 2026-01-02 03:04:05 UTC).
func NewClock(t time.Time) *Clock {
	if t.IsZero() {
		t = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	}
	return &Clock{t: t}
}

// Now implements module.Clock.
func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

// Kit is a set of fakes for one plugin or module under test, wired to each other: the approval set (Capabilities)
// decides what Directory and Datasets allow, and Clock drives time everywhere. Take Deps() and pass it to Init.
// No database is needed: DB, Tx, Audit and the other SQL-backed fields stay nil, so a unit test of code that uses them
// belongs in go/testkit (real database, application lifecycle).
type Kit struct {
	Directory    *Directory
	Capabilities *Capabilities
	Datasets     *Datasets
	Workspace    *Workspace
	Clock        *Clock
	Stats        *CoreStats

	ctx context.Context
	wg  sync.WaitGroup
}

// New returns a Kit whose approval set holds the four directory views (users_directory, users_public, groups_public,
// group_members_public). Revoke what the case needs to be missing; Grant "datasets_read:<id>" for each dataset the
// code may query.
func New(t testing.TB) *Kit {
	t.Helper()
	clock := NewClock(time.Time{})
	caps := NewCapabilities(module.CapUsersDirectory, module.CapUsersPublic, module.CapGroupsPublic, module.CapGroupMembers)
	k := &Kit{Directory: NewDirectory(), Capabilities: caps, Datasets: NewDatasets(caps), Clock: clock,
		Workspace: NewWorkspace(t, WorkspaceOptions{Now: clock.Now}), Stats: &CoreStats{Now: clock.Now}}
	k.Directory.SetClock(clock.Now)
	k.Directory.SetCapabilities(caps.Has)
	k.Datasets.SetClock(clock.Now)
	var cancel context.CancelFunc
	k.ctx, cancel = context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); k.wg.Wait() })
	return k
}

// Deps returns the module.Deps of the fakes, a discarding logger, an empty config and a Go that runs fn in a goroutine
// (fn's ctx is cancelled and awaited when the test ends).
func (k *Kit) Deps() module.Deps {
	return module.Deps{
		Directory:    k.Directory.Directory(),
		Capabilities: k.Capabilities.Set(),
		Datasets:     k.Datasets,
		Workspace:    k.Workspace,
		CoreStats:    k.Stats,
		Clock:        k.Clock,
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config:       emptyConfig{},
		Go: func(_ string, fn func(context.Context)) {
			k.wg.Add(1)
			go func() { defer k.wg.Done(); fn(k.ctx) }()
		},
	}
}

type emptyConfig struct{}

func (emptyConfig) Decode(any) error             { return nil }
func (emptyConfig) String(_, def string) string  { return def }
func (emptyConfig) Bool(_ string, def bool) bool { return def }
func (emptyConfig) Int(_ string, def int) int    { return def }
