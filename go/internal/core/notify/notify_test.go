package notify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

	// NTF-03: Unread count = 2, list, markRead all -> count = 0
	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: uid}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	wCnt := doReq(http.MethodGet, "/api/v1/me/notifications:count", "")
	var cntResp struct {
		UnreadCount int `json:"unread_count"`
	}
	_ = json.Unmarshal(wCnt.Body.Bytes(), &cntResp)
	if cntResp.UnreadCount != 2 {
		t.Fatalf("expected unread_count 2, got %d", cntResp.UnreadCount)
	}

	wMark := doReq(http.MethodPost, "/api/v1/me/notifications:markRead", `{"all":true}`)
	if wMark.Code != http.StatusOK {
		t.Fatalf("markRead: %d %s", wMark.Code, wMark.Body.String())
	}
	wCnt2 := doReq(http.MethodGet, "/api/v1/me/notifications:count", "")
	_ = json.Unmarshal(wCnt2.Body.Bytes(), &cntResp)
	if cntResp.UnreadCount != 0 {
		t.Fatalf("expected unread_count 0 after markRead, got %d", cntResp.UnreadCount)
	}

	// NTF-04: Weekly digest enqueues 1 digest email for core.job_finished
	sentDigest, err := svc.RunWeeklyDigest(ctx)
	if err != nil || sentDigest != 1 {
		t.Fatalf("expected 1 weekly digest, got %d err=%v", sentDigest, err)
	}

	// Retention 90d
	now = now.AddDate(0, 0, 95)
	deleted, err := svc.RunRetention(ctx)
	if err != nil || deleted != 2 {
		t.Fatalf("expected 2 deleted notifications after 95d, got %d err=%v", deleted, err)
	}
}
