package backend

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
)

var zeroClient http.Client // want `declaring a zero-value net/http.Client is forbidden`

var zeroDialer net.Dialer // want `declaring a zero-value net.Dialer is forbidden`

type embedsClient struct { // embedded: Embedded{}.Do(req) uses http.DefaultTransport
	http.Client // want `a struct field \(or embedded field\) of type net/http.Client is forbidden`
}

type holdsTransport struct {
	t http.Transport // want `a struct field \(or embedded field\) of type net/http.Transport is forbidden`
}

type nested struct {
	inner struct{ d net.Dialer } // want `a struct field \(or embedded field\) of type net.Dialer is forbidden` `a struct field \(or embedded field\) of type net.Dialer is forbidden`
}

func Net(ctx context.Context) {
	var tr http.Transport // want `declaring a zero-value net/http.Transport is forbidden`
	_ = tr
	var td tls.Dialer // want `declaring a zero-value crypto/tls.Dialer is forbidden`
	_ = td
	clients := make([]http.Client, 1) // want `make\(\) of net/http.Client is forbidden`
	_ = clients
	_, _ = net.DefaultResolver.LookupHost(ctx, "metadata.internal") // want `net.DefaultResolver is forbidden` `\(\*net.Resolver\).LookupHost is forbidden`
	r := net.DefaultResolver                                        // want `net.DefaultResolver is forbidden`
	_, _ = r.LookupIPAddr(ctx, "x")                                 // want `\(\*net.Resolver\).LookupIPAddr is forbidden`
	_ = embedsClient{}
	_ = holdsTransport{}
	_ = nested{}
}

func Serve(mux *http.ServeMux, root string) {
	mux.Handle("/files/", http.FileServer(http.Dir("/etc"))) // want `net/http.Dir on a host path is forbidden`
	mux.Handle("/data/", http.FileServer(http.Dir(root)))    // want `net/http.Dir on a host path is forbidden`
	var fs http.FileSystem = http.Dir("/var/run/secrets")    // want `net/http.Dir on a host path is forbidden`
	mux.Handle("/s/", http.FileServer(fs))
	mux.HandleFunc("/f", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "/proc/self/environ") // want `net/http.ServeFile outside the temp dir is forbidden`
	})
}
