package module

import (
	"errors"
	"net/http"
	"testing"
)

type refuse struct{}

var errRefused = errors.New("refused by the allowlist")

func (refuse) RoundTrip(*http.Request) (*http.Response, error) { return nil, errRefused }

// TestT_4_DepsHTTPTransportIsFixed: EXTERNAL-7 §3.1. The PoC `d.HTTP.Transport = nil` no longer compiles; a plugin
// that clears the transport of a StdClient copy, or keeps the client the framework started from, changes nothing.
func TestT_4_DepsHTTPTransportIsFixed(t *testing.T) {
	src := &http.Client{Transport: refuse{}}
	d := Deps{HTTP: NewHTTPClient(src)}
	src.Transport = http.DefaultTransport
	c := d.HTTP.StdClient()
	if _, ok := c.Transport.(refuse); ok {
		t.Fatal("the enforcing transport is reachable from the copy")
	}
	if _, err := c.Get("http://127.0.0.1:1/"); !errors.Is(err, errRefused) {
		t.Fatalf("StdClient must keep the enforcing transport: %v", err)
	}
	c.Transport, c.CheckRedirect = nil, nil
	for name, call := range map[string]func() (*http.Response, error){
		"Do": func() (*http.Response, error) {
			req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:1/", nil)
			return d.HTTP.Do(req)
		},
		"Get":       func() (*http.Response, error) { return d.HTTP.Get("http://127.0.0.1:1/") },
		"Head":      func() (*http.Response, error) { return d.HTTP.Head("http://127.0.0.1:1/") },
		"Post":      func() (*http.Response, error) { return d.HTTP.Post("http://127.0.0.1:1/", "text/plain", nil) },
		"PostForm":  func() (*http.Response, error) { return d.HTTP.PostForm("http://127.0.0.1:1/", nil) },
		"StdClient": func() (*http.Response, error) { return d.HTTP.StdClient().Get("http://127.0.0.1:1/") },
	} {
		if _, err := call(); !errors.Is(err, errRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if NewHTTPClient(nil) != nil {
		t.Error("nil client")
	}
}
