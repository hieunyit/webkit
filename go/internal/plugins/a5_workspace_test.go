package plugins

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/hieunyit/webkit/go/internal/platform/workspace"
	"github.com/hieunyit/webkit/go/module"
)

// TestA5_SealedWorkspaceFollowsPluginState: Deps.Workspace of a plugin is its own directory, refused once the plugin is
// disabled, and purged when the cache refresh sees it inactive; a core component's Deps has none.
func TestA5_SealedWorkspaceFollowsPluginState(t *testing.T) {
	m := New(Config{}, nil)
	p, err := m.Register(&fakeMod{name: "wsp", manifest: `
id: wsp
name: {vi: x, en: x}
version: 1.0.0
`})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "ws")
	wm, err := workspace.New(workspace.Config{Dir: dir, Active: m.IsActivePlugin, Known: m.IsPlugin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wm.Close() })
	m.SetWorkspaces(wm)
	m.mu.Lock()
	m.rows = map[string]Row{p.ID: {ID: p.ID, Enabled: true, State: dbActive}}
	m.mu.Unlock()
	d := m.Seal(context.Background(), p.ID, module.Deps{}, nil)
	if d.Workspace == nil {
		t.Fatal("plugin Deps has no Workspace")
	}
	f, err := d.Workspace.Create("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(f, "hi"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	m.mu.Lock()
	m.rows[p.ID] = Row{ID: p.ID, Enabled: false, State: dbActive}
	m.mu.Unlock()
	if _, err := d.Workspace.Open("a.txt"); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("disabled plugin: %v", err)
	}
	m.purgeInactiveWorkspaces()
	m.mu.Lock()
	m.rows[p.ID] = Row{ID: p.ID, Enabled: true, State: dbActive}
	m.mu.Unlock()
	if es, err := d.Workspace.List(""); err != nil || len(es) != 0 {
		t.Fatalf("after disable and enable the workspace must be empty: %v %v", es, err)
	}
}
