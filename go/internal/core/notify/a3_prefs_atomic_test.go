package notify_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// A3: PATCH /me/notification-preferences is one transaction; a failure on one item saves none of the others.
func TestA3_PatchPrefsAtomic(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	uid := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	nmod := notify.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(nmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Jobs = &fakeJobs{}
		d.Authz = fakeAuthz{}
		d.Users = fakeUsers{users: map[uuid.UUID]*module.User{uid: {ID: uid, Email: "a3@example.com", Name: "A3", Locale: "en"}}}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	patch := func(body string) int {
		r := httptest.NewRequest(http.MethodPatch, "/api/v1/me/notification-preferences", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/merge-patch+json")
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w.Code
	}
	count := func() (n int) {
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.notification_preferences WHERE user_id=$1`, uid).Scan(&n)
		return n
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM core.notification_preferences WHERE user_id=$1`, uid) })

	// Inject a write failure on one type only.
	if _, err := pool.Exec(ctx, `CREATE OR REPLACE FUNCTION core.a3_boom() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.notification_type = 'a3.boom' THEN RAISE EXCEPTION 'a3 boom'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER a3_boom BEFORE INSERT OR UPDATE ON core.notification_preferences FOR EACH ROW EXECUTE FUNCTION core.a3_boom()`); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DROP TRIGGER IF EXISTS a3_boom ON core.notification_preferences; DROP FUNCTION IF EXISTS core.a3_boom()`)
	})

	code := patch(`{"preferences":[
		{"type":"a3.one","is_email_enabled":true},
		{"type":"a3.two","is_in_app_enabled":false},
		{"type":"a3.boom","is_email_enabled":true},
		{"type":"a3.four","is_digest_enabled":true}]}`)
	if code != http.StatusInternalServerError {
		t.Fatalf("failing batch: status %d, want 500", code)
	}
	if n := count(); n != 0 {
		t.Fatalf("failed batch saved %d rows, want 0", n)
	}

	if code := patch(`{"preferences":[{"type":"a3.one","is_email_enabled":true},{"type":"a3.one","is_digest_enabled":true},{"type":"a3.two","is_in_app_enabled":false}]}`); code != http.StatusOK {
		t.Fatalf("good batch: %d", code)
	}
	var email, digest bool
	if err := pool.QueryRow(ctx, `SELECT email, digest FROM core.notification_preferences WHERE user_id=$1 AND notification_type='a3.one'`, uid).Scan(&email, &digest); err != nil || !email || !digest {
		t.Fatalf("duplicate type must merge in order: email=%v digest=%v err=%v", email, digest, err)
	}
	if n := count(); n != 2 {
		t.Fatalf("rows=%d want 2", n)
	}
}
