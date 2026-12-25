package apisurface

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A downstream module cannot import go/internal, so a public signature naming an internal type is one it cannot use.
// The only exceptions are the types go/platform/errors re-exports as aliases.
var aliasedInternalTypes = map[string]bool{
	"internal/platform/errors.Error":      true,
	"internal/platform/errors.FieldError": true,
}

var internalTypeRef = regexp.MustCompile(`internal/[\w/]+\.\w+`)

// TestARC4_01_PublicSignaturesDoNotUseInternalTypes reads the golden snapshot, which TestAPISurface keeps current.
func TestARC4_01_PublicSignaturesDoNotUseInternalTypes(t *testing.T) {
	for _, path := range publicPaths() {
		raw, err := os.ReadFile(filepath.Join(snapshotDir, snapshotFile(path)))
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range internalTypeRef.FindAllString(string(raw), -1) {
			if !aliasedInternalTypes[ref] {
				t.Errorf("%s: public signature uses %s", path, ref)
			}
		}
	}
}
