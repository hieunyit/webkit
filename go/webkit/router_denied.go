package webkit

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/module"
)

// serveAudited runs h; when h refused a write (POST/PUT/PATCH/DELETE answered with permission_denied or
// self_action_forbidden) and nobody audited that refusal yet, it records authz.permission_denied with the actor (from
// ctx), the route, the permission named by the problem and the target of the path when the route has one (AUD-02,
// M1 gap #1). Router refusals never reach here (the guard writes and returns before h), so they stay audited once,
// by the guard. The entry is written after h returned, in its own transaction: it survives the rollback of the
// handler's business transaction. Refused reads are not audited (log and metric only).
func (app *App) serveAudited(w http.ResponseWriter, r *http.Request, info module.RouteInfo, scope *module.ScopeRef, h http.Handler) {
	rec, ok := auditport.Outcome(app.deps.Audit)
	if !ok || !auditDenied(r) {
		h.ServeHTTP(w, r)
		return
	}
	ctx, out := apierr.WithOutcome(auditport.WithOutcomeRecorder(r.Context(), rec))
	r = r.WithContext(ctx)
	h.ServeHTTP(w, r)
	e, audited := out.Written()
	if audited || !apierr.IsDenial(e) {
		return
	}
	entry := module.AuditEntry{
		Action: "authz.permission_denied",
		Scope:  scope,
		Changes: map[string]any{
			"route": info.Method + " " + info.Path,
			"code":  e.Code,
		},
	}
	if p, ok := e.Extra["required_permission"].(string); ok && p != "" {
		entry.Changes["permission"] = p
	}
	entry.TargetType, entry.TargetID = pathTarget(r, info.Path)
	actx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	// Never masks the response already written.
	besteffort.Do(wklog.WithLogger(actx, app.log), besteffort.OpDeniedAudit,
		rec.RecordOutcome(actx, "denied", entry), "route", info.Path)
}

// pathTarget names the object of the request from the last {x_id} wildcard of the route pattern holding a UUID:
// target type x, target id the value. Routes without one (collections) have no known target.
func pathTarget(r *http.Request, pattern string) (string, uuid.UUID) {
	parts := strings.Split(pattern, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		j := strings.IndexByte(p, '}')
		if !strings.HasPrefix(p, "{") || j < 0 { // also "{id}:action" custom methods
			continue
		}
		name := p[1:j]
		if !strings.HasSuffix(name, "_id") {
			continue
		}
		if id, err := uuid.Parse(chi.URLParam(r, name)); err == nil {
			return strings.TrimSuffix(name, "_id"), id
		}
	}
	return "", uuid.Nil
}
