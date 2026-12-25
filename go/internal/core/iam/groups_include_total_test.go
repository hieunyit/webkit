package iam_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// TestN_9_ListGroupsIncludeTotal: GET /groups?include_total=true answered 500 (found by schemathesis) because the
// count query got the now() argument that only the member filter and the member_count column reference.
func TestN_9_ListGroupsIncludeTotal(t *testing.T) {
	e := setupIAM(t)
	adminID := e.createUser(t, "N5TotalAdmin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	e.newGroup(t, "n5total")
	for _, q := range []string{"include_total=true", "include_total=true&q=n5total", "include_total=true&member_user_id=" + adminID.String()} {
		rec := e.doReq(t, admin, http.MethodGet, "/api/v1/groups?"+q, nil, nil)
		var v struct {
			Total *int `json:"total_size"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Total == nil {
			t.Fatalf("GET /groups?%s: %d %s", q, rec.Code, rec.Body.String())
		}
	}
}
