package privacy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// EXT M7: anonymizing a user removes every way to authenticate as it: password, MFA factors, recovery codes,
// pending one-time links, and its API tokens are revoked.
func TestEXT_M7_AnonymizeDropsCredentials(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	uid := uuid.New()
	email := "ext-m7-" + uid.String()[:8] + "@example.com"
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,'M7','disabled')`, uid, email); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, uid) })
	for _, q := range []string{
		`INSERT INTO core.credentials(user_id,password_hash) VALUES($1,'x')`,
		`INSERT INTO core.mfa_factors(user_id,type,label,confirmed_at) VALUES($1,'totp','t',now())`,
		`INSERT INTO core.recovery_codes(user_id,code_hash) VALUES($1,'\x01')`,
		`INSERT INTO core.password_resets(user_id,kind,token_hash,expires_at) VALUES($1,'reset',decode(md5(random()::text),'hex'),now()+interval '1 hour')`,
		`INSERT INTO core.api_tokens(owner_type,owner_id,name,token_hash,expires_at) VALUES('user',$1,'t',decode(md5(random()::text),'hex'),now()+interval '1 day')`,
	} {
		if _, err := pool.Exec(ctx, q, uid); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	pmod := privacy.New()
	pmod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(audit.New(), pmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = allowAll{}
		d.Clock = module.ClockFunc(time.Now)
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	var ver int64
	_ = pool.QueryRow(ctx, `SELECT version FROM core.users WHERE id=$1`, uid).Scan(&ver)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+uid.String()+":anonymize", bytes.NewBufferString(`{"reason":"ext"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("If-Match", fmt.Sprintf(`"v%d"`, ver))
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("anonymize: %d %s", w.Code, w.Body.String())
	}
	var response struct {
		IsMFAEnrolled *bool `json:"is_mfa_enrolled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.IsMFAEnrolled == nil || *response.IsMFAEnrolled {
		t.Fatalf("anonymize response should report is_mfa_enrolled=false: %s", w.Body.String())
	}
	var creds, factors, codes, resets, live int
	_ = pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM core.credentials WHERE user_id=$1),
		(SELECT count(*) FROM core.mfa_factors WHERE user_id=$1),
		(SELECT count(*) FROM core.recovery_codes WHERE user_id=$1),
		(SELECT count(*) FROM core.password_resets WHERE user_id=$1),
		(SELECT count(*) FROM core.api_tokens WHERE owner_id=$1 AND revoked_at IS NULL)`, uid).Scan(&creds, &factors, &codes, &resets, &live)
	if creds+factors+codes+resets+live != 0 {
		t.Fatalf("left behind: creds=%d factors=%d codes=%d resets=%d tokens=%d", creds, factors, codes, resets, live)
	}
}
