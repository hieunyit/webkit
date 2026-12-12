package iam_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// O1 C: a custom method that returns the changed user carries its ETag; :sendPasswordReset enforces If-Match.
func TestO_C_UserActionsETagAndIfMatch(t *testing.T) {
	e := setupIAM(t)
	sup := &module.Actor{SubjectType: "user", ID: e.createUser(t, "O1sup", true), Super: true}
	u := e.createUser(t, "O1u", false)
	rec := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+u.String()+":lock", map[string]any{"reason": "O1 test"}, e.ifm(t, "users", u))
	if rec.Code != 200 {
		t.Fatalf(":lock: %d %s", rec.Code, rec.Body.String())
	}
	var v int64
	if err := e.pool.QueryRow(t.Context(), `SELECT version FROM core.users WHERE id=$1`, u).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if got := rec.Header().Get("ETag"); got != fmt.Sprintf(`"v%d"`, v) {
		t.Fatalf(":lock ETag %q, version %d", got, v)
	}
	if rec := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+u.String()+":sendPasswordReset", nil, nil); rec.Code != 428 {
		t.Fatalf(":sendPasswordReset without If-Match: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+u.String()+":sendPasswordReset", nil, map[string]string{"If-Match": `"v999"`}); rec.Code != 412 {
		t.Fatalf(":sendPasswordReset stale If-Match: %d %s", rec.Code, rec.Body.String())
	}
}
