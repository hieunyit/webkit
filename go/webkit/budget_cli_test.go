package webkit

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

// `budget --offline` prints the plan from config alone, without connecting; --json gives the same numbers as fields.
func TestQ2_BudgetCLIOffline(t *testing.T) {
	cfg := &config.Config{}
	cfg.DB.ExpectedReplicas, cfg.DB.MaxConns, cfg.DB.ReservedConns = 3, 10, 3
	a := New(cfg)
	var out bytes.Buffer
	if err := a.budgetTo(t.Context(), []string{"--offline"}, &out); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); !strings.Contains(s, "3 replicas x (max_conns 10 + listen 1") || !strings.Contains(s, "planned 36 connections (11 per pod)") || strings.Contains(s, "of 0") {
		t.Fatalf("text: %q", s)
	}
	out.Reset()
	if err := a.budgetTo(t.Context(), []string{"--offline", "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var rep budgetReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Total != 36 || rep.PerPod != 11 || rep.Result != "unknown" || rep.ServerLimit != nil || rep.Ratio != nil {
		t.Fatalf("json: %+v", rep)
	}
	if err := a.budgetTo(t.Context(), []string{"--nope"}, &out); err == nil {
		t.Fatal("unknown flag accepted")
	}
}
