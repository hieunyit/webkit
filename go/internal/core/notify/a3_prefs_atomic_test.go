package notify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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

type preferenceReadTracer struct {
	reads int
}

func (tr *preferenceReadTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(data.SQL, "-- name: GetNotificationPrefs ") ||
		strings.HasPrefix(data.SQL, "-- name: ListNotificationPrefsByTypes ") {
		tr.reads++
	}
	return ctx
}

func (*preferenceReadTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestPreferenceResponsesBatchReads(t *testing.T) {
	ctx := context.Background()
	cfg := testPool(t).Config()
	tracer := &preferenceReadTracer{}
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	uid := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO core.notification_preferences (user_id, notification_type, in_app, email, digest)
		VALUES ($1, 'security.password_changed', false, false, true),
		       ($1, 'core.system_announcement', false, false, true),
		       ($2, 'core.job_finished', false, true, true)`, uid, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	nmod := notify.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(nmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Jobs = &fakeJobs{}
		d.Authz = fakeAuthz{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	request := func(method, body string, wantReads int) []notify.Preference {
		t.Helper()
		before := tracer.reads
		r := httptest.NewRequest(method, "/api/v1/me/notification-preferences", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/merge-patch+json")
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", method, w.Code, w.Body)
		}
		if reads := tracer.reads - before; reads != wantReads {
			t.Fatalf("%s preference reads = %d, want %d", method, reads, wantReads)
		}
		var result struct {
			Items []notify.Preference `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Items
	}

	check := func(items []notify.Preference, announcementEmail bool) {
		t.Helper()
		ext := nmod.Extensions()
		if len(items) != len(ext.Notifications) {
			t.Fatalf("received %d preferences, want %d", len(items), len(ext.Notifications))
		}
		for i, item := range items {
			def := ext.Notifications[i]
			if item.Type != def.Code || !reflect.DeepEqual(item.Label, def.Label) {
				t.Errorf("item %d = %v, expected type %q and label %v", i, item, def.Code, def.Label)
			}
			switch item.Type {
			case "core.system_announcement":
				if item.InApp || item.Email != announcementEmail || !item.Digest || item.IsMandatory {
					t.Errorf("stored override = %+v", item)
				}
			default:
				if mandatory := notify.IsSecurityType(item.Type); !item.InApp || item.Email != mandatory || item.Digest || item.IsMandatory != mandatory {
					t.Errorf("default preference = %+v", item)
				}
			}
		}
	}
	check(request(http.MethodGet, "", 1), false)
	check(request(http.MethodPatch, `{"preferences":[{"type":"core.system_announcement","is_email_enabled":true}]}`, 2), true)

	pool.Close()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/me/notification-preferences", nil)
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("GET with unavailable database status = %d, want 500", w.Code)
	}
}
