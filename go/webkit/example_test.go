package webkit_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/webkit"
)

type hello struct{ module.Base }

func (hello) Name() string { return "hello" }

func (hello) Routes(r module.Router) {
	r.GET("/hello", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, module.Authenticated())
}

// ExampleNew builds an app without a database and calls it in process. A real program runs
// webkit.New(webkit.MustLoadConfig()).Use(hello{}).Run().
func ExampleNew() {
	previous := slog.Default()
	defer slog.SetDefault(previous) // New replaces the default logger

	app := webkit.New(&config.Config{}).Use(hello{})
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := app.Build(context.Background()); err != nil {
		panic(err)
	}
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/hello", nil))
	fmt.Println(w.Code) // no actor in the request
	// Output: 401
}
