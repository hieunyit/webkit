package errors

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// AUD-02 (M1): Write records the problem in the request's Outcome; MarkDeniedAudited prevents a second record.
func TestM_1_OutcomeRecordsDenial(t *testing.T) {
	ctx, o := WithOutcome(context.Background())
	r := httptest.NewRequest(http.MethodPost, "/x", nil).WithContext(ctx)
	Write(httptest.NewRecorder(), r, PermissionDenied("role:manage"))
	e, audited := o.Written()
	if !IsDenial(e) || audited || e.Extra["required_permission"] != "role:manage" {
		t.Fatalf("outcome: %+v audited=%v", e, audited)
	}
	MarkDeniedAudited(r.Context())
	if _, audited = o.Written(); !audited {
		t.Fatal("MarkDeniedAudited not seen")
	}
	if IsDenial(NotFound()) || !IsDenial(SelfActionForbidden()) {
		t.Fatal("IsDenial codes")
	}
	MarkDeniedAudited(context.Background()) // no Outcome: no-op
}
