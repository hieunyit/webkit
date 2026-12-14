package webkit

import (
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

// The audit screens show the label of an action, so every core action needs a readable one in both languages (the code
// itself is not a label) and a code is declared once.
func TestBase_CoreAuditActionsHaveLabels(t *testing.T) {
	a := New(&config.Config{})
	a.installCore()
	seen := map[string]string{}
	for _, c := range a.comps {
		for _, act := range c.mod.AuditActions() {
			if prev, dup := seen[act.Code]; dup {
				t.Errorf("%s declared by %s and %s", act.Code, prev, c.mod.Name())
			}
			seen[act.Code] = c.mod.Name()
			for _, lang := range []string{"vi", "en"} {
				if l := act.Label[lang]; l == "" || l == act.Code {
					t.Errorf("%s (%s): no %s label", act.Code, c.mod.Name(), lang)
				}
			}
		}
	}
	if len(seen) < 90 {
		t.Fatalf("only %d core audit actions found", len(seen))
	}
}
