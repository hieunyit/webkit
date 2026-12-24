package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

// Regression tests of docs/internal/review-ext/EXTERNAL-7.md section 2 (6, 7, 9): the attack and the legitimate path.

// t1SignIn runs one whole SSO login and returns the redirect without its request_id and the session cookie.
func t1SignIn(t *testing.T, h http.Handler, ik *idp, sub, email string, extra map[string]any) (string, *http.Cookie) {
	t.Helper()
	f := &flow{h: h, idp: ik}
	f.start(t, "/x")
	ik.set("cid", f.nonce, sub, email, true, extra)
	w := f.callback(f.state, "")
	var ck *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-session" {
			ck = c
		}
	}
	return stripRequestID(w.Header().Get("Location")), ck
}

func t1Count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) (n int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 2.6: an account without a password (a reset MFA deletes it) is not handed to whoever owns its address at the IdP.
func TestT_1_NoSilentLinkAfterMFAReset(t *testing.T) {
	_, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	root := addUser(t, pool, "root@corp.vn", true)
	pool.Exec(ctx, `UPDATE core.users SET is_super_admin=true WHERE id=$1`, root)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.ResetMFA(ctx, tx, root)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	if loc, ck := t1SignIn(t, h, ik, "sub-evil", "root@corp.vn", nil); loc != "/login?error=sso_not_provisioned" || ck != nil {
		t.Fatalf("linked without a confirmation: %s", loc)
	}
	if n := t1Count(t, pool, `SELECT count(*) FROM core.identities`); n != 0 {
		t.Fatal("identity written")
	}
	// The legitimate way back: the mailed link sets a password, then SSO asks for that password before linking.
	if _, sess, err := s.ResetPassword(ctx, tok, "another horse battery staple", auth.ReqMeta{IP: "192.0.2.9"}); err != nil || sess == nil {
		t.Fatalf("reactivation: %v", err)
	}
	if loc, ck := t1SignIn(t, h, ik, "sub-root", "root@corp.vn", nil); loc != "/login/link" || ck == nil {
		t.Fatalf("after the new password: %s", loc)
	}
}

// Pre-merge review T-1, the whole path: a SCIM user signs in with a password, an admin resets the MFA, and somebody with
// the same verified address at the IdP gets neither a link nor a session.
func TestT_1_NoSilentLinkToUsedSCIMAccount(t *testing.T) {
	_, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	id := addUser(t, pool, "used@corp.vn", true)
	if _, err := pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishLogin(ctx, id, "password", auth.ReqMeta{IP: "192.0.2.9"}); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ResetMFA(ctx, tx, id); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	if loc, ck := t1SignIn(t, h, ik, "sub-evil", "used@corp.vn", nil); loc != "/login?error=sso_not_provisioned" || ck != nil {
		t.Fatalf("linked without a confirmation: %s", loc)
	}
	if n := t1Count(t, pool, `SELECT (SELECT count(*) FROM core.identities) + (SELECT count(*) FROM core.sessions)`); n != 0 {
		t.Fatal("identity or session written")
	}
}

// 2.6: who may be linked by email alone.
func TestT_1_FirstSSOLogin(t *testing.T) {
	_, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	set := func(email, cols string) uuid.UUID {
		id := addUser(t, pool, email, false)
		if _, err := pool.Exec(ctx, `UPDATE core.users SET `+cols+` WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	inv := set("inv@corp.vn", `status='invited'`)
	tok, err := s.IssueInvitation(ctx, pool, inv)
	if err != nil {
		t.Fatal(err)
	}
	set("scim@corp.vn", `scim_managed=true`)
	set("scimroot@corp.vn", `scim_managed=true, is_super_admin=true`)
	// Pre-merge review T-1: a SCIM account that was used (then reset), and super_admin held through a group.
	set("used@corp.vn", `scim_managed=true, last_login_at=now()`)
	viaGroup := set("grouproot@corp.vn", `scim_managed=true`)
	if _, err := pool.Exec(ctx, `WITH g AS (INSERT INTO core.groups(name) VALUES('t1-root') RETURNING id), m AS (
			INSERT INTO core.group_members(group_id,user_id) SELECT id,$1 FROM g),
		ro AS (INSERT INTO core.roles(code,name) VALUES('super_admin','Super admin') ON CONFLICT (code) DO UPDATE SET code=excluded.code RETURNING id)
		INSERT INTO core.role_bindings(subject_type,subject_id,role_id) SELECT 'group',g.id,ro.id FROM g,ro`, viaGroup); err != nil {
		t.Fatal(err)
	}
	linked := set("linked@corp.vn", `scim_managed=true`)
	pool.Exec(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-old')`, linked, ik.srv.URL)
	const refused = "/login?error=sso_not_provisioned"
	for email, want := range map[string]string{"inv@corp.vn": "/login/mfa", "scim@corp.vn": "/login/mfa", "scimroot@corp.vn": refused, "linked@corp.vn": refused,
		"used@corp.vn": refused, "grouproot@corp.vn": refused} {
		if loc, _ := t1SignIn(t, h, ik, "sub-"+email, email, nil); loc != want {
			t.Errorf("%s: %s, want %s", email, loc, want)
		}
	}
	// 2.1: the first SSO login voids the mailed invitation.
	if _, _, err := s.AcceptInvitation(ctx, tok, "another horse battery staple", "X", auth.ReqMeta{IP: "192.0.2.9"}); err == nil {
		t.Error("the invitation still works after the SSO activation")
	}
	if loc, _ := t1SignIn(t, h, ik, "sub-inv@corp.vn", "inv@corp.vn", nil); loc != "/login/mfa" {
		t.Errorf("second login by identity: %s", loc)
	}
}

// 2.9: JIT creates the user, its identity and the sso.provision entry together, or nothing.
func TestT_1_JITProvisionAudited(t *testing.T) {
	_, s, ik, pool, h := setup(t, func(c *Config) { c.Provisioning = "jit" })
	aud := &recAudit{}
	s.Audit = aud
	if loc, _ := t1SignIn(t, h, ik, "sub-new", "new@corp.vn", nil); loc != "/login/mfa" {
		t.Fatalf("jit: %s", loc)
	}
	if !strings.Contains(strings.Join(aud.got, " "), "sso.provision") {
		t.Fatalf("audit: %v", aud.got)
	}
	n := len(aud.got)
	if loc, _ := t1SignIn(t, h, ik, "sub-new", "new@corp.vn", nil); loc != "/login/mfa" {
		t.Fatalf("second login: %s", loc)
	}
	if strings.Contains(strings.Join(aud.got[n:], " "), "sso.provision") {
		t.Fatal("an existing user was audited as provisioned")
	}
	// An identity that cannot be written leaves no orphan account behind.
	if _, err := pool.Exec(context.Background(), `ALTER TABLE core.identities ADD CONSTRAINT t1_no CHECK (subject <> 'sub-bad')`); err != nil {
		t.Fatal(err)
	}
	if loc, ck := t1SignIn(t, h, ik, "sub-bad", "bad@corp.vn", nil); ck != nil || !strings.HasPrefix(loc, "/login?error=") {
		t.Fatalf("failed provisioning: %s", loc)
	}
	if n := t1Count(t, pool, `SELECT count(*) FROM core.users WHERE email='bad@corp.vn'`); n != 0 {
		t.Fatal("orphan account left")
	}
}

// 2.9: accept_amr / accept_acr of the provider win over the global list.
func TestT_1_ProviderMFAValues(t *testing.T) {
	c := Config{AMRValues: []string{"mfa"}}
	amr, acr, none := Provider{AcceptAMR: []string{"hwk"}}, Provider{AcceptACR: []string{"gold"}}, Provider{}
	for _, tc := range []struct {
		name string
		p    Provider
		cl   Claims
		want bool
	}{
		{"own amr", amr, Claims{Amr: []string{"pwd", "hwk"}}, true},
		{"global amr does not apply", amr, Claims{Amr: []string{"mfa"}}, false},
		{"own acr", acr, Claims{Acr: "gold"}, true},
		{"other acr", acr, Claims{Acr: "silver"}, false},
		{"acr only: amr refused", acr, Claims{Amr: []string{"mfa"}}, false},
		{"no acr claim", acr, Claims{}, false},
		{"fallback", none, Claims{Amr: []string{"mfa"}}, true},
		{"fallback refused", none, Claims{Amr: []string{"hwk"}}, false},
	} {
		if got := c.mfaSatisfied(tc.p, tc.cl); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	_, _, ik, pool, h := setup(t, func(c *Config) { c.MFASource = "idp"; c.Providers[0].AcceptAMR = []string{"hwk"} })
	id := addUser(t, pool, "ann@corp.vn", false)
	pool.Exec(context.Background(), `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-ann')`, id, ik.srv.URL)
	if loc, _ := t1SignIn(t, h, ik, "sub-ann", "ann@corp.vn", map[string]any{"amr": []string{"mfa"}}); loc != "/login?error=sso_mfa_not_satisfied" {
		t.Fatalf("amr this provider may not assert: %s", loc)
	}
	if loc, _ := t1SignIn(t, h, ik, "sub-ann", "ann@corp.vn", map[string]any{"amr": []string{"hwk"}}); loc != "/x" {
		t.Fatalf("accepted amr: %s", loc)
	}
}

// 2.7: user:manage alone does not unlink a super admin, whatever its status and however it got the role.
func TestT_1_UnlinkSuperAdminGuard(t *testing.T) {
	m, _, ik, pool, _ := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE core.identities ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1`)
	exec(`INSERT INTO core.roles(id,code,name,is_system) VALUES(gen_random_uuid(),'super_admin','SA',true) ON CONFLICT DO NOTHING`)
	admin, root, viaGroup, plain := addUser(t, pool, "admin@corp.vn", false), addUser(t, pool, "root@corp.vn", false), addUser(t, pool, "grp@corp.vn", false), addUser(t, pool, "plain@corp.vn", false)
	root2 := addUser(t, pool, "root2@corp.vn", false)
	exec(`UPDATE core.users SET is_super_admin=true WHERE id IN ($1,$2)`, root, root2)
	exec(`UPDATE core.users SET status='locked' WHERE id=$1`, root)
	gid := uuid.New()
	exec(`INSERT INTO core.groups(id,name) VALUES($1,'roots')`, gid)
	exec(`INSERT INTO core.group_members(group_id,user_id) VALUES($1,$2)`, gid, viaGroup)
	exec(`INSERT INTO core.role_bindings(subject_type,subject_id,role_id) SELECT 'group',$1,id FROM core.roles WHERE code='super_admin'`, gid)
	until := time.Now().Add(time.Hour)
	unlink := func(caller, target uuid.UUID) int {
		t.Helper()
		iid := uuid.New()
		exec(`INSERT INTO core.identities(id,user_id,provider_id,issuer,subject) VALUES($1,$2,'kc',$3,$4)`, iid, target, ik.srv.URL, iid.String())
		r := chi.NewRouter()
		r.Delete("/u/{user_id}/identities/{identity_id}", m.unlink)
		req := httptest.NewRequest("DELETE", "/u/"+target.String()+"/identities/"+iid.String(), nil)
		req.Header.Set("If-Match", `"v1"`)
		c := auth.WithSession(req.Context(), &auth.Session{UserID: caller, State: auth.StateActive, ElevatedUntil: &until})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req.WithContext(module.WithActor(c, module.Actor{SubjectType: "user", ID: caller})))
		left := t1Count(t, pool, `SELECT count(*) FROM core.identities WHERE id=$1`, iid)
		if (w.Code == 204) != (left == 0) {
			t.Errorf("status %d with %d identities left", w.Code, left)
		}
		return w.Code
	}
	for _, tc := range []struct {
		name           string
		caller, target uuid.UUID
		want           int
	}{
		{"admin, locked super admin", admin, root, 403},
		{"admin, super admin by group", admin, viaGroup, 403},
		{"locked super admin as caller", root, root2, 403},
		{"admin, ordinary user", admin, plain, 204},
		{"super admin, another one", root2, root, 204},
		{"super admin, itself", root2, root2, 204},
	} {
		if got := unlink(tc.caller, tc.target); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

// 2.9: SCIM neither renames nor deletes a group made by a local admin; its own groups stay fully managed.
func TestT_1_SCIMLeavesLocalGroups(t *testing.T) {
	_, _, _, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	u := addUser(t, pool, "u@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id=$1`, u)
	local, own := uuid.NewString(), uuid.NewString()
	pool.Exec(ctx, `INSERT INTO core.groups(id,name,source) VALUES($1,'Local','manual'),($2,'Own','scim')`, local, own)
	member := `"members":[{"value":"` + u.String() + `"}]`
	rename := `{"Operations":[{"op":"replace","path":"displayName","value":"Renamed"}]}`
	for _, tc := range []struct {
		name, method, id, body string
		want                   int
	}{
		{"patch name of a local group", "PATCH", local, rename, 403},
		{"patch name without a path", "PATCH", local, `{"Operations":[{"op":"replace","value":{"displayName":"Renamed"}}]}`, 403},
		{"put another name", "PUT", local, `{"displayName":"Renamed",` + member + `}`, 403},
		{"delete a local group", "DELETE", local, "", 403},
		{"put the same name with a member", "PUT", local, `{"displayName":"Local",` + member + `}`, 200},
		{"rename its own group", "PATCH", own, rename, 200},
		{"delete its own group", "DELETE", own, "", 204},
	} {
		if w := scimDo(h, raw, tc.method, "/Groups/"+tc.id, tc.body); w.Code != tc.want {
			t.Errorf("%s: %d %s", tc.name, w.Code, w.Body)
		}
	}
	if n := t1Count(t, pool, `SELECT count(*) FROM core.groups g JOIN core.group_members m ON m.group_id=g.id WHERE g.name='Local'`); n != 1 {
		t.Error("the local group must keep its name and gain the SCIM member")
	}
}

// 2.9: SCIM deactivation voids the links mailed before it.
func TestT_1_SCIMDeactivateVoidsLinks(t *testing.T) {
	_, s, _, pool, h := setup(t, nil)
	ctx := context.Background()
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	u := addUser(t, pool, "u@corp.vn", true)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id=$1`, u)
	if _, err := s.IssueReactivation(ctx, pool, u); err != nil {
		t.Fatal(err)
	}
	if w := scimDo(h, raw, "DELETE", "/Users/"+u.String(), ""); w.Code != 204 {
		t.Fatalf("deactivate: %d %s", w.Code, w.Body)
	}
	if n := t1Count(t, pool, `SELECT count(*) FROM core.password_resets WHERE user_id=$1 AND used_at IS NULL`, u); n != 0 {
		t.Fatal("a reactivation link survived the deactivation")
	}
}

// 2.9 on confirmLink: parallel guesses get no more than the five attempts of the pending session.
func TestT_1_ConfirmLinkParallelGuesses(t *testing.T) {
	m, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	addUser(t, pool, "ann@corp.vn", true)
	_, ck := t1SignIn(t, h, ik, "sub-ann", "ann@corp.vn", nil)
	if ck == nil {
		t.Fatal("no pending session")
	}
	sess, err := s.LookupSession(ctx, ck.Value, false)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	codes := map[int]int{}
	for range 15 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cp := *sess
			r := httptest.NewRequest("POST", "/", strings.NewReader(`{"password":"wrong"}`))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			m.confirmLink(w, r.WithContext(auth.WithSession(r.Context(), &cp)))
			mu.Lock()
			codes[w.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[401] != auth.MaxMFAAttempts || codes[429] != 15-auth.MaxMFAAttempts {
		t.Fatalf("answers: %v", codes)
	}
}

// 2.8: the allowlist of back-channel logout matches what a dual-stack listener reports.
func TestT_1_BackchannelIPMapped(t *testing.T) {
	for _, tc := range []struct {
		ip   string
		want bool
	}{{"::ffff:10.0.0.5", true}, {"10.0.0.5", true}, {"192.0.2.1", true}, {"::ffff:192.0.2.2", false}, {"10.1.0.5", false}} {
		if got := ipAllowed([]string{"10.0.0.0/24", "192.0.2.1"}, tc.ip); got != tc.want {
			t.Errorf("%s: %v", tc.ip, got)
		}
	}
}
