package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam"
	"github.com/hieunyit/webkit/go/module"
)

type n2NotifySpy struct {
	mu   sync.Mutex
	sent []module.Notification
}

func (n *n2NotifySpy) Send(_ context.Context, _ pgx.Tx, x module.Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, x)
	return nil
}

func (n *n2NotifySpy) to(uid uuid.UUID) []module.Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []module.Notification
	for _, x := range n.sent {
		if x.UserID == uid && x.Type == iam.NotifUnusedTokens {
			out = append(out, x)
		}
	}
	return out
}

// TestN2_IAM11_UnusedTokens: personal and service-account tokens idle past policies.unused_token_days are listed by
// GET /unused-api-tokens (user:manage) and reported once per idle period to the owner (SA owner) and super admins.
func TestN2_IAM11_UnusedTokens(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	adminID := e.createUser(t, "N2Admin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	ownerID := e.createUser(t, "N2Owner", false)
	saOwnerID := e.createUser(t, "N2SaOwner", false)
	plain := &module.Actor{SubjectType: "user", ID: e.createUser(t, "N2Plain", false)}
	saID := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.service_accounts(id, name, owner_user_id) VALUES($1,$2,$3)`, saID, "SA-N2-"+saID.String()[:8], saOwnerID); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ins := func(ownerType string, owner uuid.UUID, name string, created time.Time, lastUsed *time.Time, exp time.Time) uuid.UUID {
		id := uuid.New()
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.api_tokens(id,owner_type,owner_id,name,prefix,token_hash,expires_at,created_at,last_used_at) VALUES($1,$2,$3,$4,'wkt_n2',$5,$6,$7,$8)`,
			id, ownerType, owner, name, []byte("n2"+id.String()), exp, created, lastUsed); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM core.api_tokens WHERE id=$1`, id) })
		return id
	}
	old, future := now.AddDate(0, 0, -120), now.AddDate(1, 0, 0)
	recent := now.AddDate(0, 0, -5)
	idleUser := ins("user", ownerID, "idle-personal", old, nil, future)
	idleSA := ins("service_account", saID, "idle-sa", old, &old, future)
	usedRecently := ins("user", ownerID, "used", old, &recent, future)
	expired := ins("user", ownerID, "expired", old, nil, now.Add(-time.Hour))

	// list endpoint (contract middleware checks the response against the spec)
	rec := e.doReq(t, admin, http.MethodGet, "/api/v1/unused-api-tokens?page_size=200", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Items []struct {
			ID        uuid.UUID `json:"id"`
			OwnerType string    `json:"owner_type"`
			OwnerName string    `json:"owner_name"`
			IdleDays  int       `json:"idle_days"`
		} `json:"items"`
		ThresholdDays int `json:"threshold_days"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	seen := map[uuid.UUID]string{}
	for _, it := range body.Items {
		seen[it.ID] = it.OwnerType
		if it.ID == idleSA && (it.OwnerName == "" || it.IdleDays < 119) {
			t.Fatalf("sa row: %+v", it)
		}
	}
	if body.ThresholdDays != iam.DefaultUnusedTokenDays || seen[idleUser] != "user" || seen[idleSA] != "service_account" {
		t.Fatalf("listed: %v threshold=%d", seen, body.ThresholdDays)
	}
	if _, ok := seen[usedRecently]; ok {
		t.Fatal("recently used token listed")
	}
	if _, ok := seen[expired]; ok {
		t.Fatal("expired token listed")
	}
	if rec := e.doReq(t, plain, http.MethodGet, "/api/v1/unused-api-tokens", nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin: %d", rec.Code)
	}

	// daily report: owner, SA owner and super admins notified once
	spy := &n2NotifySpy{}
	e.iamSvc.Notify = spy
	if err := e.iamSvc.RunUnusedTokenReport(ctx); err != nil {
		t.Fatal(err)
	}
	if len(spy.to(ownerID)) != 1 || len(spy.to(saOwnerID)) != 1 || len(spy.to(adminID)) != 1 {
		t.Fatalf("notifications owner=%d saOwner=%d admin=%d", len(spy.to(ownerID)), len(spy.to(saOwnerID)), len(spy.to(adminID)))
	}
	if spy.to(adminID)[0].Link != "/admin/system" {
		t.Fatalf("admin link %q", spy.to(adminID)[0].Link)
	}
	spy.sent = nil
	if err := e.iamSvc.RunUnusedTokenReport(ctx); err != nil {
		t.Fatal(err)
	}
	if len(spy.to(ownerID)) != 0 || len(spy.to(adminID)) != 0 {
		t.Fatal("second run must not re-notify the same idle period")
	}
	// used again, then idle again -> reported again
	usedLong := now.AddDate(0, 0, -100)
	_, _ = e.pool.Exec(ctx, `UPDATE core.api_tokens SET last_used_at=$2, unused_notified_at=$3 WHERE id=$1`, idleUser, usedLong, now.AddDate(0, 0, -110))
	_ = e.iamSvc.RunUnusedTokenReport(ctx)
	if len(spy.to(ownerID)) != 1 {
		t.Fatalf("new idle period: %d notifications", len(spy.to(ownerID)))
	}

	// 0 = off
	e.iamSvc.UnusedTokenDays = 0
	t.Cleanup(func() { e.iamSvc.UnusedTokenDays = iam.DefaultUnusedTokenDays })
	rec = e.doReq(t, admin, http.MethodGet, "/api/v1/unused-api-tokens", nil, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 200 || len(body.Items) != 0 || body.ThresholdDays != 0 {
		t.Fatalf("off: %d %s", rec.Code, rec.Body.String())
	}
}
