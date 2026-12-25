package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Outside dev an http issuer is refused before discovery sends any request.
func TestR4_HTTPIssuerRefusedBeforeDiscovery(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.NotFound(w, nil)
	}))
	defer srv.Close()
	rt := &runtime{p: Provider{Issuer: srv.URL}}
	if _, err := rt.connect(context.Background()); err == nil {
		t.Fatal("http issuer accepted")
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("discovery sent %d requests", n)
	}
}
