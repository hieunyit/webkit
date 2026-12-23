package module_test

import (
	"os"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// TST-10: plugin.yaml decoding must not panic, and an accepted manifest must be valid with a stable approval hash.
func FuzzParseManifest(f *testing.F) {
	if b, err := os.ReadFile("../../plugins/inventory/plugin.yaml"); err == nil {
		f.Add(b)
	} else {
		f.Fatal(err)
	}
	for _, s := range []string{"", "id: x", "id: [", "a: &a [*a]", "id: x\nunknown: 1\n", "id: x\nlimits: {timeout: -1s}\n",
		"id: x\nprofile: nope@0\ncapabilities: {use: [a]}\n", "id: x\ncapabilities: null\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		m, err := module.ParseManifest(raw)
		if err != nil {
			if m != nil {
				t.Fatal("manifest returned with an error")
			}
			return
		}
		if m.ID == "" {
			t.Fatal("accepted a manifest without id")
		}
		if err := m.Validate(); err != nil {
			t.Fatalf("accepted manifest does not validate: %v", err)
		}
		if a, b := m.ApprovalHash(), m.ApprovalHash(); a != b {
			t.Fatalf("approval hash not stable: %s != %s", a, b)
		}
	})
}
