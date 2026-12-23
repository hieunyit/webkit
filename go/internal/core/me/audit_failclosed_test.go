package me

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"github.com/hieunyit/webkit/go/module"
)

type factorAudit struct{ err error }

func (a *factorAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	if e.Action == "auth.mfa_factor_added" {
		return a.err
	}
	return nil
}

// CQ-03: the factor, its audit entry and the security notice commit together; no factor without its trace.
func TestCQ03_MFAFactorNotConfirmedWithoutAudit(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.svc.Elevate(ctx, e.sess); err != nil {
		t.Fatal(err)
	}
	rec := &factorAudit{err: errors.New("audit store down")}
	e.svc.Audit = rec

	w := e.do("POST", "/me/mfa-factors", `{"type":"totp","label":"phone"}`, nil, false)
	var f struct {
		ID  string `json:"id"`
		URI string `json:"otpauth_uri"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &f); err != nil || w.Code != 201 {
		t.Fatalf("create factor: %d %s", w.Code, w.Body.String())
	}
	u, err := url.Parse(f.URI)
	if err != nil {
		t.Fatal(err)
	}
	confirm := func() int {
		code, err := totp.GenerateCode(u.Query().Get("secret"), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return e.do("POST", "/me/mfa-factors/"+f.ID+":confirm", `{"code":"`+code+`"}`, nil, false).Code
	}
	confirmed := func() (ok bool) {
		if err := e.pool.QueryRow(ctx, `SELECT confirmed_at IS NOT NULL FROM core.mfa_factors WHERE id=$1`, f.ID).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if c := confirm(); c != 500 || confirmed() {
		t.Fatalf("audit down: status %d confirmed %v", c, confirmed())
	}
	rec.err = nil
	if c := confirm(); c != 200 || !confirmed() {
		t.Fatalf("audit up: status %d confirmed %v", c, confirmed())
	}
}
