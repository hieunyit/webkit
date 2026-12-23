package sso

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// idTokenAuditPerMinute caps the sso.id_token_invalid audit rows per provider per pod and minute: a forged-token
// flood must not flood the audit trail. The metric counts every failure.
const idTokenAuditPerMinute = 10

var idTokenAuditWindow struct {
	sync.Mutex
	start time.Time
	n     map[string]int
}

func idTokenAuditAllowed(provider string, now time.Time) bool {
	w := &idTokenAuditWindow
	w.Lock()
	defer w.Unlock()
	if w.n == nil || now.Sub(w.start) >= time.Minute {
		w.start, w.n = now, map[string]int{}
	}
	w.n[provider]++
	return w.n[provider] <= idTokenAuditPerMinute
}

// idTokenFailureReason is a short, non-sensitive category of an ID/logout token verification error.
func idTokenFailureReason(err error) string {
	var exp *oidc.TokenExpiredError
	switch {
	case errors.As(err, &exp):
		return "expired"
	case err == nil:
		return "unknown"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "signature"):
		return "signature"
	case strings.Contains(msg, "issuer"):
		return "issuer"
	case strings.Contains(msg, "audience"):
		return "audience"
	case strings.Contains(msg, "malformed"), strings.Contains(msg, "parse"):
		return "malformed"
	}
	return "invalid"
}

// auditIDTokenInvalid records sso.id_token_invalid (result failure, actor system) when an ID token or a back-channel
// logout token fails verification, and counts it in webkit_security_events_total (SEC-27). stage is "callback" or
// "backchannel_logout". Never fails the caller.
func (m *Module) auditIDTokenInvalid(r *http.Request, provider, stage string, err error) {
	metrics.SecurityEvents.WithLabelValues("sso.id_token_invalid").Inc()
	if m.svc == nil || !idTokenAuditAllowed(provider, time.Now()) {
		return
	}
	rec, ok := auditport.Outcome(m.svc.Audit)
	if !ok {
		return
	}
	ctx := r.Context()
	actx := actorctx.With(context.WithoutCancel(ctx), module.Actor{SubjectType: "system", IP: m.svc.ClientIP(r), RequestID: apierr.RequestID(ctx)})
	besteffort.Do(wklog.WithLogger(actx, m.svc.Log), besteffort.OpSSOAudit, rec.RecordOutcome(actx, "failure", module.AuditEntry{Action: "sso.id_token_invalid", TargetType: "idp", Changes: map[string]any{
		"provider": provider, "stage": stage, "reason": idTokenFailureReason(err),
	}}), "provider", provider)
}
