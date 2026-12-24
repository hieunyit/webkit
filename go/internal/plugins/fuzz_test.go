package plugins_test

import (
	"encoding/json"
	"testing"

	"github.com/hieunyit/webkit/go/internal/plugins"
)

// TST-10: plugins.capabilities.json decides which capability sets a deploy approves. Decoding must not panic, and an
// accepted file yields exactly one hash per listed plugin.
func FuzzParseGitApprovals(f *testing.F) {
	for _, s := range []string{``, `null`, `{}`, `[]`, `{"plugins":null}`, `{"plugins":{"a":null}}`,
		`{"plugins":{"a":{"version":"1.0.0","capabilities":{"routes":["/a"]},"limits":{"timeout":"30s"}}}}`,
		`{"plugins":{"a":{"limits":{"timeout":"x"}}}}`, `{"plugins":{"":{}}}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, file []byte) {
		got, err := plugins.ParseGitApprovals("sha", "commit", file)
		if err != nil {
			return
		}
		var doc struct {
			Plugins map[string]json.RawMessage `json:"plugins"`
		}
		if err := json.Unmarshal(file, &doc); err != nil {
			t.Fatalf("accepted invalid JSON %q", file)
		}
		if len(got.Hashes) != len(doc.Plugins) {
			t.Fatalf("%d hashes for %d plugins", len(got.Hashes), len(doc.Plugins))
		}
		for id := range doc.Plugins {
			if got.Hashes[id] == "" {
				t.Fatalf("no hash for plugin %q", id)
			}
		}
	})
}
