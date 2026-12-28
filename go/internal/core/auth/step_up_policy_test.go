package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// policies.step_up: on, an active session needs Reauthenticate before admin changes; off (the default of a loaded
// config), every active session counts as elevated and GET /auth/session says is_step_up_required=false.
func TestStepUpPolicy(t *testing.T) {
	for _, stepUp := range []bool{true, false} {
		f := newFixture(t)
		f.s.Cfg.MFARequired = false
		f.s.Cfg.StepUp = stepUp
		f.user(t, "su@x.vn", "active")
		raw, _, err := f.s.Login(f.ctx, "su@x.vn", goodPW, meta)
		if err != nil {
			t.Fatal(err)
		}
		var elevated bool
		var requireErr error
		var view SessionView
		h := f.s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			elevated, requireErr = f.s.IsElevated(ctx), f.s.RequireElevated(ctx)
			sess, _ := SessionFrom(ctx)
			view = f.s.View(r, sess)
			w.WriteHeader(200)
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newReq("GET", "/api/v1/things", raw).WithContext(context.Background()))
		if rec.Code != 200 {
			t.Fatalf("step_up=%v: status %d", stepUp, rec.Code)
		}
		if elevated == stepUp || (requireErr == nil) == stepUp {
			t.Errorf("step_up=%v: elevated=%v require=%v", stepUp, elevated, requireErr)
		}
		if view.IsStepUpRequired == nil || *view.IsStepUpRequired != stepUp || view.ElevatedUntil != nil {
			t.Errorf("step_up=%v: view is_step_up_required=%v elevated_until=%v", stepUp, view.IsStepUpRequired, view.ElevatedUntil)
		}
	}
}
