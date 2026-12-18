package workspace_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/workspace"
	"github.com/hieunyit/webkit/go/module"
)

type clock struct{ t time.Time }

func (c *clock) Now() time.Time { return c.t }

func newMgr(t *testing.T, cfg workspace.Config) (*workspace.Manager, string, *clock) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ws")
	ck := &clock{t: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)}
	cfg.Dir, cfg.Now = dir, ck.Now
	m, err := workspace.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m, m.Path(""), ck
}

func write(t *testing.T, w module.Workspace, name, body string) {
	t.Helper()
	f, err := w.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(f, body); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestA5_ModesRoundTripAndPerPluginDir(t *testing.T) {
	m, dir, _ := newMgr(t, workspace.Config{})
	a, b := m.For("alpha"), m.For("beta")
	write(t, a, "out/report.csv", "x,y\n")
	r, err := a.Open("out/report.csv")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	_ = r.Close()
	if string(got) != "x,y\n" {
		t.Fatalf("read %q", got)
	}
	if _, err := b.Open("out/report.csv"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("beta must not see alpha's file: %v", err)
	}
	for _, p := range []string{dir, filepath.Join(dir, "alpha"), filepath.Join(dir, "alpha", "out")} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v mode %v, want 0700", p, err, fi.Mode().Perm())
		}
	}
	fi, _ := os.Stat(filepath.Join(dir, "alpha", "out", "report.csv"))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestA5_PathTraversalAndSymlinkEscapeRefused(t *testing.T) {
	m, dir, _ := newMgr(t, workspace.Config{})
	w := m.For("alpha")
	write(t, w, "ok.txt", "1")
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("top"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "../x", "a/../../x", "/etc/passwd", "a//b", "a/./b", `a\b`, "a\x00b", "."} {
		if _, err := w.Create(name); !errors.Is(err, module.ErrWorkspacePath) {
			t.Errorf("Create(%q) = %v, want ErrWorkspacePath", name, err)
		}
		if _, err := w.Open(name); !errors.Is(err, module.ErrWorkspacePath) {
			t.Errorf("Open(%q) = %v, want ErrWorkspacePath", name, err)
		}
	}
	// A symlink planted inside the directory that points outside is refused by every call.
	if err := os.Symlink(secret, filepath.Join(dir, "alpha", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(dir, "alpha", "dirlink")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("link"); !errors.Is(err, module.ErrWorkspacePath) {
		t.Errorf("Open(symlink out) = %v, want ErrWorkspacePath", err)
	}
	if _, err := w.Create("dirlink/pwn"); !errors.Is(err, module.ErrWorkspacePath) {
		t.Errorf("Create(through dir symlink) = %v, want ErrWorkspacePath", err)
	}
	if _, err := w.Append("link"); err == nil {
		t.Error("Append through a symlink that leaves the workspace must fail")
	}
	if b, _ := os.ReadFile(secret); string(b) != "top" {
		t.Fatalf("file outside the workspace changed: %q", b)
	}
}

func TestA5_QuotaCountsCreateAppendTruncateAndConcurrentFiles(t *testing.T) {
	m, dir, _ := newMgr(t, workspace.Config{Quota: 10})
	w := m.For("alpha")
	f1, _ := w.Create("a")
	f2, _ := w.Create("b")
	if _, err := f1.Write([]byte("123456")); err != nil {
		t.Fatal(err)
	}
	if n, err := f2.Write([]byte("12345")); !errors.Is(err, module.ErrWorkspaceQuota) || n != 0 {
		t.Fatalf("second file must be refused whole: n=%d err=%v", n, err)
	}
	if _, err := f2.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	_ = f1.Close()
	_ = f2.Close()
	if u := w.Usage(); u.Bytes != 10 || u.Quota != 10 {
		t.Fatalf("usage %+v", u)
	}
	ap, _ := w.Append("a")
	if _, err := ap.Write([]byte("x")); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("append past quota: %v", err)
	}
	_ = ap.Close()
	// Truncating (Create over an existing file) gives its bytes back.
	write(t, w, "a", "12")
	if u := w.Usage(); u.Bytes != 6 {
		t.Fatalf("after truncate usage %+v, want 6", u)
	}
	if err := w.Remove("b"); err != nil {
		t.Fatal(err)
	}
	if u := w.Usage(); u.Bytes != 2 {
		t.Fatalf("after remove usage %+v, want 2", u)
	}
	// A restart (new Manager over the same directory) counts what is on disk.
	top := filepath.Dir(filepath.Dir(dir)) // <Dir>/webkit-workspaces/default
	m2, err := workspace.New(workspace.Config{Dir: top, Quota: 10})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m2.Close() }()
	if u := m2.For("alpha").Usage(); u.Bytes != 2 {
		t.Fatalf("recount %+v", u)
	}
}

func TestA5_MaxFileBytes(t *testing.T) {
	m, _, _ := newMgr(t, workspace.Config{Quota: 100, MaxFileBytes: 4})
	f, _ := m.For("alpha").Create("a")
	if _, err := f.Write([]byte("12345")); !errors.Is(err, module.ErrWorkspaceQuota) {
		t.Fatalf("file over max_file_bytes: %v", err)
	}
	_ = f.Close()
}

func TestA5_SweepTTLWithInjectedClock(t *testing.T) {
	m, dir, ck := newMgr(t, workspace.Config{TTL: time.Hour})
	w := m.For("alpha")
	write(t, w, "old/a.txt", "1")
	write(t, w, "new.txt", "22")
	old := ck.t.Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "alpha", "old", "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	fresh := ck.t.Add(-59 * time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "alpha", "new.txt"), fresh, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sweep(ck.t); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Stat("old/a.txt"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("expired file must be gone: %v", err)
	}
	if _, err := w.Stat("old"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("emptied directory must be gone: %v", err)
	}
	if _, err := w.Stat("new.txt"); err != nil {
		t.Fatalf("fresh file removed: %v", err)
	}
	if u := w.Usage(); u.Bytes != 2 {
		t.Fatalf("usage after sweep %+v", u)
	}
	ck.t = ck.t.Add(2 * time.Hour) // the clock moves, nothing is touched until the next sweep
	if _, err := w.Stat("new.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sweep(ck.t); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Stat("new.txt"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("after the TTL: %v", err)
	}
}

func TestA5_RunSweepsOnEveryTick(t *testing.T) {
	tick := make(chan time.Time)
	var m *workspace.Manager
	var dir string
	var ck *clock
	m, dir, ck = newMgr(t, workspace.Config{TTL: time.Hour, NewTicker: func(d time.Duration) (<-chan time.Time, func()) {
		if d != workspace.DefaultInterval {
			t.Errorf("interval %v, want the 10 minute default", d)
		}
		return tick, func() {}
	}})
	write(t, m.For("alpha"), "a", "1")
	old := ck.t.Add(-3 * time.Hour)
	_ = os.Chtimes(filepath.Join(dir, "alpha", "a"), old, old)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	tick <- ck.t // unbuffered: returns once Run took the tick
	tick <- ck.t // the second send returns only after the first sweep finished
	cancel()
	<-done
	if _, err := os.Stat(filepath.Join(dir, "alpha", "a")); !os.IsNotExist(err) {
		t.Fatalf("Run did not sweep: %v", err)
	}
}

func TestA5_DisableUninstallAndLeftoversRemoved(t *testing.T) {
	active := map[string]bool{"alpha": true, "beta": true}
	m, dir, ck := newMgr(t, workspace.Config{Active: func(id string) bool { return active[id] },
		Known: func(id string) bool { return id == "alpha" || id == "beta" }})
	a, b := m.For("alpha"), m.For("beta")
	write(t, a, "a", "1")
	write(t, b, "b", "1")
	open, _ := a.Append("log")
	if err := os.MkdirAll(filepath.Join(dir, "ghost"), 0o700); err != nil { // uninstalled plugin left a directory
		t.Fatal(err)
	}
	active["alpha"] = false // disable
	if _, err := a.Create("c"); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("disabled plugin: %v", err)
	}
	if _, err := open.Write([]byte("z")); !errors.Is(err, module.ErrWorkspaceClosed) {
		t.Fatalf("open writer of a disabled plugin: %v", err)
	}
	if _, err := m.Sweep(ck.t); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alpha", "ghost"} {
		if _, err := os.Stat(filepath.Join(dir, id)); !os.IsNotExist(err) {
			t.Errorf("%s directory must be removed: %v", id, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "beta", "b")); err != nil {
		t.Errorf("active plugin's file removed: %v", err)
	}
	// Explicit purge (Refresh calls it on disable), then re-enabling starts from an empty directory.
	if err := m.Purge("beta"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "beta")); !os.IsNotExist(err) {
		t.Errorf("Purge left the directory: %v", err)
	}
	active["alpha"] = true
	if es, err := a.List(""); err != nil || len(es) != 0 {
		t.Fatalf("re-enabled workspace: %v %v", es, err)
	}
	if u := a.Usage(); u.Bytes != 0 {
		t.Fatalf("usage after re-enable %+v", u)
	}
}

func TestA5_ListStatRemoveMkdir(t *testing.T) {
	m, _, _ := newMgr(t, workspace.Config{})
	w := m.For("alpha")
	if err := w.MkdirAll("d/e"); err != nil {
		t.Fatal(err)
	}
	write(t, w, "d/z", "abc")
	write(t, w, "d/a", "")
	es, err := w.List("d")
	if err != nil || len(es) != 3 || es[0].Name != "d/a" || es[2].Name != "d/z" || es[1].IsDir != true {
		t.Fatalf("list %+v %v", es, err)
	}
	if e, err := w.Stat("d/z"); err != nil || e.Size != 3 {
		t.Fatalf("stat %+v %v", e, err)
	}
	if _, err := w.Open("d"); !errors.Is(err, module.ErrWorkspacePath) {
		t.Fatalf("open dir: %v", err)
	}
	if err := w.Remove("d"); err != nil {
		t.Fatal(err)
	}
	if err := w.Remove("d"); err != nil {
		t.Fatalf("removing a missing name must not fail: %v", err)
	}
	if u := w.Usage(); u.Bytes != 0 {
		t.Fatalf("usage %+v", u)
	}
	if _, err := w.Create(strings.Repeat("a", 10) + "/"); err == nil {
		t.Fatal("trailing slash must be refused")
	}
}

func TestA5_InvalidPluginIDRefused(t *testing.T) {
	m, _, _ := newMgr(t, workspace.Config{})
	if _, err := m.For("../evil").Create("a"); !errors.Is(err, module.ErrWorkspacePath) {
		t.Fatalf("%v", err)
	}
}
