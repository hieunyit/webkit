// Package backend reproduces the PoC of PLUGIN-SECURITY-REVIEW C2 (P7): every escape must be reported.
package backend

import (
	"context"
	"debug/elf"    // want `import "debug/elf" is forbidden in plugins`
	"encoding/gob" // want `import "encoding/gob" is forbidden in plugins`
	"net"
	"net/http/httptest" // want `import "net/http/httptest" is forbidden in plugins`
	"net/http/httputil" // want `import "net/http/httputil" is forbidden in plugins`
	"net/url"
	"os"
	"reflect"       // want `import "reflect" is forbidden in plugins`
	"runtime/debug" // want `import "runtime/debug" is forbidden in plugins`

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config" // want `import "github.com/hieunyit/webkit/go/platform/config" is forbidden in plugins`
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/webkit" // want `import "github.com/hieunyit/webkit/go/webkit" is forbidden in plugins`
)

var (
	_ = debug.Stack
	_ = gob.NewDecoder
	_ = elf.Open
	_ webkit.App
)

// configEscape: config.MustLoad() gives DB.MigrateURL and every key; db.Connect opens a pool with them.
func configEscape(ctx context.Context) {
	c := config.MustLoad()
	_, _ = db.Connect(ctx, c.DB.MigrateURL, 1)                // want `db.Connect is forbidden in plugins`
	_, _ = db.ConnectWithOptions(ctx, c.DB.URL, db.Options{}) // want `db.ConnectWithOptions is forbidden in plugins` `db.Options is forbidden in plugins`
	_ = db.NewID()
	_ = db.IsNoRows(nil)
	var _ db.CustomPlanQuerier = db.CustomPlans(nil)
}

// reflectEscape: reflection walks the Deps wrappers to the core pool and the audit HMAC key.
func reflectEscape(d module.Deps) {
	_ = reflect.ValueOf(d.Audit).FieldByName("Core").Elem().Elem().FieldByName("HMACKey")
}

// proxyEscape: ReverseProxy uses http.DefaultTransport (no egress allowlist) to reach cloud metadata.
func proxyEscape() {
	u, _ := url.Parse("http://169.254.169.254/")
	_ = httputil.NewSingleHostReverseProxy(u)
}

// tempEscape: the temp tracking followed the variable, not its value.
func tempEscape() {
	p := os.TempDir()
	p = "/proc/self/environ" // want `reassigning p, which holds a temp-dir path, is forbidden in plugins`
	_, _ = os.ReadFile(p)
	q := os.TempDir()
	ptr := &q // want `taking the address of q`
	*ptr = "/etc/passwd"
	_, _ = os.ReadFile(q)
}

// listenerEscape: a test server and inherited descriptors.
func listenerEscape() {
	_ = httptest.NewServer(nil)
	_, _ = net.FileConn(os.NewFile(3, "db")) // want `net.FileConn is forbidden in plugins` `os.NewFile is forbidden in plugins`
	_, _ = net.FileListener(nil)             // want `net.FileListener is forbidden in plugins`
}

// keyEscape: page-token key material and the problem catalog are process-wide.
func keyEscape() {
	_ = pagination.KeyFor("core") // want `KeyFor is forbidden in plugins`
	_ = pagination.FilterHash("x")
	apierr.Register("permission_denied", 200, "ok") // want `may only register constant error codes prefixed with "psrpoc."`
	apierr.Register("psrpoc.thing_failed", 409, "x")
}
