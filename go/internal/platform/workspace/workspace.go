// Package workspace implements module.Workspace (Deps.Workspace, plan v2 A5): a private directory per plugin, mode 0700,
// with a byte quota counted on every write, a TTL on files and a periodic sweep. Every path is resolved inside an
// os.Root, so ".." and symlinks cannot leave the plugin's directory.
//
// Layout (R-01): the operator's directory (Config.Dir) holds only ManagedDir; ManagedDir holds one directory per
// deployment, which carries the ownership marker MarkerFile and holds one directory per plugin:
//
//	<Dir>/webkit-workspaces/<deployment>/.webkit-workspace
//	<Dir>/webkit-workspaces/<deployment>/<plugin id>/...
//
// New refuses a Dir that is not empty and has no ManagedDir, and a deployment directory that is not empty and has no
// marker. Cleanup (Sweep, Purge) only ever removes a real directory (never a symlink) named like a plugin id inside
// the marked deployment directory: other files, other deployments and anything outside are never touched.
//
// The quota is enforced for the writes that go through module.Workspace of one Manager. Plugin code runs in-process
// and can still call the os package: a hard disk limit for it needs the operating system or the container
// (docs/en/guides/plugins.md).
package workspace

import (
	"bytes"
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
	DefaultQuota      = 256 << 20
	DefaultTTL        = time.Hour
	DefaultInterval   = 10 * time.Minute
	DefaultDeployment = "default"
	// ManagedDir is the only entry webkit creates in Config.Dir.
	ManagedDir = "webkit-workspaces"
	// MarkerFile marks a deployment directory as created by webkit; cleanup refuses a directory without it.
	MarkerFile = ".webkit-workspace"
)

var (
	idRe         = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	deploymentRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,62}$`)
	markerBody   = []byte("webkit plugin workspace v1\n")
	// ErrNotOwned is returned by New for a directory that holds data webkit did not create.
	ErrNotOwned = errors.New("workspace: directory is not empty and was not created by webkit")
	// testAfterReserve runs between the quota reservation and the file write (tests only).
	testAfterReserve func()
)

// Config configures a Manager. Zero fields take the defaults above.
type Config struct {
	Dir string // operator's directory (created 0700); default <os.TempDir()>/webkit-plugin-workspaces
	// Deployment names this deployment's directory under Dir/webkit-workspaces (lowercase letters, digits, "_", "-",
	// "."; default "default"). Several deployments may share one Dir: each cleans only its own directory.
	Deployment   string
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

// Manager owns the per-plugin workspaces of one deployment.
type Manager struct {
	cfg    Config
	path   string // <Dir>/webkit-workspaces/<deployment>
	mu     sync.Mutex
	base   *os.Root // the deployment directory; nil after Close
	closed bool
	by     map[string]*space
}

// New checks the ownership of cfg.Dir, creates the deployment directory and its marker and returns the Manager. It
// returns an error wrapping ErrNotOwned when Dir (or the deployment directory) holds data webkit did not create: the
// app refuses to start rather than risk deleting it.
func New(cfg Config) (*Manager, error) {
	if cfg.Dir == "" {
		cfg.Dir = filepath.Join(os.TempDir(), "webkit-plugin-workspaces")
	}
	if cfg.Deployment == "" {
		cfg.Deployment = DefaultDeployment
	}
	if !deploymentRe.MatchString(cfg.Deployment) {
		return nil, fmt.Errorf("workspace: deployment %q: use lowercase letters, digits, \"_\", \"-\", \".\"", cfg.Deployment)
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
	base, err := openOwned(cfg.Dir, cfg.Deployment)
	if err != nil {
		return nil, err
	}
	return &Manager{cfg: cfg, path: filepath.Join(cfg.Dir, ManagedDir, cfg.Deployment), base: base,
		by: map[string]*space{}}, nil
}

// openOwned opens <dir>/webkit-workspaces/<deployment>, creating what is missing, and refuses data it does not own.
// Every step below dir goes through os.Root and Lstat, so a symlink is never followed.
func openOwned(dir, deployment string) (*os.Root, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("workspace: plugins.workspace.dir: %w", err)
	}
	top, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("workspace: plugins.workspace.dir: %w", err)
	}
	defer func() { _ = top.Close() }()
	managed, err := ownedDir(top, ManagedDir, false)
	if err != nil {
		return nil, fmt.Errorf("plugins.workspace.dir %s: %w; point it at an empty directory used only by webkit", dir, err)
	}
	defer func() { _ = managed.Close() }()
	r, err := ownedDir(managed, deployment, true)
	if err != nil {
		return nil, fmt.Errorf("plugins.workspace.dir %s: deployment directory %s/%s: %w", dir, ManagedDir, deployment, err)
	}
	return r, nil
}

// ownedDir opens the child directory name of parent, creating it (0700) when parent is empty or the child exists
// already. With marked, the child must carry MarkerFile; an empty child is adopted (another instance may have just
// created it). Without marked, a parent that is not empty and has no such child is refused.
func ownedDir(parent *os.Root, name string, marked bool) (*os.Root, error) {
	fi, err := parent.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !marked {
			ents, err := fs.ReadDir(parent.FS(), ".")
			if err != nil {
				return nil, err
			}
			for _, e := range ents {
				if e.Name() != name { // name itself: created by another instance since the Lstat
					return nil, ErrNotOwned
				}
			}
		}
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if fi, err = parent.Lstat(name); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is not a directory: %w", name, ErrNotOwned)
	}
	r, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	if marked {
		if err := claim(r); err != nil {
			_ = r.Close()
			return nil, err
		}
		if err := r.Chmod(".", 0o700); err != nil { // created under a loose umask or by an older run
			_ = r.Close()
			return nil, err
		}
	}
	return r, nil
}

// claim checks the marker of a deployment directory, writing it when the directory is empty. A directory holding
// only a marker another instance is writing right now (a prefix of the content) is ours as well.
func claim(r *os.Root) error {
	if ok, err := hasMarker(r); ok || (err != nil && !errors.Is(err, ErrNotOwned)) {
		return err
	}
	ents, err := fs.ReadDir(r.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.Name() != MarkerFile {
			return ErrNotOwned
		}
	}
	if len(ents) == 0 {
		f, err := r.OpenFile(MarkerFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		switch {
		case errors.Is(err, fs.ErrExist): // another instance won the create
		case err != nil:
			return err
		default:
			_, werr := f.Write(markerBody)
			return errors.Join(werr, f.Close())
		}
	}
	b, err := readMarker(r)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(markerBody, b) {
		return ErrNotOwned
	}
	return nil
}

// hasMarker reports whether r holds a regular MarkerFile with the expected content (a symlink does not count).
func hasMarker(r *os.Root) (bool, error) {
	b, err := readMarker(r)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case !bytes.Equal(b, markerBody):
		return false, ErrNotOwned
	}
	return true, nil
}

// readMarker reads MarkerFile when it is a small regular file; anything else is ErrNotOwned.
func readMarker(r *os.Root) ([]byte, error) {
	fi, err := r.Lstat(MarkerFile)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > int64(len(markerBody)) {
		return nil, ErrNotOwned
	}
	f, err := r.OpenFile(MarkerFile, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, int64(len(markerBody))+1))
}

// DeploymentID turns a name (app.name) into a Config.Deployment: lowercase, runs of other characters become "-",
// at most 63 characters; DefaultDeployment when nothing is left.
func DeploymentID(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	id := strings.TrimRight(b.String(), "-.")
	if len(id) > 63 {
		id = strings.TrimRight(id[:63], "-.")
	}
	if !deploymentRe.MatchString(id) {
		return DefaultDeployment
	}
	return id
}

// Path is the directory of plugin id on disk (tests set modification times with os.Chtimes).
func (m *Manager) Path(id string) string { return filepath.Join(m.path, id) }

// For returns the workspace of plugin id (the same value for the same id).
func (m *Manager) For(id string) module.Workspace {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.by[id]
	if s == nil {
		s = &space{m: m, id: id, files: map[string]*fileUse{}}
		m.by[id] = s
	}
	return s
}

func (m *Manager) baseRoot() (*os.Root, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, module.ErrWorkspaceClosed
	}
	return m.base, nil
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
	base, err := m.baseRoot()
	if err != nil {
		return err
	}
	return m.removeDir(base, id)
}

// Sweep removes files whose last write is older than the TTL (and the directories it empties), then the directory
// of every plugin that is not active, and of every directory on disk that is not a known plugin. Only real
// directories named like a plugin id are considered: the marker, other files, symlinks and other names are left
// alone. It returns the number of files and directories removed. now is the injected clock reading (Run passes
// cfg.Now()).
func (m *Manager) Sweep(now time.Time) (int, error) {
	base, err := m.baseRoot()
	if err != nil {
		return 0, err
	}
	if ok, err := hasMarker(base); err != nil || !ok { // the directory was replaced under us: touch nothing
		return 0, errors.Join(err, ErrNotOwned)
	}
	ents, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, e := range ents {
		id := e.Name()
		if !idRe.MatchString(id) || !e.Type().IsDir() { // DirEntry types come from lstat: a symlink is not a dir
			continue
		}
		if !m.known(id) || !m.active(id) {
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

// removeDir removes the plugin directory id of base when it is a real directory (os.Root.RemoveAll never follows a
// symlink below it either).
func (m *Manager) removeDir(base *os.Root, id string) error {
	m.mu.Lock()
	s := m.by[id]
	m.mu.Unlock()
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.reset()
	}
	fi, err := base.Lstat(id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return nil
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
			if n, err := m.Sweep(m.cfg.Now()); err != nil && !errors.Is(err, module.ErrWorkspaceClosed) {
				m.cfg.Log.Warn("plugin workspace sweep", "count", n, "err", err)
			}
		}
	}
}

// Close releases every open directory handle, the plugins' and the deployment's (files stay on disk until the next
// sweep of a later run). Every call after Close returns module.ErrWorkspaceClosed, and writers opened before it
// refuse further writes.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	spaces := make([]*space, 0, len(m.by))
	for _, s := range m.by {
		spaces = append(spaces, s)
	}
	m.mu.Unlock()
	for _, s := range spaces { // lock order is s.mu then m.mu (open calls baseRoot): never hold m.mu here
		s.mu.Lock()
		s.reset()
		s.mu.Unlock()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	err := m.base.Close()
	m.base = nil
	return err
}

// space is the workspace of one plugin.
type space struct {
	m  *Manager
	id string

	mu    sync.Mutex
	root  *os.Root // nil until first use and after a purge
	gen   uint64   // bumped by reset: files opened before it refuse writes
	used  int64
	files map[string]*fileUse // files open for writing, by name
}

// fileUse is the shared state of the writers open on one file. size is an upper bound of the file's size: every
// byte is reserved before it is written, so in-flight writes, truncation by another writer and concurrent appenders
// are all counted (W2).
type fileUse struct {
	name    string
	size    int64
	writers int
	gone    bool // removed while open: further writes would land in an unlinked file nobody counts
}

// reset forgets the open root, the usage and the open files (callers hold s.mu).
func (s *space) reset() {
	if s.root != nil {
		_ = s.root.Close()
		s.root = nil
	}
	for _, fu := range s.files {
		fu.gone = true
	}
	s.files = map[string]*fileUse{}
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
	if fi, err := base.Lstat(s.id); err != nil || !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return nil, errors.Join(err, fmt.Errorf("plugin id %q is not a directory: %w", s.id, module.ErrWorkspacePath))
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

// recount sets used to the bytes of the regular files on disk, taking for a file open for writing its reserved size
// when that is larger (bytes reserved but not yet written must stay counted) (callers hold s.mu).
func (s *space) recount() error {
	var total int64
	err := fs.WalkDir(s.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			var size int64
			if fi, err := d.Info(); err == nil {
				size = fi.Size()
			}
			if fu := s.files[p]; fu != nil && fu.size > size {
				size = fu.size
			}
			total += size
		}
		return nil
	})
	s.used = total
	return err
}

// forget marks the open files at name or below it as removed (callers hold s.mu).
func (s *space) forget(name string) {
	for p, fu := range s.files {
		if name == "." || p == name || strings.HasPrefix(p, name+"/") {
			fu.gone = true
			delete(s.files, p)
		}
	}
}

// expire removes the files older than the TTL (except files open for writing) and the directories left empty.
func (s *space) expire(now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.open()
	if err != nil {
		return 0, nil // not active or closed: removed by the caller's next pass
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
		if s.files[p] != nil {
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
		var disk int64
		if fi, err := r.Lstat(name); err == nil {
			if fi.IsDir() {
				return fmt.Errorf("%q is a directory: %w", name, module.ErrWorkspacePath)
			}
			disk = fi.Size()
		}
		flag := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		if appendMode {
			flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		}
		f, err := r.OpenFile(name, flag, 0o600)
		if err != nil {
			return err
		}
		fu := s.files[name]
		if fu == nil {
			fu = &fileUse{name: name, size: disk}
			s.files[name] = fu
		}
		fu.size = max(fu.size, disk)
		if !appendMode { // truncated by O_TRUNC: give its bytes back; other writers keep their offsets
			s.used -= fu.size
			fu.size = 0
		}
		fu.writers++
		w = &writer{s: s, f: f, fu: fu, gen: s.gen, appendMode: appendMode}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return w, nil
}

// writer counts every byte against the quota before it reaches the file. The reservation is the growth of the
// file's end (fileUse.size): an appender ends at the current end, a Create writer at its own offset.
type writer struct {
	s          *space
	f          *os.File
	fu         *fileUse
	gen        uint64
	off        int64 // offset of a Create writer (an appender always writes at the end)
	appendMode bool
	closed     bool
}

func (w *writer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s, fu, k := w.s, w.fu, int64(len(p))
	s.mu.Lock()
	switch {
	case w.closed:
		s.mu.Unlock()
		return 0, os.ErrClosed
	case w.gen != s.gen || fu.gone || !s.m.active(s.id):
		s.mu.Unlock()
		return 0, module.ErrWorkspaceClosed
	}
	end := w.off + k
	if w.appendMode {
		end = fu.size + k
	}
	grow := max(end-fu.size, 0)
	if s.used+grow > s.m.cfg.Quota || max(end, fu.size) > s.m.cfg.MaxFileBytes {
		s.mu.Unlock()
		return 0, module.ErrWorkspaceQuota
	}
	s.used += grow
	fu.size += grow
	w.off = end
	s.mu.Unlock()
	if testAfterReserve != nil {
		testAfterReserve()
	}
	n, err := w.f.Write(p)
	if short := k - int64(n); short > 0 { // give back what was not written, if no one reserved past it since
		s.mu.Lock()
		w.off -= short
		if w.gen == s.gen && !fu.gone && fu.size == end {
			back := min(short, grow)
			fu.size -= back
			s.used -= back
		}
		s.mu.Unlock()
	}
	return n, err
}

func (w *writer) Close() error {
	s := w.s
	s.mu.Lock()
	if !w.closed {
		w.closed = true
		w.fu.writers--
		if w.fu.writers == 0 && s.files[w.fu.name] == w.fu {
			delete(s.files, w.fu.name)
		}
	}
	s.mu.Unlock()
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
		s.forget(name)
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
