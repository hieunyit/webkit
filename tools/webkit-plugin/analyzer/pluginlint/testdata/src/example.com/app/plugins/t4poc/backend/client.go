package backend

import (
	"context"
	"encoding/json"
	"net/http"

	"golang.org/x/oauth2"

	"github.com/hieunyit/webkit/go/module"
)

// §3.1: the copy of Deps.HTTP without its transport.
func swap(d module.Deps) {
	c := d.HTTP.StdClient()
	c.Transport = nil // want `replacing the Transport of a net/http.Client is forbidden`
	p := &c.Transport // want `taking the address of the Transport of a net/http.Client is forbidden`
	*p = nil
	w := struct{ *http.Client }{c}
	w.Transport = nil                                     // want `replacing the Transport of a net/http.Client is forbidden`
	for _, c.Transport = range []http.RoundTripper{nil} { // want `replacing the Transport of a net/http.Client is forbidden`
	}
	cp := *c // want `dereferencing net/http.Client is forbidden`
	_ = cp
}

// §3.2: a zero client without naming it in a declaration or literal.
func named() (c http.Client) { return } // want `function signature with type net/http.Client is forbidden`

func zero[T any]() (t T) { return }

func fresh[T any](_ *T) *T { return new(T) }

type myClient http.Client // want `using net/http.Client as a value type is forbidden`

type aliasClient = http.Client // want `using net/http.Client as a value type is forbidden`

func generics(d module.Deps) {
	a := zero[http.Client]() // want `net/http.Client is forbidden`
	_ = a
	b := fresh(d.HTTP.StdClient()) // want `a type argument holding net/http.Client is forbidden`
	_ = b
	arr := [1]http.Client{} // want `using net/http.Client as a value type is forbidden`
	_ = arr
	_ = map[string]http.Client(nil)["x"] // want `using net/http.Client as a value type is forbidden`
	_ = (*http.Client)(new(myClient))
	_ = new(aliasClient) // want `constructing net/http.Client is forbidden`
}

// A decoder allocates the client.
func decode() (*http.Client, error) {
	var c *http.Client
	err := json.Unmarshal([]byte("{}"), &c) // want `decoding into net/http.Client is forbidden`
	var h struct{ C *http.Client }
	_ = json.Unmarshal([]byte(`{"C":{}}`), &h) // want `decoding into net/http.Client is forbidden`
	return c, err
}

// oauth2 ignores a value that is not a *http.Client and uses http.DefaultClient.
func oauth(ctx context.Context, d module.Deps) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, d.HTTP) // want `oauth2.HTTPClient needs a \*http.Client`
}
