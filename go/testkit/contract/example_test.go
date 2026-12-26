package contract_test

import (
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// ExampleMiddleware shows the wiring inside a test; it is compiled but not run.
func ExampleMiddleware() {
	inTest := func(t *testing.T) {
		app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t, "../api/items.openapi.yaml"))
		_ = app // then Use(...), Build and send requests to app.Handler()
	}
	_ = inTest
}
