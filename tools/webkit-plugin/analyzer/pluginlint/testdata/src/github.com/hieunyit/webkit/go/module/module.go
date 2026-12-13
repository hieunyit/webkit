// Package module is a stub of go/module (analyzer fixture).
package module

import "net/http"

type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
	StdClient() *http.Client
}

type Deps struct {
	Audit any
	HTTP  HTTPClient
}
