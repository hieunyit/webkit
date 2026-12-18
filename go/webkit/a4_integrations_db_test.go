package webkit

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// TestA4_DBIntegrationPolicyApproval: an integration policy is unusable until approved (super admin, the reviewed
// policy_hash), the approval is persisted and audited and seen by another pod; a widening configuration change is
// pending with the effective policy pinned to the approved one, a narrowing applies at once.
func TestA4_DBIntegrationPolicyApproval(t *testing.T) {
	e := p1DBApp(t)
	ctx := context.Background()
	const id = "a4erp"
	if _, err := e.app.Pool().Exec(ctx, `DELETE FROM core.plugin_integrations WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := e.app.pm().Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := config.IntegrationConfig{Hosts: []config.IntegrationHost{{Host: "erp.example.com"}},
		Auth: &config.IntegrationAuth{Type: "bearer", SecretRef: "A4_ERP_TOKEN"}}
	pol, err := plugins.PolicyFromConfig(id, cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.app.pm().SetIntegrations(map[string]plugins.IntegrationPolicy{id: pol})

	list := func() map[string]any {
		t.Helper()
		w := e.do("GET", "/api/v1/integration-policies", "")
		if w.Code != 200 {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var body struct {
			Items []map[string]any `json:"items"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		for _, it := range body.Items {
			if it["id"] == id {
				return it
			}
		}
		t.Fatalf("%s not listed: %s", id, w.Body)
		return nil
	}
	if it := list(); it["status"] != "unapproved" || it["effective_policy"] != nil || it["policy_hash"] != pol.Hash() {
		t.Fatalf("before approval: %v", it)
	}
	approve := func(hash string) int {
		w := e.do("POST", "/api/v1/integration-policies/"+id+":approve", `{"policy_hash":"`+hash+`"}`)
		if w.Code != 200 && p1Code(w) == "" {
			t.Fatalf("approve: %d %s", w.Code, w.Body)
		}
		return w.Code
	}
	if c := approve("sha256:" + strings.Repeat("0", 64)); c != 409 {
		t.Fatalf("stale hash: %d", c)
	}
	if c := approve(pol.Hash()); c != 200 {
		t.Fatalf("approve: %d", c)
	}
	if it := list(); it["status"] != "approved" || it["effective_policy"] == nil {
		t.Fatalf("after approval: %v", it)
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE action='plugin.integration_policy_approved'
		AND changes->>'integration'=$1 AND changes->>'policy_hash'=$2 AND occurred_at >= $3`, id, pol.Hash(), e.start); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
	// another pod reads the approval from the database
	pod2 := plugins.New(plugins.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	pod2.SetIntegrations(map[string]plugins.IntegrationPolicy{id: pol})
	if err := pod2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, approved, eff, ok := pod2.IntegrationState(id); !ok || approved == nil || eff.Hash() != pol.Hash() {
		t.Fatalf("pod2: %v %+v", ok, eff)
	}

	// widening: a new host is pending, plugins keep the approved policy
	wide := cfg
	wide.Hosts = append([]config.IntegrationHost{}, cfg.Hosts...)
	wide.Hosts = append(wide.Hosts, config.IntegrationHost{Host: "hrm.example.com"})
	wpol, err := plugins.PolicyFromConfig(id, wide)
	if err != nil {
		t.Fatal(err)
	}
	e.app.pm().SetIntegrations(map[string]plugins.IntegrationPolicy{id: wpol})
	it := list()
	eff, _ := it["effective_policy"].(map[string]any)
	if it["status"] != "pending" || eff == nil || len(eff["hosts"].([]any)) != 1 {
		t.Fatalf("widened: %v", it)
	}
	if ch, _ := it["changes"].([]any); len(ch) != 1 || ch[0].(map[string]any)["kind"] != "widen" {
		t.Fatalf("changes: %v", it["changes"])
	}
	// narrowing (credential removed): applied at once, nothing to approve
	narrow := cfg
	narrow.Auth = nil
	npol, err := plugins.PolicyFromConfig(id, narrow)
	if err != nil {
		t.Fatal(err)
	}
	e.app.pm().SetIntegrations(map[string]plugins.IntegrationPolicy{id: npol})
	if it := list(); it["status"] != "approved" {
		t.Fatalf("narrowed: %v", it)
	}
	// a non-super admin cannot approve
	e.app.pm().SetIntegrations(map[string]plugins.IntegrationPolicy{id: wpol})
	w := e.doAs(module.Actor{SubjectType: "user", ID: e.actor}, "POST", "/api/v1/integration-policies/"+id+":approve",
		`{"policy_hash":"`+wpol.Hash()+`"}`)
	if w.Code != 403 {
		t.Fatalf("non-super approve: %d %s", w.Code, w.Body)
	}
}

func (e *p1Env) doAs(a module.Actor, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(module.WithActor(r.Context(), a))
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return w
}
