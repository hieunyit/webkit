// Package backend holds supported patterns close to the t4poc bypasses: no finding.
package backend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/oauth2"

	"github.com/hieunyit/webkit/go/module"
)

type Module struct {
	d    module.Deps
	http *http.Client // a library client built from Deps.HTTP
}

func New(d module.Deps) *Module {
	c := d.HTTP.StdClient()
	c.Timeout = 5 * time.Second
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Module{d: d, http: c}
}

func (m *Module) OAuth(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, m.d.HTTP.StdClient())
}

func (m *Module) Fetch(ctx context.Context, into *struct{ Name string }) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.example.com/x", nil)
	if err != nil {
		return err
	}
	res, err := m.d.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(into)
}

// workDir assigns a named result and a variable declared first.
func workDir() (dir string, err error) {
	dir, err = os.MkdirTemp("", "x") // want `\[workspace/prefer-deps-workspace\]`
	if err != nil {
		return "", err
	}
	var out string
	out = filepath.Join(dir, "export", "out.csv")
	return dir, errors.Join(os.MkdirAll(filepath.Join(dir, "export"), 0o700), os.WriteFile(out, nil, 0o600))
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func first[T any](in []T) (t T) {
	for _, v := range in {
		return v
	}
	return t
}

func use(m *Module) *http.Client { return first([]*http.Client{m.http}) }
