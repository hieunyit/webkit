package iam_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// EXT2 R2-S1: user:manage cannot lock, disable or schedule the disable of a super admin, even with >= 2 of them.
func TestEXT2_S1_SuperAdminLockDisableGuard(t *testing.T) {
	e := setupIAM(t)
	s1 := e.createUser(t, "E2S1a", true)
	s2 := e.createUser(t, "E2S1b", true)
	e.createUser(t, "E2S1c", true)
	um := e.createUser(t, "E2S1um", false)
	e.bind(t, "user", um, e.customRole(t, "um", "user:manage"), nil)
	admin := &module.Actor{SubjectType: "user", ID: um}
	post := func(a *module.Actor, target uuid.UUID, action string) int {
		return e.doReq(t, a, http.MethodPost, "/api/v1/users/"+target.String()+":"+action, map[string]any{"reason": "ext2"}, e.ifm(t, "users", target)).Code
	}
	if c := post(admin, s2, "lock"); c != 403 {
		t.Fatalf("user:manage locks super admin: %d", c)
	}
	if c := post(admin, s2, "disable"); c != 403 {
		t.Fatalf("user:manage disables super admin: %d", c)
	}
	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	if c := e.doReq(t, admin, http.MethodPatch, "/api/v1/users/"+s2.String(), map[string]any{"disable_at": future}, e.ifm(t, "users", s2)).Code; c != 403 {
		t.Fatalf("user:manage schedules super admin disable: %d", c)
	}
	if c := post(&module.Actor{SubjectType: "user", ID: s1, Super: true}, s2, "lock"); c != 200 {
		t.Fatalf("super admin locks another super admin: %d", c)
	}
}
