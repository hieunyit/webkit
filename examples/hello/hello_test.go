package hello_test

import (
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/examples/hello"
	"github.com/hieunyit/webkit/go/testkit"
)

func TestHello_Permission(t *testing.T) {
	denied := testkit.New(t, testkit.Allow(), hello.Module())
	if w := denied.Do("GET", "/api/v1/hello", nil); w.Code != http.StatusForbidden {
		t.Fatalf("without greeting:read: got %d want 403", w.Code)
	}
	if w := denied.Do("GET", "/api/v1/hello", nil, testkit.Anon()); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: got %d want 401", w.Code)
	}
	ok := testkit.New(t, testkit.Allow("greeting:read"), hello.Module())
	w := ok.Do("GET", "/api/v1/hello", nil)
	if w.Code != http.StatusOK || w.JSON()["message"] != "hello" {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}
