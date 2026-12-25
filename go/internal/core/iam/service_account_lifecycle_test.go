package iam_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// Life of a service account through the API: edit (validation, stale version, owner must be active), disable, enable
// (only from disabled) and revoke one token (a token of another account is not found).
func TestSTAB_ServiceAccountLifecycle(t *testing.T) {
	e := setupIAM(t)
	e.authOps.elevated = true
	owner, next, gone := e.createUser(t, "SaOwner", true), e.createUser(t, "SaNext", false), e.createUser(t, "SaGone", false)
	if _, err := e.pool.Exec(t.Context(), `UPDATE core.users SET status='disabled' WHERE id=$1`, gone); err != nil {
		t.Fatal(err)
	}
	sup := &module.Actor{SubjectType: "user", ID: owner, Super: true}
	create := func(name string) uuid.UUID {
		t.Helper()
		rec := e.doReq(t, sup, http.MethodPost, "/api/v1/service-accounts", map[string]any{"name": name + uuid.NewString()[:8], "owner_user_id": owner}, nil)
		var out struct {
			ID uuid.UUID `json:"id"`
		}
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
		return out.ID
	}
	sa, other := create("stab-a-"), create("stab-b-")
	path := "/api/v1/service-accounts/" + sa.String()
	call := func(step, method, p string, body any, h map[string]string, want int) string {
		t.Helper()
		rec := e.doReq(t, sup, method, p, body, h)
		if rec.Code != want {
			t.Fatalf("%s: %d, want %d: %s", step, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	ver := func() map[string]string { return e.ifm(t, "service_accounts", sa) }

	call("empty name", http.MethodPatch, path, map[string]any{"name": " "}, ver(), 422)
	call("long description", http.MethodPatch, path, map[string]any{"description": strings.Repeat("x", 501)}, ver(), 422)
	call("unknown owner", http.MethodPatch, path, map[string]any{"owner_user_id": uuid.New()}, ver(), 422)
	call("disabled owner", http.MethodPatch, path, map[string]any{"owner_user_id": gone}, ver(), 422)
	call("no If-Match", http.MethodPatch, path, map[string]any{"description": "x"}, nil, 428)
	stale := ver()
	body := call("edit", http.MethodPatch, path, map[string]any{"description": "nightly sync", "owner_user_id": next}, stale, 200)
	if !strings.Contains(body, "nightly sync") || !strings.Contains(body, next.String()) {
		t.Fatalf("edit not applied: %s", body)
	}
	call("stale version", http.MethodPatch, path, map[string]any{"description": "y"}, stale, 412)

	call("enable while active", http.MethodPost, path+":enable", map[string]any{}, ver(), 409)
	call("disable", http.MethodPost, path+":disable", map[string]any{"reason": "rotate"}, ver(), 200)
	if b := call("enable", http.MethodPost, path+":enable", map[string]any{}, ver(), 200); !strings.Contains(b, `"active"`) {
		t.Fatalf("enable: %s", b)
	}

	var tok struct {
		ID uuid.UUID `json:"id"`
	}
	b := call("token", http.MethodPost, path+"/tokens", map[string]any{"name": "ci", "permissions": []string{}, "expires_at": time.Now().AddDate(0, 0, 7).UTC()}, nil, 201)
	if err := json.Unmarshal([]byte(b), &tok); err != nil || tok.ID == uuid.Nil {
		t.Fatalf("token: %s", b)
	}
	call("revoke through another account", http.MethodDelete, "/api/v1/service-accounts/"+other.String()+"/tokens/"+tok.ID.String(), nil, nil, 404)
	call("revoke", http.MethodDelete, path+"/tokens/"+tok.ID.String(), nil, nil, 204)
	call("revoke twice", http.MethodDelete, path+"/tokens/"+tok.ID.String(), nil, nil, 404)
	if _, ok := e.lastEntry("service_account.token_revoked", tok.ID); !ok {
		t.Error("revocation not audited")
	}
}
