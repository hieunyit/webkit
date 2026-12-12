package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

// API-IFMATCH-SSO: DELETE of an sso-group-mapping and of an identity need If-Match (428 missing, 412 stale).
func TestAPI_IfMatchSSODeletes(t *testing.T) {
	m, _, ik, pool, _ := setup(t, nil)
	ctx := context.Background()
	for _, q := range []string{
		`ALTER TABLE core.identities ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1`,
		`ALTER TABLE core.idp_group_mappings ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	uid := addUser(t, pool, "ifm@corp.vn", false)
	var iid, mid, gid uuid.UUID
	_ = pool.QueryRow(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-ifm') RETURNING id`, uid, ik.srv.URL).Scan(&iid)
	_ = pool.QueryRow(ctx, `INSERT INTO core.groups(name) VALUES('g-ifm') RETURNING id`).Scan(&gid)
	_ = pool.QueryRow(ctx, `INSERT INTO core.idp_group_mappings(provider_id,idp_group,group_id) VALUES('kc','x',$1) RETURNING id`, gid).Scan(&mid)

	until := time.Now().Add(time.Hour)
	sess := &auth.Session{UserID: uid, State: auth.StateActive, ElevatedUntil: &until}
	call := func(h http.HandlerFunc, route, path, ifMatch string) int {
		r := chi.NewRouter()
		r.Delete(route, h)
		req := httptest.NewRequest("DELETE", path, nil)
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		c := auth.WithSession(req.Context(), sess)
		c = module.WithActor(c, module.Actor{SubjectType: "user", ID: uid})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req.WithContext(c))
		return w.Code
	}
	for _, tc := range []struct {
		name, route, path string
		h                 http.HandlerFunc
	}{
		{"mapping", "/m/{mapping_id}", "/m/" + mid.String(), m.deleteMapping},
		{"identity", "/u/{user_id}/identities/{identity_id}", "/u/" + uid.String() + "/identities/" + iid.String(), m.unlink},
	} {
		if c := call(tc.h, tc.route, tc.path, ""); c != http.StatusPreconditionRequired {
			t.Errorf("%s without If-Match: %d", tc.name, c)
		}
		if c := call(tc.h, tc.route, tc.path, `"v7"`); c != http.StatusPreconditionFailed {
			t.Errorf("%s stale If-Match: %d", tc.name, c)
		}
		if c := call(tc.h, tc.route, tc.path, `"v1"`); c != http.StatusNoContent {
			t.Errorf("%s with matching If-Match: %d", tc.name, c)
		}
	}
}
