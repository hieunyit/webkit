package testkit_test

import (
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
)

type pingModule struct{ module.Base }

func (pingModule) Name() string { return "ping" }

func (pingModule) Routes(r module.Router) {
	r.POST("/ping", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, module.Require("ping:write"))
}

// ExampleNew shows the body of a test; testkit needs a *testing.T, so it is compiled but not run.
func ExampleNew() {
	inTest := func(t *testing.T) {
		e := testkit.New(t, testkit.Allow(), pingModule{}) // the fake actor holds no permission
		w := e.Do(http.MethodPost, "/api/v1/ping", nil)
		if w.Code != http.StatusForbidden || w.ProblemCode() != "permission_denied" {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	}
	_ = inTest
}
