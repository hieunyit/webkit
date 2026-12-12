package rbac_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// Every GET /role-bindings item carries `version`, usable as If-Match on DELETE.
func TestI1_ListBindingsItemsHaveVersion(t *testing.T) {
	e := setupDB(t)
	superID := e.createUser(t, "I1Super", true)
	actor := &module.Actor{SubjectType: "user", ID: superID, Super: true}
	userID := e.createUser(t, "I1User", false)
	roleID := e.roleID(t, rbac.RoleEditor)
	bid := e.bind(t, "user", userID, roleID, nil, nil)
	rec := e.doReq(t, actor, http.MethodGet, "/api/v1/role-bindings?subject_type=user&subject_id="+userID.String(), nil, nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			ID      string `json:"id"`
			Version *int64 `json:"version"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].ID != bid.String() || out.Items[0].Version == nil {
		t.Fatalf("items without version: %s", rec.Body.String())
	}
	rec = e.doReq(t, actor, http.MethodDelete, "/api/v1/role-bindings/"+bid.String(), nil, map[string]string{"If-Match": fmt.Sprintf(`"v%d"`, *out.Items[0].Version)})
	if rec.Code != 204 {
		t.Fatalf("delete with listed version: %d %s", rec.Code, rec.Body.String())
	}
}
