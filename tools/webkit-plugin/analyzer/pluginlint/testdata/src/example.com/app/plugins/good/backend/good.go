// Package backend is a well-behaved plugin: pgx types only, temp-dir files, net for parsing, no env.
package backend

import (
	"context"
	"embed"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Module struct {
	pool *pgxpool.Pool
	http *http.Client // injected Deps.HTTP
}

func (m *Module) Scan(rows pgx.Rows) bool { return rows.Next() }

func (m *Module) Fetch(ctx context.Context) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.example.com/x", nil)
	if err != nil {
		return nil, err
	}
	return m.http.Do(req)
}

func ParseIP(s string) net.IP { return net.ParseIP(s) }

func Export(data []byte) (string, error) {
	dir := filepath.Join(os.TempDir(), "export")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "out.csv")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return "", err
	}
	f, err := os.Create(filepath.Join(os.TempDir(), "x.csv"))
	if err != nil {
		return "", err
	}
	defer os.Remove(filepath.Join(os.TempDir(), "x.csv"))
	defer f.Close()
	_ = os.WriteFile(filepath.Join(os.TempDir(), "a.txt"), data, 0o600)
	return p, os.RemoveAll(dir)
}

//go:embed good.go
var static embed.FS

// Dynamic names go through os.Root (confines "..", absolute paths and symlinks to the temp dir); static files are
// embedded; links and renames stay inside the temp dir; Deps.HTTP is held by pointer.
func Safe(mux *http.ServeMux, name string, data []byte) error {
	dir := os.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Create(name)
	if err != nil {
		return err
	}
	_, _ = f.Write(data)
	_ = f.Close()
	_ = os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	_ = os.Symlink(filepath.Join(dir, "b"), filepath.Join(dir, "c"))
	_ = os.Chmod(filepath.Join(dir, "c"), 0o600)
	mux.Handle("/static/", http.FileServerFS(static))
	mux.Handle("/tmp/", http.FileServer(http.Dir(dir)))
	var c *http.Client
	_ = c
	type holder struct{ c *http.Client }
	_ = holder{}
	return nil
}
