package moduletest

import (
	"net/http"
	"net/url"
	"sync"

	"github.com/hieunyit/webkit/go/module"
)

// Integrations is a module.Integrations for tests. Declare the ids the manifest names in capabilities.integrations
// and Approve the ones whose policy an administrator approved: an approved id hands out the client you give it (for
// example NewHTTPClient(httptest.Server.Client()), a local server needs no real policy); a declared but unapproved id
// hands out a client whose every request fails with module.ErrIntegrationUnavailable (wrapped in *url.Error), as the
// core transport does; an undeclared id is module.ErrIntegrationNotDeclared. The real policy rules (hosts, ports,
// CIDRs, redirects, credentials) are the core's and are tested there (TestA4_*), not here.
type Integrations struct {
	mu       sync.Mutex
	declared map[string]bool
	approved map[string]module.HTTPClient
}

// NewIntegrations returns an Integrations with no id declared.
func NewIntegrations() *Integrations {
	return &Integrations{declared: map[string]bool{}, approved: map[string]module.HTTPClient{}}
}

// Declare adds ids as declared in the manifest, not yet approved.
func (i *Integrations) Declare(ids ...string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, id := range ids {
		i.declared[id] = true
	}
}

// Approve declares id and makes it answer with client (nil: a client over http.DefaultTransport, for a local test
// server).
func (i *Integrations) Approve(id string, client module.HTTPClient) {
	if client == nil {
		client = module.NewHTTPClient(&http.Client{})
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.declared[id] = true
	i.approved[id] = client
}

// Unapprove withdraws the approval of id (it stays declared).
func (i *Integrations) Unapprove(id string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	delete(i.approved, id)
}

// Client implements module.Integrations.
func (i *Integrations) Client(id string) (module.HTTPClient, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.declared[id] {
		return nil, module.ErrIntegrationNotDeclared
	}
	if c, ok := i.approved[id]; ok {
		return c, nil
	}
	return module.NewHTTPClient(&http.Client{Transport: unavailable{}}), nil
}

type unavailable struct{}

func (unavailable) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &url.Error{Op: r.Method, URL: r.URL.String(), Err: module.ErrIntegrationUnavailable}
}
