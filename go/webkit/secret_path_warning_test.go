package webkit

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type arc4Mod struct{ module.Base }

func (arc4Mod) Name() string { return "arc4" }
func (arc4Mod) Permissions() []module.Permission {
	return []module.Permission{{Code: "arc4:write", Description: module.I18n{"vi": "Ghi", "en": "Write"}}}
}
func (arc4Mod) Routes(r module.Router) {
	h := func(http.ResponseWriter, *http.Request) {}
	req := module.Require("arc4:write")
	r.POST("/x/tokens", h, req)
	r.POST("/y/tokens", h, req, module.NoReplayStore())
	r.POST("/z/tokens", h, req, module.TransactionalReplay())
	r.GET("/w/tokens", h, req)
	r.POST("/arc4-items", h, req)
}

// TestARC4_04_WarnsForUndeclaredSecretPath: a POST route whose path used to be treated as secret-returning is named in
// a Warn at registration unless it says how its response is handled.
func TestARC4_04_WarnsForUndeclaredSecretPath(t *testing.T) {
	var buf bytes.Buffer
	app := New(&config.Config{}).Use(arc4Mod{}).SetDeps(func(d *module.Deps) { d.Authz = &t1Authz{} })
	app.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	if err := app.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	var warned []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "NoReplayStore") {
			warned = append(warned, line)
		}
	}
	if len(warned) != 1 {
		t.Fatalf("want one warning, got %q", warned)
	}
	for _, want := range []string{"level=WARN", "method=POST", "route=/api/v1/x/tokens", "module=arc4"} {
		if !strings.Contains(warned[0], want) {
			t.Errorf("warning lacks %q: %s", want, warned[0])
		}
	}
}
