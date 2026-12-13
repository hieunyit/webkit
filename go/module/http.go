package module

import (
	"io"
	"net/http"
	"net/url"
)

// HTTPClient is the outbound client of a plugin (Deps.HTTP). It has the request methods of *http.Client but no
// fields: a plugin cannot swap the transport that enforces capabilities.egress, the private/metadata address block and
// the response size cap.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
	Get(url string) (*http.Response, error)
	Head(url string) (*http.Response, error)
	Post(url, contentType string, body io.Reader) (*http.Response, error)
	PostForm(url string, data url.Values) (*http.Response, error)
	// StdClient returns a new *http.Client with the same transport and limits, for libraries that need the concrete
	// type, e.g. context.WithValue(ctx, oauth2.HTTPClient, deps.HTTP.StdClient()). Every call returns its own copy:
	// changing it never affects Deps.HTTP or another caller. Do not replace its Transport (pluginlint refuses it):
	// the copy would lose the egress allowlist.
	StdClient() *http.Client
}

// NewHTTPClient returns an HTTPClient over a copy of c: later changes to c have no effect. The framework builds
// Deps.HTTP with it; tests use it to hand a plugin the client of an httptest server.
func NewHTTPClient(c *http.Client) HTTPClient {
	if c == nil {
		return nil
	}
	own := *c
	rt := own.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	own.Transport = roundTripFunc(rt.RoundTrip) // a func value: the transport itself is not reachable from a copy
	return httpClient{do: own.Do, std: func() *http.Client { cp := own; return &cp }}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// httpClient holds only closures, like every other field of a plugin's Deps (plugins.Manager.Seal).
type httpClient struct {
	do  func(*http.Request) (*http.Response, error)
	std func() *http.Client
}

func (h httpClient) Do(req *http.Request) (*http.Response, error) { return h.do(req) }
func (h httpClient) StdClient() *http.Client                      { return h.std() }
func (h httpClient) Get(u string) (*http.Response, error)         { return h.std().Get(u) }
func (h httpClient) Head(u string) (*http.Response, error)        { return h.std().Head(u) }

func (h httpClient) Post(u, contentType string, body io.Reader) (*http.Response, error) {
	return h.std().Post(u, contentType, body)
}

func (h httpClient) PostForm(u string, data url.Values) (*http.Response, error) {
	return h.std().PostForm(u, data)
}
