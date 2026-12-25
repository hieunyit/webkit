package webkit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	platlog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// TestN2_OPS02_RouterLogsModule: every module route records its owning module into the access-log holder.
func TestN2_OPS02_RouterLogsModule(t *testing.T) {
	m := tm{name: "shop", setup: func(r module.Router) {
		r.GET("/carts", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, module.Public())
	}}
	var buf bytes.Buffer
	a := New(&config.Config{}).Use(m)
	a.Middleware(Middleware(middleware.AccessLog(platlog.New(&buf, "info")))) // as serve() installs it
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/carts", nil))
	if w.Code != 204 {
		t.Fatalf("status %d", w.Code)
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &line); err != nil {
		t.Fatalf("%v: %q", err, buf.String())
	}
	if line["module"] != "shop" || line["route"] != "/api/v1/carts" {
		t.Fatalf("line: %v", line)
	}
}
