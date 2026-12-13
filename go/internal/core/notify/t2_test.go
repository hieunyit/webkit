package notify_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// brokenFor fails the e-mail of one recipient.
type brokenFor struct {
	fakeJobs
	to string
}

func (b *brokenFor) Enqueue(ctx context.Context, tx pgx.Tx, r module.EnqueueRequest) error {
	if r.Payload.(notify.EmailMessage).To == b.to {
		return errors.New("enqueue refused")
	}
	return b.fakeJobs.Enqueue(ctx, tx, r)
}

// EXTERNAL-7 4.6: a user with a huge backlog gets one bounded e-mail, and a failing user neither costs the others
// their digest nor loses its own (nothing is marked; the next run sends it).
func TestT_2_DigestBoundedAndIsolated(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	users := map[uuid.UUID]*module.User{}
	ids := []uuid.UUID{uuid.MustParse("00000000-0000-4000-8000-000000000001"), uuid.MustParse("00000000-0000-4000-8000-000000000002"), uuid.MustParse("00000000-0000-4000-8000-000000000003")}
	for i, n := range []int{3, 1000, 2} {
		users[ids[i]] = &module.User{ID: ids[i], Email: fmt.Sprintf("u%d@example.test", i), Locale: "en"}
		if _, err := pool.Exec(ctx, `INSERT INTO core.notification_preferences (user_id, notification_type, digest) VALUES ($1, 'a.low', true), ($1, 'a.other', false)`, ids[i]); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO core.notifications (id, user_id, type, title, created_at)
			SELECT gen_random_uuid(), $1::uuid, 'a.low', jsonb_build_object('en', 'n' || g), $2::timestamptz - interval '1 day' + g * interval '1 second' FROM generate_series(1, $3::int) g
			UNION ALL SELECT gen_random_uuid(), $1::uuid, 'a.other', '{"en":"not in digest"}'::jsonb, $2::timestamptz
			UNION ALL SELECT gen_random_uuid(), $1::uuid, 'a.low', '{"en":"too old"}'::jsonb, $2::timestamptz - interval '8 days'`, ids[i], now, n); err != nil {
			t.Fatal(err)
		}
	}
	jobs := &brokenFor{to: "u0@example.test"}
	svc := &notify.Service{DB: pool, Tx: db.Tx{Pool: pool}, Jobs: jobs, Users: fakeUsers{users: users}, Clock: module.ClockFunc(func() time.Time { return now })}

	sent, err := svc.RunWeeklyDigest(ctx)
	if sent != 2 || err == nil || !strings.Contains(err.Error(), ids[0].String()) {
		t.Fatalf("sent %d, err %v; want 2 sent and an error naming the failing user", sent, err)
	}
	big := jobs.reqs[0].Payload.(notify.EmailMessage)
	lines := strings.Split(big.BodyText, "\n")
	if big.To != "u1@example.test" || len(lines) != 101 || lines[0] != "- n1" || lines[100] != "... and 900 more" || fmt.Sprint(big.Data["count"]) != "1000" {
		t.Fatalf("digest of the 1000-notification user: to %s, %d lines, last %q, count %v", big.To, len(lines), lines[len(lines)-1], big.Data["count"])
	}

	jobs.to = ""
	if sent, err = svc.RunWeeklyDigest(ctx); sent != 1 || err != nil {
		t.Fatalf("second run sent %d, err %v; want only the user that failed", sent, err)
	}
	if last := jobs.reqs[len(jobs.reqs)-1].Payload.(notify.EmailMessage); last.To != "u0@example.test" || last.BodyText != "- n1\n- n2\n- n3" {
		t.Fatalf("retry sent %+v", last)
	}
}
