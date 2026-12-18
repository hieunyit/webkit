package moduletest

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/workspace"
	"github.com/hieunyit/webkit/go/module"
)

// WorkspaceOptions tunes NewWorkspace; zero fields take the production defaults (256 MB, 1 hour).
type WorkspaceOptions struct {
	Quota        int64
	MaxFileBytes int64
	TTL          time.Duration
	// Now is the clock Sweep uses; default the clock of the Kit, or time.Now.
	Now func() time.Time
}

// Workspace is the real per-plugin workspace of the core (same quota, path and symlink rules) on a t.TempDir, plus
// Sweep to run the TTL cleanup with a clock you control. It needs no database.
type Workspace struct {
	module.Workspace
	m   *workspace.Manager
	now func() time.Time
	dir string
}

// NewWorkspace returns a Workspace rooted in t.TempDir(), removed with the test.
func NewWorkspace(t testing.TB, o WorkspaceOptions) *Workspace {
	t.Helper()
	if o.Now == nil {
		o.Now = time.Now
	}
	dir := filepath.Join(t.TempDir(), "workspaces")
	m, err := workspace.New(workspace.Config{Dir: dir, Quota: o.Quota, MaxFileBytes: o.MaxFileBytes, TTL: o.TTL, Now: o.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return &Workspace{Workspace: m.For("plugin"), m: m, now: o.Now, dir: m.Path("plugin")}
}

// Sweep removes the files whose last write is older than the TTL at the clock's now and returns how many entries it
// removed. A test moves its clock past the TTL and calls Sweep instead of waiting.
func (w *Workspace) Sweep() (int, error) { return w.m.Sweep(w.now()) }

// Dir is the directory on disk (to set a file's modification time with os.Chtimes in a TTL test).
func (w *Workspace) Dir() string { return w.dir }
