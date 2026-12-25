package webkit

import (
	"reflect"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// The plugin manager gets both audit hooks: without SetAuditPending its backlog estimate is never measured again, so
// machine requests fall back to draining on the request path. The fields are private to internal/plugins and have no
// getter, hence the reflection.
func TestPluginAuditHooksWired(t *testing.T) {
	p5Keys(t) // the audit core needs its HMAC key
	r04DevApprove(t)
	a := New(&config.Config{}).UseCore(audit.New()).UsePlugin(newP1Fake())
	a.SetDeps(func(d *module.Deps) { d.Authz = allow{} })
	if err := a.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := reflect.ValueOf(a.pm()).Elem()
	for _, name := range []string{"auditDrain", "auditPending"} {
		if f := m.FieldByName(name); !f.IsValid() || f.IsNil() {
			t.Errorf("plugin manager field %s is not wired", name)
		}
	}
}
