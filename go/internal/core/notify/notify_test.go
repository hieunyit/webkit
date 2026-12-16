package notify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/api/coreapi"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/me"
	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	_, _ = sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`)
	st, _ := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	locker, _ := lock.NewPostgresSessionLocker()
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, err = pool.Exec(ctx, `TRUNCATE core.notifications, core.notification_preferences, core.email_templates CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return pool
}

type fakeJobs struct {
	mu   sync.Mutex
	reqs []module.EnqueueRequest
}

func (f *fakeJobs) Enqueue(_ context.Context, _ pgx.Tx, r module.EnqueueRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r)
	return nil
}

type fakeMail struct {
	mu   sync.Mutex
	sent []notify.EmailMessage
}

func (f *fakeMail) SendMail(_ context.Context, _ notify.SMTPConfig, msg notify.EmailMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, msg)
	return nil
}

type fakeUsers struct{ users map[uuid.UUID]*module.User }

func (f fakeUsers) Get(_ context.Context, id uuid.UUID) (*module.User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, module.ErrNotFound
	}
	return u, nil
}
func (f fakeUsers) GetMany(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*module.User, error) {
	out := map[uuid.UUID]*module.User{}
	for _, id := range ids {
		if u, ok := f.users[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

type fakeAuthz struct{}

func (fakeAuthz) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (fakeAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

func TestNTF01_NTF02_NTF03_NTF04_NotificationsAndPreferences(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	uid := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	fj := &fakeJobs{}
	fm := &fakeMail{}
	nmod := notify.New()
	nmod.Service().Sender = fm
	nmod.Service().DefaultSMTP = &notify.SMTPConfig{Host: "smtp.test", Port: 25, TLSMode: "none"} // NTF-02: email only when SMTP is configured

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(nmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Jobs = fj
		d.Authz = fakeAuthz{}
		d.Users = fakeUsers{users: map[uuid.UUID]*module.User{
			uid: {ID: uid, Email: "alice@example.com", Name: "Alice", Locale: "vi"},
		}}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	svc := nmod.Service()
	h := app.Handler()

	// NTF-02: Trying to disable a security alert must fail with 422
	patchBad := `{"preferences":[{"type":"security.password_changed","is_in_app_enabled":false,"is_email_enabled":false}]}`
	r := httptest.NewRequest(http.MethodPatch, "/api/v1/me/notification-preferences", bytes.NewBufferString(patchBad))
	r.Header.Set("Content-Type", "application/merge-patch+json")
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when disabling security alert, got %d: %s", w.Code, w.Body.String())
	}

	// NTF-02: Enable digest on core.job_finished
	patchGood := `{"preferences":[{"type":"core.job_finished","is_in_app_enabled":true,"is_email_enabled":false,"is_digest_enabled":true}]}`
	r = httptest.NewRequest(http.MethodPatch, "/api/v1/me/notification-preferences", bytes.NewBufferString(patchGood))
	r.Header.Set("Content-Type", "application/merge-patch+json")
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 patching prefs, got %d: %s", w.Code, w.Body.String())
	}

	// NTF-01 + NTF-03: Send security alert -> creates in-app AND enqueues email job
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := svc.Send(ctx, tx, module.Notification{
			UserID: uid,
			Type:   "security.password_changed",
			Title:  module.I18n{"vi": "Đã đổi mật khẩu", "en": "Password changed"},
			Body:   module.I18n{"vi": "Mật khẩu của bạn vừa thay đổi.", "en": "Your password changed."},
			Link:   "/settings/profile",
		}); err != nil {
			return err
		}
		return svc.Send(ctx, tx, module.Notification{
			UserID: uid,
			Type:   "core.job_finished",
			Title:  module.I18n{"vi": "Job xong", "en": "Job done"},
			Body:   module.I18n{"vi": "Chi tiết", "en": "Details"},
		})
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(fj.reqs) != 1 || fj.reqs[0].Name != notify.JobSendEmail {
		t.Fatalf("expected 1 email job (only security alert), got %+v", fj.reqs)
	}

	// Execute email job handler -> invokes MailSender
	rawPayload, _ := json.Marshal(fj.reqs[0].Payload)
	if err := svc.HandleSendEmail(ctx, module.Job{Name: notify.JobSendEmail, Payload: rawPayload}); err != nil {
		t.Fatalf("handle send email: %v", err)
	}
	if len(fm.sent) != 1 || fm.sent[0].To != "alice@example.com" {
		t.Fatalf("expected 1 sent email to alice, got %+v", fm.sent)
	}

	// NTF-03: List localized notifications, then mark all read.
	doReq := func(method, path, body, locale string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Accept-Language", locale)
		if method == http.MethodPatch {
			req.Header.Set("Content-Type", "application/merge-patch+json")
		} else if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: uid}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, tt := range []struct{ locale, title, body string }{
		{"en-US", "Password changed", "Your password changed."},
		{"vi", "Đã đổi mật khẩu", "Mật khẩu của bạn vừa thay đổi."},
	} {
		res := doReq(http.MethodGet, "/api/v1/me/notifications?is_read=false&type=security.password_changed", "", tt.locale)
		var list struct {
			Items []coreapi.Notification `json:"items"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &list); res.Code != http.StatusOK || err != nil || len(list.Items) != 1 {
			t.Fatalf("list %s: status %d, body %s, error %v", tt.locale, res.Code, res.Body, err)
		}
		note := list.Items[0]
		if note.Title != tt.title || note.Body == nil || *note.Body != tt.body || note.LinkPath == nil || *note.LinkPath != "/settings/profile" {
			t.Fatalf("list %s: unexpected response %s", tt.locale, res.Body)
		}
	}

	wCnt := doReq(http.MethodGet, "/api/v1/me/notifications:count", "", "")
	var cntResp struct {
		UnreadCount int `json:"unread_count"`
	}
	_ = json.Unmarshal(wCnt.Body.Bytes(), &cntResp)
	if cntResp.UnreadCount != 2 {
		t.Fatalf("expected unread_count 2, got %d", cntResp.UnreadCount)
	}

	wMark := doReq(http.MethodPost, "/api/v1/me/notifications:markRead", `{"all":true}`, "")
	if wMark.Code != http.StatusOK {
		t.Fatalf("markRead: %d %s", wMark.Code, wMark.Body.String())
	}
	wCnt2 := doReq(http.MethodGet, "/api/v1/me/notifications:count", "", "")
	_ = json.Unmarshal(wCnt2.Body.Bytes(), &cntResp)
	if cntResp.UnreadCount != 0 {
		t.Fatalf("expected unread_count 0 after markRead, got %d", cntResp.UnreadCount)
	}

	// NTF-04: Digest-only notifications stay out of the inbox even though they are delivered by email.
	wDigestOnly := doReq(http.MethodPatch, "/api/v1/me/notification-preferences",
		`{"preferences":[{"type":"core.job_finished","is_in_app_enabled":false}]}`, "")
	if wDigestOnly.Code != http.StatusOK {
		t.Fatalf("patch digest-only preferences: %d %s", wDigestOnly.Code, wDigestOnly.Body)
	}
	if err := svc.Send(ctx, nil, module.Notification{
		UserID: uid, Type: "core.job_finished", Title: module.I18n{"vi": "Chỉ gửi bản tin"},
	}); err != nil {
		t.Fatalf("send digest-only notification: %v", err)
	}
	wUnread := doReq(http.MethodGet, "/api/v1/me/notifications:count", "", "")
	if err := json.Unmarshal(wUnread.Body.Bytes(), &cntResp); wUnread.Code != http.StatusOK || err != nil || cntResp.UnreadCount != 0 {
		t.Fatalf("count after digest-only notification: %d %s", wUnread.Code, wUnread.Body)
	}
	wList := doReq(http.MethodGet, "/api/v1/me/notifications?include_total=true", "", "vi")
	var list struct {
		Items     []coreapi.Notification `json:"items"`
		TotalSize int                    `json:"total_size"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &list); wList.Code != http.StatusOK || err != nil || len(list.Items) != 2 || list.TotalSize != 2 {
		t.Fatalf("list after digest-only notification: %d %s", wList.Code, wList.Body)
	}

	sentDigest, err := svc.RunWeeklyDigest(ctx)
	if err != nil || sentDigest != 1 {
		t.Fatalf("expected 1 weekly digest, got %d err=%v", sentDigest, err)
	}
	if msg := fj.reqs[len(fj.reqs)-1].Payload.(notify.EmailMessage); !strings.Contains(msg.BodyText, "Chỉ gửi bản tin") {
		t.Fatalf("digest omitted the digest-only notification: %q", msg.BodyText)
	}

	// Retention 90d
	now = now.AddDate(0, 0, 95)
	deleted, err := svc.RunRetention(ctx)
	if err != nil || deleted != 3 {
		t.Fatalf("expected 3 deleted notifications after 95d, got %d err=%v", deleted, err)
	}
}

func TestGlobalNotificationPreferencesControlDelivery(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	uid, email := uuid.New(), "notification-prefs-"+uuid.NewString()+"@example.test"
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status, locale) VALUES ($1, $2, 'Alice', 'active', 'en')`, uid, email); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id = $1`, uid) })

	tx := db.Tx{Pool: pool}
	jobs := &fakeJobs{}
	nmod := notify.New()
	nmod.Service().DefaultSMTP = &notify.SMTPConfig{Host: "smtp.test"}
	ac := auth.Component(nil)
	ac.SetService(&auth.Service{DB: pool, Tx: tx})
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(nmod, me.Component(ac)).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Jobs, d.Authz = pool, tx, jobs, fakeAuthz{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := nmod.Service()
	h := app.Handler()
	request := func(method, path, body, etag string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/me/"+path, bytes.NewBufferString(body))
		if method == http.MethodPatch {
			r.Header.Set("Content-Type", "application/merge-patch+json")
			r.Header.Set("If-Match", etag)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		return w
	}
	request(http.MethodPatch, "notification-preferences", `{"preferences":[
		{"type":"core.job_finished","is_in_app_enabled":true,"is_email_enabled":true,"is_digest_enabled":true},
		{"type":"core.system_announcement","is_digest_enabled":true}
	]}`, "", http.StatusOK)
	send := func(typ, title string) {
		t.Helper()
		if err := svc.Send(ctx, nil, module.Notification{UserID: uid, Type: typ, Title: module.I18n{"en": title}}); err != nil {
			t.Fatal(err)
		}
	}
	assertDelivery := func(inApp, email int) {
		t.Helper()
		w := request(http.MethodGet, "notifications:count", "", "", http.StatusOK)
		var count struct {
			Unread int `json:"unread_count"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &count); err != nil || count.Unread != inApp || len(jobs.reqs) != email {
			t.Fatalf("delivery: got %s and %d mail jobs, want %d unread and %d mail jobs", w.Body, len(jobs.reqs), inApp, email)
		}
	}
	send("core.job_finished", "Old job finished")
	assertDelivery(1, 1)

	etag := request(http.MethodGet, "preferences", "", "", http.StatusOK).Header().Get("ETag")
	patchGlobals := func(body string) {
		t.Helper()
		etag = request(http.MethodPatch, "preferences", body, etag, http.StatusOK).Header().Get("ETag")
	}
	patchGlobals(`{"notifications":{"in_app":"off"}}`)
	send("core.system_announcement", "Digest and email only")
	assertDelivery(1, 2)

	patchGlobals(`{"notifications":{"in_app":true,"email":false,"job_finished":false}}`)
	send("core.system_announcement", "In-app only")
	send("core.job_finished", "Muted job finished")
	assertDelivery(2, 2)
	if sent, err := svc.RunWeeklyDigest(ctx); sent != 0 || err != nil {
		t.Fatalf("digest with global email off: got %d sent, error %v", sent, err)
	}

	patchGlobals(`{"notifications":{"email":true}}`)
	if sent, err := svc.RunWeeklyDigest(ctx); sent != 1 || err != nil {
		t.Fatalf("digest with global email on: got %d sent, error %v", sent, err)
	}
	msg := jobs.reqs[len(jobs.reqs)-1].Payload.(notify.EmailMessage)
	if !strings.Contains(msg.BodyText, "Digest and email only") || strings.Contains(msg.BodyText, "job finished") {
		t.Fatalf("unexpected digest body: %s", msg.BodyText)
	}

	patchGlobals(`{"notifications":{"in_app":false,"email":false,"security_alerts":false}}`)
	request(http.MethodPatch, "notification-preferences", `{"preferences":[{"type":"security.password_changed","is_digest_enabled":true}]}`, "", http.StatusUnprocessableEntity)
	send("security.password_changed", "Password changed")
	assertDelivery(3, 4)
}
