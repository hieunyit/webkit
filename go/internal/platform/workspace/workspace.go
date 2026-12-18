// Package workspace implements module.Workspace (Deps.Workspace, plan v2 A5): a private directory per plugin under one
// base directory, mode 0700, with a byte quota counted on every write, a TTL on files and a periodic sweep. Every
// path is resolved inside an os.Root, so ".." and symlinks cannot leave the plugin's directory.
//
// The quota is enforced for the writes that go through module.Workspace. Plugin code runs in-process and can still
// call the os package: a hard disk limit for it needs the operating system or the container (docs/guides/plugins.md).
package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// Defaults of plan v2 A5.
const (
	DefaultQuota    = 256 << 20
	DefaultTTL      = time.Hour
	DefaultInterval = 10 * time.Minute
)

var idRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

// Config configures a Manager. Zero fields take the defaults above.
type Config struct {
	Dir          string        // base directory (created 0700); default <os.TempDir()>/webkit-plugin-workspaces
	Quota        int64         // bytes per plugin
	MaxFileBytes int64         // largest single file, 0 = the quota
	TTL          time.Duration // a file is removed when its last write is older than this
	Interval     time.Duration // sweep period of Run
	Now          func() time.Time
	// Active reports whether plugin id may use its workspace (nil = always). A plugin that is not active gets
	// module.ErrWorkspaceClosed and its directory is removed by the next Sweep or Purge.
	Active func(id string) bool
	// Known reports whether a directory found on disk belongs to an installed plugin (nil = every id that is Active).
	// Sweep removes the directory of every id that is not known (an uninstalled plugin, a leftover of a previous run).
	Known func(id string) bool
	Log   *slog.Logger
	// NewTicker makes the sweep ticker of Run (tests inject a channel; default time.NewTicker).
	NewTicker func(d time.Duration) (<-chan time.Time, func())
}

// Manager owns the per-plugin workspaces.
type Manager struct {
	cfg  Config
	mu   sync.Mutex
	base *os.Root
	by   map[string]*space
}

// New returns a Manager; the base directory is created lazily on first use.
func New(cfg Config) *Manager {
	if cfg.Dir == "" {
		cfg.Dir = filepath.Join(os.TempDir(), "webkit-plugin-workspaces")
	}
	if cfg.Quota <= 0 {
		cfg.Quota = DefaultQuota
	}
	if cfg.MaxFileBytes <= 0 || cfg.MaxFileBytes > cfg.Quota {
		cfg.MaxFileBytes = cfg.Quota
	}
	if cfg.TTL <= 0 {
		cfg.TTL = DefaultTTL
	}
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cfg.NewTicker == nil {
		cfg.NewTicker = func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		}
	}
	return &Manager{cfg: cfg, by: map[string]*space{}}
}

// For returns the workspace of plugin id (the same value for the same id).
func (m *Manager) For(id string) module.Workspace {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.by[id]
	if s == nil {
		s = &space{m: m, id: id}
		m.by[id] = s
	}
	return s
}

func (m *Manager) baseRoot() (*os.Root, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base != nil {
		return m.base, nil
	}
	if err := os.MkdirAll(m.cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(m.cfg.Dir)
	if err != nil {
		return nil, err
	}
	if err := r.Chmod(".", 0o700); err != nil { // a directory left by an older run or created under a loose umask
		_ = r.Close()
		return nil, err
	}
	m.base = r
	return r, nil
}

func (m *Manager) active(id string) bool { return m.cfg.Active == nil || m.cfg.Active(id) }

func (m *Manager) known(id string) bool {
	if m.cfg.Known != nil {
		return m.cfg.Known(id)
	}
	return m.active(id)
}

// Purge removes the directory of plugin id and closes the files opened on it (plugin disabled or uninstalled).
func (m *Manager) Purge(id string) error {
	if !idRe.MatchString(id) {
		return nil
	}
	m.mu.Lock()
	s := m.by[id]
	m.mu.Unlock()
	base, err := m.baseRoot()
	if err != nil {
		return err
	}
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.reset()
	}
	if _, err := base.Lstat(id); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return base.RemoveAll(id)
}

// Sweep removes files whose last write is older than the TTL (and the directories it empties), then the directory
// of every plugin that is not active, and of every directory on disk that is not a known plugin. It returns the
// number of files and directories removed. now is the injected clock reading (Run passes cfg.Now()).
func (m *Manager) Sweep(now time.Time) (int, error) {
	base, err := m.baseRoot()
	if err != nil {
		return 0, err
	}
	ents, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, e := range ents {
		id := e.Name()
		if !idRe.MatchString(id) || !e.IsDir() || !m.known(id) || !m.active(id) {
			if err := m.removeDir(base, id); err != nil {
				errs = append(errs, err)
			} else {
				n++
			}
			continue
		}
		c, err := m.space(id).expire(now)
		n += c
		if err != nil {
			errs = append(errs, err)
		}
	}
	return n, errors.Join(errs...)
}

func (m *Manager) removeDir(base *os.Root, id string) error {
	m.mu.Lock()
	s := m.by[id]
	m.mu.Unlock()
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.reset()
	}
	return base.RemoveAll(id)
}

func (m *Manager) space(id string) *space { return m.For(id).(*space) }

// Run sweeps every cfg.Interval until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	tick, stop := m.cfg.NewTicker(m.cfg.Interval)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			if n, err := m.Sweep(m.cfg.Now()); err != nil {
				m.cfg.Log.Warn("plugin workspace sweep", "removed", n, "err", err)
			}
		}
	}
}

// Close releases the open directory handles (files stay on disk until the next sweep).
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base == nil {
		return nil
	}
	err := m.base.Close()
	m.base = nil
	return err
}

// space is the workspace of one plugin.
type space struct {
	m  *Manager
	id string

	mu   sync.Mutex
	root *os.Root // nil until first use and after a purge
	gen  uint64   // bumped by reset: files opened before it refuse writes
	used int64
}

// reset forgets the open root and the usage (callers hold s.mu).
func (s *space) reset() {
	if s.root != nil {
		_ = s.root.Close()
		s.root = nil
	}
	s.used = 0
	s.gen++
}

// open returns the plugin's root, creating it (0700) and counting what is already there (callers hold s.mu).
func (s *space) open() (*os.Root, error) {
	if !idRe.MatchString(s.id) {
		return nil, fmt.Errorf("plugin id %q: %w", s.id, module.ErrWorkspacePath)
	}
	if !s.m.active(s.id) {
		return nil, module.ErrWorkspaceClosed
	}
	if s.root != nil {
		return s.root, nil
	}
	base, err := s.m.baseRoot()
	if err != nil {
		return nil, err
	}
	if err := base.Mkdir(s.id, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	r, err := base.OpenRoot(s.id)
	if err != nil {
		return nil, err
	}
	s.root, s.used = r, 0
	if err := s.recount(); err != nil {
		return nil, err
	}
	return r, nil
}

// recount sets used to the bytes of the regular files on disk (callers hold s.mu).
func (s *space) recount() error {
	var total int64
	err := fs.WalkDir(s.root.FS(), ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	s.used = total
	return err
}

// expire removes the files older than the TTL and the directories left empty.
func (s *space) expire(now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.open()
	if err != nil {
		return 0, nil // not active: removed by the caller's next pass
	}
	cutoff := now.Add(-s.m.cfg.TTL)
	var files, dirs []string
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.ModTime().Before(cutoff) {
			files = append(files, p)
		}
		return nil
	})
	n := 0
	for _, f := range files {
		if r.Remove(f) == nil {
			n++
		}
	}
	slices.Reverse(dirs) // deepest first; Remove only deletes the empty ones
	for _, d := range dirs {
		if r.Remove(d) == nil { // only an empty directory goes
			n++
		}
	}
	return n, errors.Join(err, s.recount())
}

// clean validates a workspace-relative name; allowRoot lets "" and "." mean the root.
func clean(name string, allowRoot bool) (string, error) {
	if allowRoot && (name == "" || name == ".") {
		return ".", nil
	}
	if name == "" || strings.ContainsAny(name, "\\\x00") || !fs.ValidPath(name) || name == "." {
		return "", fmt.Errorf("%q: %w", name, module.ErrWorkspacePath)
	}
	return name, nil
}

// mapErr turns os errors into the module errors.
func mapErr(name string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("workspace %q: %w", name, module.ErrNotFound)
	case strings.Contains(err.Error(), "escapes from parent") || strings.Contains(err.Error(), "path escapes"):
		return fmt.Errorf("%q: %w", name, module.ErrWorkspacePath)
	}
	return err
}

// with runs fn on the open root under the lock.
func (s *space) with(name string, allowRoot bool, fn func(r *os.Root, name string) error) error {
	name, err := clean(name, allowRoot)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.open()
	if err != nil {
		return err
	}
	return mapErr(name, fn(r, name))
}

func (s *space) Create(name string) (io.WriteCloser, error) { return s.writer(name, false) }
func (s *space) Append(name string) (io.WriteCloser, error) { return s.writer(name, true) }

func (s *space) writer(name string, appendMode bool) (io.WriteCloser, error) {
	var w *writer
	err := s.with(name, false, func(r *os.Root, name string) error {
		if dir := path.Dir(name); dir != "." {
			if err := r.MkdirAll(dir, 0o700); err != nil {
				return err
			}
		}
		var old int64
		if fi, err := r.Lstat(name); err == nil {
			if fi.IsDir() {
				return fmt.Errorf("%q is a directory: %w", name, module.ErrWorkspacePath)
			}
			if !appendMode {
				old = fi.Size()
			}
		}
		flag := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		if appendMode {
			flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		}
		f, err := r.OpenFile(name, flag, 0o600)
		if err != nil {
			return err
		}
		s.used -= old // truncated by O_TRUNC
		var size int64
		if appendMode {
			if fi, err := f.Stat(); err == nil {
				size = fi.Size()
			}
		}
		w = &writer{s: s, f: f, gen: s.gen, size: size}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return w, nil
}

// writer counts every byte against the quota before it reaches the file.
type writer struct {
	s      *space
	f      *os.File
	gen    uint64
	size   int64
	closed bool
}

func (w *writer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s := w.s
	s.mu.Lock()
	switch {
	case w.closed:
		s.mu.Unlock()
		return 0, os.ErrClosed
	case w.gen != s.gen || !s.m.active(s.id):
		s.mu.Unlock()
		return 0, module.ErrWorkspaceClosed
	case s.used+int64(len(p)) > s.m.cfg.Quota || w.size+int64(len(p)) > s.m.cfg.MaxFileBytes:
		s.mu.Unlock()
		return 0, module.ErrWorkspaceQuota
	}
	s.used += int64(len(p))
	w.size += int64(len(p))
	s.mu.Unlock()
	n, err := w.f.Write(p)
	if n < len(p) { // give back what was not written
		s.mu.Lock()
		if w.gen == s.gen {
			s.used -= int64(len(p) - n)
		}
		w.size -= int64(len(p) - n)
		s.mu.Unlock()
	}
	return n, err
}

func (w *writer) Close() error {
	w.s.mu.Lock()
	w.closed = true
	w.s.mu.Unlock()
	return w.f.Close()
}

func (s *space) Open(name string) (io.ReadCloser, error) {
	var f *os.File
	err := s.with(name, false, func(r *os.Root, name string) error {
		var err error
		f, err = r.Open(name)
		if err == nil {
			if fi, e := f.Stat(); e != nil || fi.IsDir() {
				_ = f.Close()
				f = nil
				return fmt.Errorf("%q is a directory: %w", name, module.ErrWorkspacePath)
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

func entry(name string, fi fs.FileInfo) module.WorkspaceEntry {
	return module.WorkspaceEntry{Name: name, Size: fi.Size(), IsDir: fi.IsDir(), ModTime: fi.ModTime()}
}

func (s *space) Stat(name string) (module.WorkspaceEntry, error) {
	var e module.WorkspaceEntry
	err := s.with(name, true, func(r *os.Root, name string) error {
		fi, err := r.Stat(name)
		if err == nil {
			e = entry(name, fi)
			if name == "." {
				e.Name = ""
			}
		}
		return err
	})
	return e, err
}

func (s *space) List(dir string) ([]module.WorkspaceEntry, error) {
	var out []module.WorkspaceEntry
	err := s.with(dir, true, func(r *os.Root, dir string) error {
		des, err := fs.ReadDir(r.FS(), dir)
		if err != nil {
			return err
		}
		for _, d := range des {
			fi, err := d.Info()
			if err != nil {
				continue
			}
			n := d.Name()
			if dir != "." {
				n = dir + "/" + n
			}
			out = append(out, entry(n, fi))
		}
		return nil
	})
	return out, err
}

func (s *space) MkdirAll(dir string) error {
	return s.with(dir, false, func(r *os.Root, dir string) error { return r.MkdirAll(dir, 0o700) })
}

func (s *space) Remove(name string) error {
	return s.with(name, false, func(r *os.Root, name string) error {
		if _, err := r.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err := r.RemoveAll(name); err != nil {
			return err
		}
		return s.recount()
	})
}

func (s *space) Usage() module.WorkspaceUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.open(); err != nil {
		return module.WorkspaceUsage{Quota: s.m.cfg.Quota}
	}
	return module.WorkspaceUsage{Bytes: s.used, Quota: s.m.cfg.Quota}
}
