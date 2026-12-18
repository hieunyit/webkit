package module

import (
	"errors"
	"io"
	"time"
)

// Workspace is a plugin's private scratch space (Deps.Workspace, plan v2 A5): one directory per plugin on the
// application host, mode 0700, with a byte quota, a time to live and a periodic cleanup. Use it for what a plugin
// needs on disk for a while (an export being built, an import being unpacked, a file a library wants to re-open).
// Anything that must survive belongs in Deps.Storage.
//
// Names are slash-separated paths relative to the workspace root, without a leading "/", ".." or empty segments;
// anything else is ErrWorkspacePath. The core resolves them inside an os.Root, so a symlink or a path trick cannot
// leave the directory either. Writes go through the Workspace only (no random access, no truncate of an open file):
// every byte is counted before it is written, a write past the quota is ErrWorkspaceQuota and writes nothing.
//
// A file is deleted once its last write is older than the TTL (default 1 hour; swept every 10 minutes), and the
// whole directory when the plugin is disabled or uninstalled. After that every call returns ErrWorkspaceClosed.
// A plugin that is not active cannot use it either.
//
// os.MkdirTemp stays available to plugin code (libraries rely on it, plan v2 A5); the Workspace is the recommended
// choice for new plugins because it is counted, expires and is removed with the plugin. In-process code can still
// write elsewhere on disk: a hard disk limit for all plugin code needs the operating system or container.
type Workspace interface {
	// Create makes (or truncates) the file name and returns a writer for it. Parent directories are created.
	Create(name string) (io.WriteCloser, error)
	// Append opens name for appending, creating it when missing.
	Append(name string) (io.WriteCloser, error)
	// Open opens name for reading (ErrNotFound when missing). The caller closes it.
	Open(name string) (io.ReadCloser, error)
	// Stat describes name (ErrNotFound when missing).
	Stat(name string) (WorkspaceEntry, error)
	// List returns the entries of directory dir ("" or "." = the root), ordered by name.
	List(dir string) ([]WorkspaceEntry, error)
	// MkdirAll creates dir and its parents.
	MkdirAll(dir string) error
	// Remove deletes a file or a directory with everything under it; a missing name is not an error.
	Remove(name string) error
	// Usage returns the bytes in use and the quota.
	Usage() WorkspaceUsage
}

// WorkspaceEntry describes a file or directory of a Workspace.
type WorkspaceEntry struct {
	Name    string // path relative to the root, slash-separated
	Size    int64
	IsDir   bool
	ModTime time.Time
}

// WorkspaceUsage is the current size and quota of a Workspace.
type WorkspaceUsage struct {
	Bytes int64
	Quota int64
}

var (
	// ErrWorkspacePath is a name that is empty, absolute, contains ".." or "\", or resolves outside the workspace.
	ErrWorkspacePath = errors.New("workspace: invalid path")
	// ErrWorkspaceQuota is a write that would take the workspace past its quota; nothing of it is written.
	ErrWorkspaceQuota = errors.New("workspace: quota exceeded")
	// ErrWorkspaceClosed is a call on a workspace that was removed (plugin disabled or uninstalled) or whose plugin
	// is not active.
	ErrWorkspaceClosed = errors.New("workspace: closed")
)
