package workspace_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/workspace"
	"github.com/hieunyit/webkit/go/module"
)

func mustNew(t *testing.T, cfg workspace.Config) *workspace.Manager {
	t.Helper()
	m, err := workspace.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func mustExist(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s must survive: %v", p, err)
		}
	}
}

// W1: Sweep and Purge only remove real plugin directories inside the marked deployment directory.
func TestR01_W1_CleanupTouchesOnlyOwnedPluginDirs(t *testing.T) {
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, dir, ck := newMgr(t, workspace.Config{Known: func(id string) bool { return id == "alpha" }})
	write(t, m.For("alpha"), "a", "1")
	for _, d := range []string{"Backups", "ghost"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"notes.txt", "gamma"} { // gamma: a plugin-like name that is a file
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sweep(ck.t); err != nil {
		t.Fatal(err)
	}
	if err := m.Purge("linked"); err != nil {
		t.Fatal(err)
	}
	if err := m.Purge("gamma"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, keep, filepath.Join(dir, "notes.txt"), filepath.Join(dir, "gamma"), filepath.Join(dir, "Backups"),
		filepath.Join(dir, "linked"), filepath.Join(dir, workspace.MarkerFile), filepath.Join(dir, "alpha", "a"))
	if _, err := os.Stat(filepath.Join(dir, "ghost")); !os.IsNotExist(err) { // an unknown plugin's directory goes
		t.Errorf("ghost: %v", err)
	}
	// The marker vanished (the directory was replaced under us): touch nothing.
	if err := os.Remove(filepath.Join(dir, workspace.MarkerFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "ghost2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sweep(ck.t); !errors.Is(err, workspace.ErrNotOwned) {
		t.Fatalf("sweep without marker: %v", err)
	}
	mustExist(t, filepath.Join(dir, "ghost2"))
}

// W1: New refuses a directory holding data webkit did not create, and leaves it as it was.
func TestR01_W1_RefusesForeignDir(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"foreign file": func(t *testing.T, dir string) {
			_ = os.WriteFile(filepath.Join(dir, "data.db"), []byte("x"), 0o600)
		},
		"managed dir is a symlink": func(t *testing.T, dir string) {
			_ = os.Symlink(t.TempDir(), filepath.Join(dir, workspace.ManagedDir))
		},
		"deployment dir without marker": func(t *testing.T, dir string) {
			_ = os.MkdirAll(filepath.Join(dir, workspace.ManagedDir, "default", "alpha"), 0o700)
		},
		"deployment dir is a symlink": func(t *testing.T, dir string) {
			_ = os.MkdirAll(filepath.Join(dir, workspace.ManagedDir), 0o700)
			_ = os.Symlink(t.TempDir(), filepath.Join(dir, workspace.ManagedDir, "default"))
		},
		"marker with other content": func(t *testing.T, dir string) {
			d := filepath.Join(dir, workspace.ManagedDir, "default")
			_ = os.MkdirAll(d, 0o700)
			_ = os.WriteFile(filepath.Join(d, workspace.MarkerFile), []byte("not ours\n"), 0o600)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setup(t, dir)
			before, _ := os.ReadDir(dir)
			if m, err := workspace.New(workspace.Config{Dir: dir}); !errors.Is(err, workspace.ErrNotOwned) {
				if m != nil {
					_ = m.Close()
				}
				t.Fatalf("want ErrNotOwned, got %v", err)
			}
			if after, _ := os.ReadDir(dir); len(after) != len(before) {
				t.Fatalf("refused dir changed: %v -> %v", before, after)
			}
		})
	}
	if _, err := workspace.New(workspace.Config{Dir: t.TempDir(), Deployment: "../x"}); err == nil {
		t.Fatal("invalid deployment accepted")
	}
	// Empty and missing directories are fine; a restart finds its own marker.
	dir := filepath.Join(t.TempDir(), "new")
	_ = mustNew(t, workspace.Config{Dir: dir}).Close()
	mustNew(t, workspace.Config{Dir: dir})
}

// W1: several deployments (and several instances of one) share one Dir without deleting each other's files.
func TestR01_W1_InstancesShareDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	var wg sync.WaitGroup
	ms := make([]*workspace.Manager, 4)
	errs := make([]error, 4)
	for i := range ms { // two deployments, two instances each, starting at the same time
		wg.Add(1)
		go func() {
			defer wg.Done()
			ms[i], errs[i] = workspace.New(workspace.Config{Dir: dir, Deployment: fmt.Sprintf("dep%d", i%2),
				Known: func(id string) bool { return id == "alpha" }})
		}()
	}
	wg.Wait()
	for i, m := range ms {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		t.Cleanup(func() { _ = m.Close() })
	}
	write(t, ms[0].For("alpha"), "a", "0")
	write(t, ms[1].For("alpha"), "a", "1")
	if err := os.MkdirAll(ms[1].Path("beta"), 0o700); err != nil { // dep1's unknown leftover
		t.Fatal(err)
	}
	for _, m := range ms {
		if _, err := m.Sweep(now); err != nil {
			t.Fatal(err)
		}
	}
	if err := ms[0].Purge("alpha"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(ms[1].Path("alpha"), "a"))
	if _, err := os.Stat(ms[0].Path("alpha")); !os.IsNotExist(err) {
		t.Fatalf("purge of dep0: %v", err)
	}
	if _, err := os.Stat(ms[1].Path("beta")); !os.IsNotExist(err) {
		t.Fatalf("dep1 leftover: %v", err)
	}
	if workspace.DeploymentID("My App (prod)") != "my-app-prod" || workspace.DeploymentID("") != workspace.DefaultDeployment {
		t.Fatal("DeploymentID")
	}
}

func diskBytes(t *testing.T, dir string) int64 {
	t.Helper()
	var n int64
	_ = filepath.Walk(dir, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// W2: a Create over a file another writer still writes does not free bytes that writer then adds again.
func TestR01_W2_TruncateUnderOpenWriter(t *testing.T) {
	m, dir, _ := newMgr(t, workspace.Config{Quota: 150})
	w := m.For("alpha")
	a, _ := w.Create("f")
	if _, err := a.Write(make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	write(t, w, "f", "") // truncates; a keeps its offset 100
	if _, err := a.Write(make([]byte, 40)); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	g, _ := w.Create("g")
	if _, err := g.Write(make([]byte, 100)); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("write past quota accepted: %v (disk %d)", err, diskBytes(t, filepath.Join(dir, "alpha")))
	}
	_ = g.Close()
	if d, u := diskBytes(t, filepath.Join(dir, "alpha")), w.Usage().Bytes; d > 150 || u != d {
		t.Fatalf("disk %d usage %d", d, u)
	}
}

// W2: two appenders on one file share its size for max_file_bytes.
func TestR01_W2_ConcurrentAppendersMaxFile(t *testing.T) {
	m, dir, _ := newMgr(t, workspace.Config{Quota: 100, MaxFileBytes: 4})
	w := m.For("alpha")
	p, _ := w.Append("g")
	q, _ := w.Append("g")
	if _, err := p.Write([]byte("123")); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Write([]byte("456")); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("file past max_file_bytes: %v", err)
	}
	_ = p.Close()
	_ = q.Close()
	if d := diskBytes(t, filepath.Join(dir, "alpha")); d != 3 {
		t.Fatalf("disk %d", d)
	}
}

// W2: a sweep (recount) while bytes are reserved but not yet written keeps them counted.
func TestR01_W2_SweepDuringInFlightWrite(t *testing.T) {
	m, dir, ck := newMgr(t, workspace.Config{Quota: 100})
	w := m.For("alpha")
	a, _ := w.Create("a")
	workspace.SetAfterReserve(func() {
		workspace.SetAfterReserve(nil)
		if _, err := m.Sweep(ck.t); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() { workspace.SetAfterReserve(nil) })
	if _, err := a.Write(make([]byte, 60)); err != nil {
		t.Fatal(err)
	}
	b, _ := w.Create("b")
	if _, err := b.Write(make([]byte, 60)); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("in-flight bytes lost by the recount: %v (disk %d)", err, diskBytes(t, filepath.Join(dir, "alpha")))
	}
	_ = a.Close()
	_ = b.Close()
}

// W2: many goroutines writing, truncating, appending and removing never take the disk past the quota (-race).
func TestR01_W2_ConcurrentWritersStayUnderQuota(t *testing.T) {
	const quota = 4096
	m, dir, ck := newMgr(t, workspace.Config{Quota: quota})
	w := m.For("alpha")
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 97)
			for i := range 60 {
				name := fmt.Sprintf("f%d", (g+i)%3)
				open := w.Create
				if i%2 == 0 {
					open = w.Append
				}
				f, err := open(name)
				if err != nil {
					t.Error(err)
					return
				}
				for range 3 {
					if _, err := f.Write(buf); err != nil && !errors.Is(err, module.ErrWorkspaceQuota) &&
						!errors.Is(err, module.ErrWorkspaceClosed) {
						t.Error(err)
					}
				}
				_ = f.Close()
				switch i % 10 {
				case 7:
					_ = w.Remove(name)
				case 9:
					_, _ = m.Sweep(ck.t)
				}
			}
		}()
	}
	wg.Wait()
	if d, u := diskBytes(t, filepath.Join(dir, "alpha")), w.Usage().Bytes; d > quota || u < d {
		t.Fatalf("disk %d usage %d quota %d", d, u, quota)
	}
}

// W3: Close releases every plugin root, and the workspaces refuse work afterwards.
func TestR01_W3_CloseClosesChildRoots(t *testing.T) {
	m, _, ck := newMgr(t, workspace.Config{})
	a, b := m.For("alpha"), m.For("beta")
	write(t, a, "a", "1")
	write(t, b, "b", "1")
	open, _ := a.Append("log")
	var wg sync.WaitGroup
	for _, s := range []module.Workspace{a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.List("") }()
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if n := workspace.OpenRoots(m); n != 0 {
		t.Fatalf("%d plugin roots open after Close", n)
	}
	if _, err := open.Write([]byte("z")); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("writer after Close: %v", err)
	}
	_ = open.Close()
	if _, err := a.Open("a"); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("Open after Close: %v", err)
	}
	if _, err := m.For("gamma").Create("x"); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("new workspace after Close: %v", err)
	}
	if _, err := m.Sweep(ck.t); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("Sweep after Close: %v", err)
	}
	if n := workspace.OpenRoots(m); n != 0 {
		t.Fatalf("%d plugin roots reopened after Close", n)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	var _ io.Closer = open
}
