package webkit

import (
	"strings"
	"testing"
)

// Q2 #3: the connection budget is replicas × (core pool + LISTEN + plugin pools) + reserved, warns above 80% and
// refuses above 100% of the usable server connections (or of the app role's CONNECTION LIMIT) unless overcommit.
func TestQ2_ConnBudget(t *testing.T) {
	b := ConnBudget{Replicas: 3, CorePool: 10, Listen: 2, PluginPools: map[string]int{"a": 2, "b": 2, "c": 4}, Reserved: 3,
		ServerLimit: 97, RoleLimit: -1}
	if b.PerPod() != 20 || b.Total() != 63 {
		t.Fatalf("per pod %d total %d", b.PerPod(), b.Total())
	}
	if w, err := b.Check(false); err != nil || w != "" {
		t.Fatalf("65%%: %q %v", w, err)
	}
	b.Replicas = 4 // 83
	if w, err := b.Check(false); err != nil || !strings.Contains(w, "86%") {
		t.Fatalf("warn: %q %v", w, err)
	}
	b.Replicas = 5 // 103
	if _, err := b.Check(false); err == nil || !strings.Contains(err.Error(), "db.allow_overcommit") {
		t.Fatalf("over: %v", err)
	}
	if w, err := b.Check(true); err != nil || w == "" {
		t.Fatalf("overcommit allowed: %q %v", w, err)
	}
	b = ConnBudget{Replicas: 2, CorePool: 10, Listen: 1, ServerLimit: 1000, RoleLimit: 20} // role: 22 of 20
	if _, err := b.Check(false); err == nil || !strings.Contains(err.Error(), "CONNECTION LIMIT 20") {
		t.Fatalf("role limit: %v", err)
	}
}

func TestQ2_PGDuration(t *testing.T) {
	for in, want := range map[string]string{"0": "0s", "10s": "10s", "1min": "1m", "500ms": "500ms", "2h": "2h"} {
		if got := pgDuration(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
